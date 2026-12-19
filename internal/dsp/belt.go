package dsp

import (
	"math"
	"slices"
)

const (
	// BeltSampleRate is the 8:1 decimated 2 kHz rate giving 1.953 Hz/bin across 0..1000 Hz.
	BeltSampleRate = 2000
	// BeltFFTSize is the 1024-sample window (512 ms) for high-resolution sub-500 Hz analysis.
	BeltFFTSize = 1024
	// BeltMinHz and BeltMaxHz bound GT2 3D-printer belt fundamental frequencies.
	BeltMinHz = 45.0
	BeltMaxHz = 340.0
	// LowBandMinHz and LowBandMaxHz bound the high-res 30-500 Hz Spectrum Waterfall zoom.
	LowBandMinHz = 30.0
	LowBandMaxHz = 500.0

	beltDecimFactor = MLSampleRate / BeltSampleRate // 8 (16 kHz -> 2 kHz)
	beltHistoryCap  = 5
	beltMinPeakDB   = -58.0
	beltMinSNRDB    = 10.5
	beltToleranceHz = 3.0
)

// BeltPreset defines common 3D-printer GT2 belt target frequencies (SSOT).
type BeltPreset struct {
	Name     string
	TargetHz float32
}

// BeltPresets lists standard CoreXY / Cartesian belt tuning targets.
var BeltPresets = []BeltPreset{
	{Name: "K1C / Voron", TargetHz: 110.0},
	{Name: "CoreXY 95Hz", TargetHz: 95.0},
	{Name: "Prusa MK4", TargetHz: 85.0},
	{Name: "Short 140Hz", TargetHz: 140.0},
}

// BeltReading holds one live + pluck-locked high-resolution belt tension measurement.
type BeltReading struct {
	LiveHz      float32 `json:"live_hz"`
	LiveDB      float32 `json:"live_db"`
	LiveSNR     float32 `json:"live_snr"`
	LiveActive  bool    `json:"live_active"`
	LockedHz    float32 `json:"locked_hz"`
	LockedDB    float32 `json:"locked_db"`
	MedianHz    float32 `json:"median_hz"`
	PluckCount  int     `json:"pluck_count"`
	TargetHz    float32 `json:"target_hz"`
	DeltaHz     float32 `json:"delta_hz"`
	Advice      string  `json:"advice"` // "PLUCK", "TIGHTEN", "OK", "LOOSEN"
	LowBandCols [DisplayBins]float32 `json:"-"`
}

// BeltAnalyzer performs 0-alloc 2 kHz decimation, 1024-pt high-res FFT (1.95 Hz/bin),
// harmonic-safe fundamental detection, and automatic pluck peak-hold tracking.
type BeltAnalyzer struct {
	fft        *FFTPlan
	ring       [BeltFFTSize]float32
	ringPos    int
	filled     int
	linearBuf  [BeltFFTSize]float32
	powBuf     [BeltFFTSize/2 + 1]float32
	dbBuf      [BeltFFTSize/2 + 1]float32
	decAcc     float32
	decCnt     int
	decLP      float32

	targetHz   float32
	inPluck    bool
	pluckBestF float32
	pluckBestD float32
	pluckBestS float32
	quietTicks int
	lockedHz   float32
	lockedDB   float32
	history    [beltHistoryCap]float32
	histCount  int
	histPos    int
}

// NewBeltAnalyzer creates a high-resolution 3D-printer belt frequency analyzer.
func NewBeltAnalyzer() *BeltAnalyzer {
	b := &BeltAnalyzer{
		fft:      NewFFTPlan(BeltFFTSize, WindowHann),
		targetHz: BeltPresets[0].TargetHz,
	}
	for i := range b.dbBuf {
		b.dbBuf[i] = float32(DBFloor)
	}
	return b
}

// SetTargetHz configures the belt target frequency in Hz (clamped to [50..300]).
func (b *BeltAnalyzer) SetTargetHz(hz float32) {
	if hz < 50 {
		hz = 50
	} else if hz > 300 {
		hz = 300
	}
	b.targetHz = hz
}

// TargetHz returns the active target frequency.
func (b *BeltAnalyzer) TargetHz() float32 { return b.targetHz }

// ResetPlucks clears locked pluck reading and 5-pluck median history.
func (b *BeltAnalyzer) ResetPlucks() {
	b.inPluck = false
	b.pluckBestF = 0
	b.pluckBestD = float32(DBFloor)
	b.pluckBestS = 0
	b.quietTicks = 0
	b.lockedHz = 0
	b.lockedDB = float32(DBFloor)
	b.histCount = 0
	b.histPos = 0
	clear(b.history[:])
}

// Push16k ingests decimated 16 kHz mono samples, applies anti-alias LPF + 8:1 decimation to 2 kHz,
// and updates the 1024-sample high-resolution ring buffer (0 allocs).
func (b *BeltAnalyzer) Push16k(samples16k []float32) {
	// 1st-order IIR LPF at ~480 Hz (alpha = 0.18 at 16 kHz) + 8-sample boxcar -> clean anti-alias.
	const alpha = float32(0.22)
	for _, x := range samples16k {
		b.decLP += alpha * (x - b.decLP)
		b.decAcc += b.decLP
		b.decCnt++
		if b.decCnt == beltDecimFactor {
			b.ring[b.ringPos] = b.decAcc * (1.0 / float32(beltDecimFactor))
			b.ringPos = (b.ringPos + 1) % BeltFFTSize
			if b.filled < BeltFFTSize {
				b.filled++
			}
			b.decAcc = 0
			b.decCnt = 0
		}
	}
}

