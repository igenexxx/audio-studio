package dsp

import "math"

const (
	// DopplerFFTSize is the complex baseband FFT size at 1000 Hz (3.906 Hz/bin = ~3.4 cm/s at 19.5 kHz).
	DopplerFFTSize = 256
	// DopplerBasebandRate is the decimated I/Q sample rate in Hz (+/- 500 Hz span).
	DopplerBasebandRate = 1000
	// DopplerDefaultCarrierHz is the CardputerZero ES8389 peak-SNR ultrasonic carrier (+25.2 dB verified).
	DopplerDefaultCarrierHz = 19500.0
	// SpeedOfSoundMS is air acoustic velocity at ~20 C.
	SpeedOfSoundMS = 343.0
)

// DopplerCarriers lists supported selectable ultrasonic Doppler carrier frequencies in Hz (SSOT).
var DopplerCarriers = []float64{18500, 19500, 20500, 21500}

// DopplerReading summarizes live ultrasonic Doppler radar motion & bipolar spectrum (-250..+250 Hz).
type DopplerReading struct {
	Active      bool                `json:"active"`
	CarrierHz   float64             `json:"carrier_hz"`
	CarrierDB   float32             `json:"carrier_db"`
	PeakShiftHz float32             `json:"peak_shift_hz"`
	VelocityMS  float32             `json:"velocity_ms"`
	ApproachDB  float32             `json:"approach_db"`
	RecedeDB    float32             `json:"recede_db"`
	State       string              `json:"state"` // "IDLE", "STILL", "APPROACH", "RECEDE", "WAVE"
	Spectrum    [DisplayBins]float32 `json:"spectrum"`
}

// DopplerAnalyzer performs zero-allocation ultrasonic carrier synthesis, I/Q baseband demodulation,
// 1 kHz decimation, 256-pt complex FFT, and motion/wave classification.
type DopplerAnalyzer struct {
	carrierHz  float64
	txPhase    float64
	rxPhase    float64
	accI       float64
	accQ       float64
	accCount   int
	ringI      [DopplerFFTSize]float32
	ringQ      [DopplerFFTSize]float32
	ringPos    int
	filled     int
	win        [DopplerFFTSize]float32
	fftRe      [DopplerFFTSize]float32
	fftIm      [DopplerFFTSize]float32
	noiseFloor float32
	lastDir    int // +1 approach, -1 recede
	dirHold    int
	waveHold   int
	latest     DopplerReading
}

// NewDopplerAnalyzer constructs a zero-allocation ultrasonic Doppler radar processor.
func NewDopplerAnalyzer() *DopplerAnalyzer {
	d := &DopplerAnalyzer{
		carrierHz:  DopplerDefaultCarrierHz,
		noiseFloor: -82,
		latest: DopplerReading{
			CarrierHz: DopplerDefaultCarrierHz,
			State:     "IDLE",
		},
	}
	for i := range DopplerFFTSize {
		d.win[i] = float32(0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(DopplerFFTSize-1)))
		if i < DisplayBins {
			d.latest.Spectrum[i] = float32(DBFloor)
		}
	}
	return d
}

// SetCarrierHz updates the ultrasonic carrier frequency and resets phase/buffers cleanly.
func (d *DopplerAnalyzer) SetCarrierHz(hz float64) {
	if hz < 16000 || hz > 24000 {
		hz = DopplerDefaultCarrierHz
	}
	if d.carrierHz != hz {
		d.carrierHz = hz
		d.Reset()
	}
}

// CarrierHz returns the active Doppler carrier frequency in Hz.
func (d *DopplerAnalyzer) CarrierHz() float64 { return d.carrierHz }

// Reset clears baseband history and motion state.
func (d *DopplerAnalyzer) Reset() {
	d.txPhase = 0
	d.rxPhase = 0
	d.accI = 0
	d.accQ = 0
	d.accCount = 0
	clear(d.ringI[:])
	clear(d.ringQ[:])
	d.ringPos = 0
	d.filled = 0
	d.noiseFloor = -82
	d.lastDir = 0
	d.dirHold = 0
	d.waveHold = 0
	d.latest = DopplerReading{
		CarrierHz: d.carrierHz,
		State:     "IDLE",
	}
	for i := range DisplayBins {
		d.latest.Spectrum[i] = float32(DBFloor)
	}
}

