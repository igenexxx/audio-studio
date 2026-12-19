package audio

import (
	"context"
	"fmt"
	"math"
	"time"

	"audio-studio/internal/audioml"
	"audio-studio/internal/dsp"
	"audio-studio/internal/wavfile"
)

func (e *Engine) runLoop(ctx context.Context) {
	defer close(e.loopDone)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		e.mu.Lock()
		cfg := CaptureConfig{
			SampleRate:       e.settings.SampleRate,
			ChannelMode:      e.settings.ChannelMode,
			PreferDirectALSA: e.settings.SampleRate >= 96000,
		}
		e.mu.Unlock()

		stream, err := e.transport.OpenCapture(ctx, cfg)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(300 * time.Millisecond):
				continue
			}
		}
		gotFrames := e.consumeStream(ctx, stream)
		_ = stream.Reader.Close()
		if !gotFrames {
			// Avoid hammering ALSA hw:1,0 when PipeWire/WirePlumber is releasing the device (EBUSY).
			select {
			case <-ctx.Done():
				return
			case <-e.reconfigCh:
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
}

type streamWork struct {
	plan        *dsp.FFTPlan
	melFE       *dsp.MelFrontend
	dc          *dsp.DCBlocker
	yin         *dsp.YINDetector
	snWS        audioml.SoundNetWorkspace
	kwsWS       audioml.KWSWorkspace
	aeWS        audioml.AnomalyAEWorkspace
	envRing     audioml.EmbeddingRing
	snIn        [2 * dsp.MLNumMels * dsp.SoundNetFrames]float32
	aeIn        [dsp.MLNumMels * dsp.AnomalyFrames]float32
	rawBuf      []byte
	monoF32     []float32
	monoS16     []int16
	dec16Buf    []float32
	decRing     []float32
	decHist     [1600]float32
	decHistN    int
	powBuf      []float32
	prevPow     []float32
	dbBuf       []float32
	fftN        int
	mlTick      int
	lastSound   audioml.SoundPrediction
	lastKWS     audioml.KWSPrediction
	lastAE      audioml.AnomalyPrediction
	lastMatches []audioml.ProfileMatch
}

func newStreamWork(sr, channels int) *streamWork {
	fftN := 1024
	if sr >= 96000 {
		fftN = 2048
	}
	plan := dsp.NewFFTPlan(fftN, dsp.WindowHann)
	chunkFrames := max(512, sr/20)
	return &streamWork{
		plan:     plan,
		melFE:    dsp.NewMelFrontend(),
		dc:       dsp.NewDCBlocker(),
		yin:      dsp.NewYINDetector(),
		rawBuf:   make([]byte, chunkFrames*channels*2),
		monoF32:  make([]float32, chunkFrames),
		monoS16:  make([]int16, chunkFrames),
		dec16Buf: make([]float32, chunkFrames),
		powBuf:   make([]float32, plan.Bins()),
		prevPow:  make([]float32, plan.Bins()),
		dbBuf:    make([]float32, plan.Bins()),
		fftN:     fftN,
	}
}

func (e *Engine) consumeStream(ctx context.Context, stream *CaptureStream) bool {
	sr := stream.SampleRate
	e.mu.Lock()
	e.activeRate = sr
	chMode := e.settings.ChannelMode
	e.mu.Unlock()

	w := newStreamWork(sr, stream.Channels)
	// Startup-Transient Invariant: warm up DCBlocker through the first 300 ms of ES8389 ADC settle
	// so the very first published FFT frame never contains a step-response broadband spike.
	discardRemain := (sr * StartupDiscardMs) / 1000
	published := false

	for {
		select {
		case <-ctx.Done():
			return published
		case <-e.reconfigCh:
			return published
		default:
		}
		nBytes, err := readFullChunk(stream.Reader, w.rawBuf)
		if err != nil || nBytes == 0 {
			return published
		}
		nFrames := nBytes / (stream.Channels * 2)
		if nFrames == 0 {
			continue
		}
		if discardRemain > 0 {
			extractMonoChannel(w.rawBuf[:nBytes], stream.Channels, chMode, w.monoF32[:nFrames])
			w.dc.ProcessInPlace(w.monoF32[:nFrames])
			discardRemain -= nFrames
			continue
		}
		frame := e.processChunk(ctx, w, stream, nBytes, nFrames)
		e.publishFrame(frame)
		published = true
	}
}

func (e *Engine) processChunk(ctx context.Context, w *streamWork, stream *CaptureStream, nBytes, nFrames int) AcousticFrame {
	sr := stream.SampleRate
	e.mu.Lock()
	chMode := e.settings.ChannelMode
	scaleMode := e.scaleMode
	sensThresh := e.settings.SensitivityThreshold()
	autoRec := e.settings.AutoRecordAnomaly
	cooldownSec := e.settings.AnomalyCooldownSec
	triggersEnabled := e.settings.TriggersEnabled
	trigDisp := e.triggers
	e.mu.Unlock()

	extractMonoChannel(w.rawBuf[:nBytes], stream.Channels, chMode, w.monoF32[:nFrames])
	w.dc.ProcessInPlace(w.monoF32[:nFrames])
	for i := range nFrames {
		w.monoS16[i] = int16(math.Round(float64(max(-0.99, min(0.99, w.monoF32[i]))) * 32767.0))
	}
	e.ingestRecordingSamples(w.monoS16[:nFrames], sr)

	win := w.monoF32[:nFrames]
	if len(win) > w.fftN {
		win = win[len(win)-w.fftN:]
	}
	w.plan.PowerSpectrum(win, w.powBuf)
	w.plan.MagnitudeDB(win, w.dbBuf)

	feats := dsp.ComputeSpectralFeatures(w.powBuf, w.prevPow, sr)
	feats.RMSDBFS, feats.PeakDBFS, feats.CrestFactor, feats.ZCR, feats.ClippingFlag =
		dsp.ComputeTimeFeatures(win)
	copy(w.prevPow, w.powBuf)

	n16 := dsp.DecimateTo16k(w.monoF32[:nFrames], sr, w.dec16Buf)
	w.pushDecHist(w.dec16Buf[:n16])
	w.decRing = append(w.decRing, w.dec16Buf[:n16]...)
	var lastMel [dsp.MLNumMels]float32
	pushedMel := false
	for len(w.decRing) >= dsp.MLFFTSize {
		lastMel = w.melFE.PushFrame(w.decRing[:dsp.MLFFTSize])
		pushedMel = true
		w.decRing = w.decRing[dsp.MLHopSize:]
	}

	pitch := w.yin.Detect(w.decHist[:w.decHistN], dsp.MLSampleRate)
	sigs := dsp.InspectSignals(win, w.dbBuf, sr)
	if sigs.MainsHumHz == 0 && w.decHistN >= 1400 {
		sigs.MainsHumHz, sigs.MainsHumDB = dsp.DetectMainsHum(w.decHist[:w.decHistN], dsp.MLSampleRate)
	}
	muted := e.playbackMuted.Load()
	dopRes, hetRes, ultraTXActive := e.stepUltraLabs(ctx, w.monoF32[:nFrames], sr)
	if ultraTXActive {
		muted = true
	}

	var baseAnom audioml.BandAnomaly
	var fused audioml.FusedAnomaly
	var beltRes dsp.BeltReading
	e.mu.Lock()
	if e.baseline.Learning() && !e.learnDeadline.IsZero() && time.Now().After(e.learnDeadline) {
		e.baseline.StopLearning()
	}
	if pushedMel && !muted {
		baseAnom = e.baseline.Update(&lastMel, w.melFE)
	}
	if !muted && n16 > 0 {
		e.belt.Push16k(w.dec16Buf[:n16])
		beltRes = e.belt.Evaluate()
	}
	learning := e.baseline.Learning()
	e.mu.Unlock()

	var bgRemainMs, seqRemainMs int
	w.mlTick++
	if e.models != nil && pushedMel && (w.mlTick%4 == 0 || w.lastSound.Label == "") {
		w.melFE.ExtractSoundNetTensor(&w.snIn)
		w.lastSound = e.models.SoundNet.InferSoundNet(&w.snWS, &w.snIn)
		w.envRing.Push(w.lastSound.Embedding)
		if e.shouldRunKWS() {
			w.lastKWS = e.models.KWSNet.InferKWSNet(&w.kwsWS, &w.snIn)
		}
		bgRemainMs, seqRemainMs = e.stepBackgroundAndSequence(w.lastSound, w.lastKWS, feats.RMSDBFS)
		if e.profiles != nil {
			w.lastMatches = e.profiles.MatchLive(w.lastSound.Embedding, &w.envRing, w.lastKWS)
			if trigDisp != nil {
				armed := !muted && triggersEnabled && e.triggerScreenActive.Load() && bgRemainMs == 0 && seqRemainMs == 0
				trigDisp.Evaluate(ctx, e.profiles.List(), w.lastMatches, feats.RMSDBFS, feats.PeakFreqHz, armed)
			}
		}
		w.melFE.ExtractAnomalyPatch(&w.aeIn)
		w.lastAE = e.models.AnomalyAE.InferAnomalyAE(&w.aeWS, &w.aeIn, w.melFE)
	}

	if !muted {
		e.mu.Lock()
		fused = e.fusion.Evaluate(baseAnom, w.lastAE, feats.Flux, sensThresh, w.melFE)
		if fused.Verdict == audioml.VerdictAnomaly && !learning && baseAnom.Ready && feats.RMSDBFS >= -52.0 {
			e.handleConfirmedAnomalyLocked(fused, w.lastSound.Label, sr, autoRec, cooldownSec)
		}
		e.mu.Unlock()
	}

	frame := AcousticFrame{
		Timestamp:       time.Now().UTC(),
		SampleRate:      sr,
		BackendLabel:    stream.BackendLabel,
		UltrasonicOK:    stream.UltrasonicOK,
		PlaybackMuted:   muted,
		Features:        feats,
		Pitch:           pitch,
		Belt:            beltRes,
		Signals:         sigs,
		Sound:           w.lastSound,
		KWS:             w.lastKWS,
		Baseline:        baseAnom,
		AnomalyAE:       w.lastAE,
		Fused:           fused,
		Doppler:         dopRes,
		Heterodyne:      hetRes,
		ProfileMatch:    w.lastMatches,
		BgCalibRemainMs: bgRemainMs,
		SeqRecRemainMs:  seqRemainMs,
		Learning:        learning,
		LowBandCols:     beltRes.LowBandCols,
	}
	if trigDisp != nil {
		if ev, seq := trigDisp.LatestEvent(); seq > 0 {
			evCopy := ev
			frame.LastTrigger = &evCopy
			frame.TriggerSeq = seq
		}
	}
	downsampleWaveform(win, &frame.Waveform)
	dsp.MapSpectrumToColumns(w.dbBuf, sr, scaleMode, 40, float64(sr)/2, frame.SpectrumCols[:])
	if sr >= 48000 {
		dsp.MapSpectrumToColumns(w.dbBuf, sr, dsp.ScaleLinear, 18000, float64(sr)/2, frame.UltraCols[:])
	}
	return frame
}

func (e *Engine) publishFrame(frame AcousticFrame) {
	e.mu.Lock()
	frame.Recording = e.recording
	if len(e.anomalyLogs) > 0 {
		frame.LastAutoClip = e.anomalyLogs[0].ClipName
	}
	e.latest = frame
	e.mu.Unlock()

	select {
	case e.framesCh <- frame:
	default:
		select {
		case <-e.framesCh:
		default:
		}
		e.framesCh <- frame
	}
}

func (e *Engine) ingestRecordingSamples(pcm []int16, sr int) {
	var saveSamples []int16
	var saveMeta wavfile.ClipMeta

	e.mu.Lock()
	e.ring.Push(pcm)
	if e.recording {
		maxManual := sr * 10
		if len(e.manualRec) < maxManual {
			take := min(len(pcm), maxManual-len(e.manualRec))
			e.manualRec = append(e.manualRec, pcm[:take]...)
		}
	}
	if e.postRemain > 0 {
		take := min(len(pcm), e.postRemain)
		e.postBuf = append(e.postBuf, pcm[:take]...)
		e.postRemain -= take
		if e.postRemain == 0 {
			saveSamples = e.postBuf
			e.postBuf = nil
			snap := e.latest
			saveMeta = wavfile.ClipMeta{
				TopClass:     snap.Sound.Label,
				Confidence:   snap.Sound.Confidence,
				PeakFreqHz:   snap.Fused.PeakFreqHz,
				RMSDBFS:      snap.Features.RMSDBFS,
				AnomalyScore: snap.Fused.FusedScore,
				Source:       "anomaly_auto",
			}
		}
	}
	e.mu.Unlock()

	if len(saveSamples) > 0 && e.library != nil {
		name := fmt.Sprintf("anom_%s", time.Now().Format("150405"))
		if saved, err := e.library.Save(name, sr, saveSamples, saveMeta); err == nil {
			e.mu.Lock()
			e.lastAutoSave = time.Now()
			if len(e.anomalyLogs) > 0 && e.anomalyLogs[0].ClipName == "" {
				e.anomalyLogs[0].ClipName = saved.Name
			}
			e.mu.Unlock()
		}
	}
}

func (e *Engine) handleConfirmedAnomalyLocked(fused audioml.FusedAnomaly, topClass string, sr int, autoRec bool, cooldownSec int) {
	if cooldownSec <= 0 {
		cooldownSec = 60
	}
	now := time.Now()
	if e.postRemain > 0 || now.Sub(e.lastAutoSave) < time.Duration(cooldownSec)*time.Second {
		return
	}
	e.lastAutoSave = now
	entry := AnomalyEventLog{
		Timestamp:  now.UTC(),
		Score:      fused.FusedScore,
		PeakFreqHz: fused.PeakFreqHz,
		TopClass:   topClass,
	}
	e.anomalyLogs = append([]AnomalyEventLog{entry}, e.anomalyLogs...)
	if len(e.anomalyLogs) > maxAnomalyLogs {
		e.anomalyLogs = e.anomalyLogs[:maxAnomalyLogs]
	}
	if autoRec && e.postRemain == 0 {
		pre := e.ring.Snapshot(sr * 2)
		e.postBuf = make([]int16, len(pre), len(pre)+sr*3)
		copy(e.postBuf, pre)
		e.postRemain = sr * 3
	}
}

func (w *streamWork) pushDecHist(samples []float32) {
	if len(samples) >= len(w.decHist) {
		copy(w.decHist[:], samples[len(samples)-len(w.decHist):])
		w.decHistN = len(w.decHist)
		return
	}
	avail := len(w.decHist) - w.decHistN
	if len(samples) > avail {
		shift := len(samples) - avail
		copy(w.decHist[:], w.decHist[shift:w.decHistN])
		w.decHistN -= shift
	}
	copy(w.decHist[w.decHistN:], samples)
	w.decHistN += len(samples)
}