// Evaluate computes the high-res 30-500 Hz spectrum and harmonic-verified belt fundamental (0 allocs).
func (b *BeltAnalyzer) Evaluate() BeltReading {
	res := BeltReading{
		LiveDB:   float32(DBFloor),
		LockedHz: b.lockedHz,
		LockedDB: b.lockedDB,
		MedianHz: b.medianHz(),
		PluckCount: b.histCount,
		TargetHz: b.targetHz,
		Advice:   "PLUCK",
	}
	for i := range res.LowBandCols {
		res.LowBandCols[i] = float32(DBFloor)
	}
	if b.filled < BeltFFTSize/2 {
		return res
	}

	// Unwrap ring chronologically into linearBuf.
	start := b.ringPos
	if b.filled < BeltFFTSize {
		clear(b.linearBuf[:])
		copy(b.linearBuf[BeltFFTSize-b.filled:], b.ring[:b.filled])
	} else {
		nTail := BeltFFTSize - start
		copy(b.linearBuf[:nTail], b.ring[start:])
		copy(b.linearBuf[nTail:], b.ring[:start])
	}

	b.fft.PowerSpectrum(b.linearBuf[:], b.powBuf[:])
	b.fft.MagnitudeDB(b.linearBuf[:], b.dbBuf[:])
	MapSpectrumToColumns(b.dbBuf[:], BeltSampleRate, ScaleLinear, LowBandMinHz, LowBandMaxHz, res.LowBandCols[:])

	freq, peakDB, snr, active := b.detectFundamental()
	res.LiveHz = freq
	res.LiveDB = peakDB
	res.LiveSNR = snr
	res.LiveActive = active

	b.updatePluckState(freq, peakDB, snr, active)

	res.LockedHz = b.lockedHz
	res.LockedDB = b.lockedDB
	res.MedianHz = b.medianHz()
	res.PluckCount = b.histCount

	refHz := res.LockedHz
	if refHz <= 0 && active {
		refHz = freq
	}
	if refHz > 0 {
		res.DeltaHz = refHz - b.targetHz
		switch {
		case res.DeltaHz < -beltToleranceHz:
			res.Advice = "TIGHTEN"
		case res.DeltaHz > beltToleranceHz:
			res.Advice = "LOOSEN"
		default:
			res.Advice = "OK"
		}
	}
	return res
}

func (b *BeltAnalyzer) detectFundamental() (float32, float32, float32, bool) {
	binHz := float64(BeltSampleRate) / float64(BeltFFTSize) // 1.953125 Hz/bin
	loBin := max(2, int(math.Floor(BeltMinHz/binHz)))
	hiBin := min(len(b.dbBuf)-2, int(math.Ceil(BeltMaxHz/binHz)))

	var sumDB float64
	bestBin := loBin
	bestDB := float32(DBFloor)
	for i := loBin; i <= hiBin; i++ {
		d := b.dbBuf[i]
		sumDB += float64(d)
		if d > bestDB {
			bestDB = d
			bestBin = i
		}
	}
	floorDB := float32(sumDB / float64(hiBin-loBin+1))
	snr := bestDB - floorDB
	if bestDB < beltMinPeakDB || snr < beltMinSNRDB {
		return 0, bestDB, snr, false
	}

	// Sub-harmonic verification: prevent locking onto 2nd harmonic (2*F0) when F0 is strong.
	halfBin := bestBin / 2
	if halfBin >= loBin {
		subBin := halfBin
		subDB := b.dbBuf[halfBin]
		for off := -1; off <= 1; off++ {
			cand := halfBin + off
			if cand >= loBin && b.dbBuf[cand] > subDB {
				subDB = b.dbBuf[cand]
				subBin = cand
			}
		}
		if subDB >= bestDB-9.0 && (subDB-floorDB) >= 8.0 {
			bestBin = subBin
			bestDB = subDB
			snr = bestDB - floorDB
		}
	}

	refined := parabolicPeakBin(b.powBuf[:], bestBin)
	return float32(refined * binHz), bestDB, snr, true
}

func (b *BeltAnalyzer) updatePluckState(freq, peakDB, snr float32, active bool) {
	if active {
		b.quietTicks = 0
		if !b.inPluck {
			b.inPluck = true
			b.pluckBestF = freq
			b.pluckBestD = peakDB
			b.pluckBestS = snr
		} else if peakDB > b.pluckBestD || (peakDB >= b.pluckBestD-2.0 && snr > b.pluckBestS) {
			b.pluckBestF = freq
			b.pluckBestD = peakDB
			b.pluckBestS = snr
		}
		// Update live locked display immediately with strongest peak seen during current pluck.
		b.lockedHz = b.pluckBestF
		b.lockedDB = b.pluckBestD
		return
	}

	if b.inPluck {
		b.quietTicks++
		if b.quietTicks >= 3 {
			b.commitPluck(b.pluckBestF, b.pluckBestD)
			b.inPluck = false
			b.quietTicks = 0
		}
	}
}

func (b *BeltAnalyzer) commitPluck(freq, peakDB float32) {
	if freq <= 0 {
		return
	}
	b.lockedHz = freq
	b.lockedDB = peakDB
	b.history[b.histPos] = freq
	b.histPos = (b.histPos + 1) % beltHistoryCap
	if b.histCount < beltHistoryCap {
		b.histCount++
	}
}

func (b *BeltAnalyzer) medianHz() float32 {
	if b.histCount == 0 {
		return b.lockedHz
	}
	var tmp [beltHistoryCap]float32
	copy(tmp[:b.histCount], b.history[:b.histCount])
	slices.Sort(tmp[:b.histCount])
	mid := b.histCount / 2
	if b.histCount%2 == 1 {
		return tmp[mid]
	}
	return 0.5 * (tmp[mid-1] + tmp[mid])
}