// SynthesizeCarrierStereo writes phase-continuous stereo S16_LE carrier samples (amplitude capped <= 0.50).
func (d *DopplerAnalyzer) SynthesizeCarrierStereo(dst []int16, sampleRate int, amp float32) {
	if sampleRate <= 0 || len(dst) < 2 {
		return
	}
	amp = max(float32(0.05), min(float32(0.50), amp))
	step := 2.0 * math.Pi * d.carrierHz / float64(sampleRate)
	scale := float64(amp) * 32767.0
	frames := len(dst) / 2
	for i := range frames {
		v := int16(math.Round(math.Sin(d.txPhase) * scale))
		dst[2*i] = v
		dst[2*i+1] = v
		d.txPhase += step
		if d.txPhase >= 2.0*math.Pi {
			d.txPhase -= 2.0 * math.Pi
		}
	}
}

// ProcessMono ingests captured mono float32 samples at sampleRate, demodulates I/Q to 1 kHz,
// and updates the Doppler spectrum & motion reading (0 allocs).
func (d *DopplerAnalyzer) ProcessMono(samples []float32, sampleRate int, active bool) DopplerReading {
	if !active || sampleRate < 48000 || len(samples) == 0 {
		d.latest.Active = false
		d.latest.State = "IDLE"
		return d.latest
	}
	decim := max(1, sampleRate/DopplerBasebandRate)
	step := 2.0 * math.Pi * d.carrierHz / float64(sampleRate)
	pushed := 0
	for _, x := range samples {
		xf := float64(x)
		d.accI += xf * math.Cos(d.rxPhase)
		d.accQ -= xf * math.Sin(d.rxPhase)
		d.rxPhase += step
		if d.rxPhase >= 2.0*math.Pi {
			d.rxPhase -= 2.0 * math.Pi
		}
		d.accCount++
		if d.accCount >= decim {
			inv := 2.0 / float64(d.accCount)
			d.ringI[d.ringPos] = float32(d.accI * inv)
			d.ringQ[d.ringPos] = float32(d.accQ * inv)
			d.ringPos = (d.ringPos + 1) % DopplerFFTSize
			if d.filled < DopplerFFTSize {
				d.filled++
			}
			d.accI = 0
			d.accQ = 0
			d.accCount = 0
			pushed++
		}
	}
	if pushed > 0 && d.filled >= 64 {
		d.evaluateFFT()
	}
	d.latest.Active = true
	d.latest.CarrierHz = d.carrierHz
	return d.latest
}

func (d *DopplerAnalyzer) evaluateFFT() {
	start := (d.ringPos - d.filled + DopplerFFTSize) % DopplerFFTSize
	// Compute I/Q mean (direct carrier leakage) so DC spike does not swamp sidebands.
	var meanI, meanQ float32
	for i := range d.filled {
		idx := (start + i) % DopplerFFTSize
		meanI += d.ringI[idx]
		meanQ += d.ringQ[idx]
	}
	invN := float32(1.0 / float64(d.filled))
	meanI *= invN
	meanQ *= invN
	carrierMag := float32(math.Sqrt(float64(meanI*meanI + meanQ*meanQ)))
	d.latest.CarrierDB = max(float32(DBFloor), float32(20.0*math.Log10(max(1e-6, float64(carrierMag)))))

	clear(d.fftRe[:])
	clear(d.fftIm[:])
	for i := range d.filled {
		idx := (start + i) % DopplerFFTSize
		w := d.win[i]
		d.fftRe[i] = (d.ringI[idx] - meanI) * w
		d.fftIm[i] = (d.ringQ[idx] - meanQ) * w
	}
	complexFFTInPlace(&d.fftRe, &d.fftIm)

	const binHz = float32(DopplerBasebandRate) / float32(DopplerFFTSize) // 3.90625 Hz
	const scale = float32(1.0 / float64(DopplerFFTSize))

	// Map -250 Hz .. +250 Hz (128 bins -> 64 DisplayBins, 2 bins per column).
	var appPeak, recPeak float32 = float32(DBFloor), float32(DBFloor)
	var appBin, recBin int
	var outerSum float32
	outerCnt := 0

	for col := range DisplayBins {
		// Signed bin index centered at 0: -64 .. +62 (2 bins per display column).
		signedB := (col - DisplayBins/2) * 2
		bestDB := float32(DBFloor)
		for off := range 2 {
			sb := signedB + off
			k := (sb + DopplerFFTSize) % DopplerFFTSize
			mag2 := (d.fftRe[k]*d.fftRe[k] + d.fftIm[k]*d.fftIm[k]) * scale * scale
			db := max(float32(DBFloor), float32(10.0*math.Log10(max(1e-12, float64(mag2)))))
			if db > bestDB {
				bestDB = db
			}
			absB := sb
			if absB < 0 {
				absB = -absB
			}
			// Guard band +/- 12 Hz (3 bins) around DC carrier; inspect 12..220 Hz.
			if sb >= 3 && sb <= 56 && db > appPeak {
				appPeak = db
				appBin = sb
			} else if sb <= -3 && sb >= -56 && db > recPeak {
				recPeak = db
				recBin = sb
			}
			if absB >= 58 && absB <= 64 {
				outerSum += db
				outerCnt++
			}
		}
		d.latest.Spectrum[col] = bestDB
	}

	if outerCnt > 0 {
		obsFloor := outerSum / float32(outerCnt)
		d.noiseFloor = d.noiseFloor*0.90 + obsFloor*0.10
	}
	thresh := d.noiseFloor + 9.5

	d.latest.ApproachDB = appPeak
	d.latest.RecedeDB = recPeak
	if d.dirHold > 0 {
		d.dirHold--
	}
	if d.waveHold > 0 {
		d.waveHold--
	}

	dir := 0
	var peakHz float32
	if appPeak > thresh && appPeak >= recPeak+1.5 {
		dir = 1
		peakHz = float32(appBin) * binHz
	} else if recPeak > thresh && recPeak >= appPeak+1.5 {
		dir = -1
		peakHz = float32(recBin) * binHz
	}

	if dir != 0 {
		if d.lastDir != 0 && d.lastDir != dir && d.dirHold > 0 {
			d.waveHold = 14
		}
		d.lastDir = dir
		d.dirHold = 16
	}

	d.latest.PeakShiftHz = peakHz
	d.latest.VelocityMS = float32(float64(peakHz) * SpeedOfSoundMS / (2.0 * d.carrierHz))
	switch {
	case d.waveHold > 0:
		d.latest.State = "WAVE"
	case dir > 0:
		d.latest.State = "APPROACH"
	case dir < 0:
		d.latest.State = "RECEDE"
	default:
		d.latest.State = "STILL"
	}
}

// complexFFTInPlace computes an in-place radix-2 Cooley-Tukey complex FFT of length DopplerFFTSize (0 allocs).
func complexFFTInPlace(re, im *[DopplerFFTSize]float32) {
	const n = DopplerFFTSize
	j := 0
	for i := 1; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		angStep := -2.0 * math.Pi / float64(size)
		wStepRe := float32(math.Cos(angStep))
		wStepIm := float32(math.Sin(angStep))
		for start := 0; start < n; start += size {
			wRe, wIm := float32(1.0), float32(0.0)
			for k := range half {
				u := start + k
				v := u + half
				tRe := wRe*re[v] - wIm*im[v]
				tIm := wRe*im[v] + wIm*re[v]
				re[v] = re[u] - tRe
				im[v] = im[u] - tIm
				re[u] += tRe
				im[u] += tIm
				nextRe := wRe*wStepRe - wIm*wStepIm
				wIm = wRe*wStepIm + wIm*wStepRe
				wRe = nextRe
			}
		}
	}
}
