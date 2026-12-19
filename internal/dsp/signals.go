package dsp

import "math"

var (
	dtmfRowFreqs = [4]float64{697, 770, 852, 941}
	dtmfColFreqs = [4]float64{1209, 1336, 1477, 1633}
	dtmfKeys     = [4][4]byte{
		{'1', '2', '3', 'A'},
		{'4', '5', '6', 'B'},
		{'7', '8', '9', 'C'},
		{'*', '0', '#', 'D'},
	}
)

// SignalInspection aggregates deterministic narrowband/ultrasonic/telecom detections.
type SignalInspection struct {
	DTMFDigit        string  `json:"dtmf_digit,omitempty"`
	DTMFSNR          float32 `json:"dtmf_snr,omitempty"`
	MainsHumHz       float32 `json:"mains_hum_hz,omitempty"`
	MainsHumDB       float32 `json:"mains_hum_db,omitempty"`
	UltrasonicActive bool    `json:"ultrasonic_active"`
	UltrasonicKind   string  `json:"ultrasonic_kind,omitempty"`
	UltrasonicFreqHz float32 `json:"ultrasonic_freq_hz,omitempty"`
	UltrasonicPeakDB float32 `json:"ultrasonic_peak_db,omitempty"`
	AlarmDetected    bool    `json:"alarm_detected"`
	AlarmKind        string  `json:"alarm_kind,omitempty"`
}

// GoertzelPower evaluates Hann-windowed normalized single-frequency power at targetHz (0 allocs).
func GoertzelPower(samples []float32, sampleRate int, targetHz float64) float32 {
	n := len(samples)
	if n < 16 || sampleRate <= 0 || targetHz <= 0 || targetHz >= float64(sampleRate)/2.0 {
		return 0
	}
	omega := 2.0 * math.Pi * targetHz / float64(sampleRate)
	coeff := 2.0 * math.Cos(omega)
	invNm1 := 2.0 * math.Pi / float64(n-1)
	var s1, s2 float64
	for i, x := range samples {
		w := 0.5 * (1.0 - math.Cos(invNm1*float64(i)))
		s0 := float64(x)*w + coeff*s1 - s2
		s2 = s1
		s1 = s0
	}
	power := s1*s1 + s2*s2 - coeff*s1*s2
	// Compensate Hann window coherent gain (0.5 -> power factor 4).
	return float32(max(0.0, (4.0*power)/float64(n*n)))
}

// DetectDTMF applies the 8-tone Goertzel matrix with twist & harmonic rejection (0 allocs).
func DetectDTMF(samples []float32, sampleRate int) (byte, float32, bool) {
	if len(samples) < 256 || sampleRate < 8000 {
		return 0, 0, false
	}
	var totalEnergy float64
	for _, x := range samples {
		totalEnergy += float64(x) * float64(x)
	}
	meanEnergy := totalEnergy / float64(len(samples))
	if meanEnergy < 1e-4 {
		return 0, 0, false
	}

	bestRow, rowP, rowSecond := bestGoertzel(samples, sampleRate, dtmfRowFreqs)
	bestCol, colP, colSecond := bestGoertzel(samples, sampleRate, dtmfColFreqs)

	if rowP < 1e-4 || colP < 1e-4 {
		return 0, 0, false
	}
	// Twist check: row and column amplitudes within ~10 dB.
	ratio := rowP / max(colP, 1e-9)
	if ratio < 0.10 || ratio > 10.0 {
		return 0, 0, false
	}
	// Dominance over second-strongest tone in each group + second harmonic rejection.
	if rowP < rowSecond*4.5 || colP < colSecond*4.5 {
		return 0, 0, false
	}
	rowHarm := GoertzelPower(samples, sampleRate, dtmfRowFreqs[bestRow]*2.0)
	colHarm := GoertzelPower(samples, sampleRate, dtmfColFreqs[bestCol]*2.0)
	if rowHarm > rowP*0.5 || colHarm > colP*0.5 {
		return 0, 0, false
	}
	// Fraction of total signal power carried by the DTMF pair.
	dtmfFrac := float64(rowP+colP) * 2.0 / max(meanEnergy, 1e-9)
	if dtmfFrac < 0.30 {
		return 0, 0, false
	}
	snr := float32(10.0 * math.Log10(float64(min(rowP, colP))/max(float64(max(rowSecond, colSecond)), 1e-9)))
	return dtmfKeys[bestRow][bestCol], snr, true
}

func bestGoertzel(samples []float32, sr int, freqs [4]float64) (idx int, best, second float32) {
	for i, f := range freqs {
		p := GoertzelPower(samples, sr, f)
		if p > best {
			second = best
			best = p
			idx = i
		} else if p > second {
			second = p
		}
	}
	return idx, best, second
}

// InspectSignals runs DTMF, 50/60 Hz mains hum, T3/T4 alarm tone, and 18-48 kHz ultrasonic detection.
func InspectSignals(samples []float32, dbBins []float32, sampleRate int) SignalInspection {
	var res SignalInspection
	if digit, snr, ok := DetectDTMF(samples, sampleRate); ok {
		res.DTMFDigit = string(digit)
		res.DTMFSNR = snr
	}
	if len(dbBins) < 16 || sampleRate <= 0 {
		return res
	}
	nyq := float64(sampleRate) / 2.0
	binHz := nyq / float64(len(dbBins)-1)

	res.MainsHumHz, res.MainsHumDB = DetectMainsHum(samples, sampleRate)
	res.AlarmDetected, res.AlarmKind = detectAlarmBand(dbBins, binHz)
	if sampleRate >= 44100 {
		res.UltrasonicActive, res.UltrasonicKind, res.UltrasonicFreqHz, res.UltrasonicPeakDB =
			detectUltrasonic(dbBins, binHz, nyq)
	}
	return res
}

// DetectMainsHum inspects a >=80 ms window for 50 Hz vs 60 Hz mains hum and its 2nd harmonic.
func DetectMainsHum(samples []float32, sampleRate int) (float32, float32) {
	// Require at least ~80 ms so 50 Hz vs 60 Hz vs 85 Hz reference resolve cleanly.
	minSamples := (sampleRate * 80) / 1000
	if len(samples) < max(512, minSamples) {
		return 0, float32(DBFloor)
	}
	p50 := GoertzelPower(samples, sampleRate, 50.0) + 0.5*GoertzelPower(samples, sampleRate, 100.0)
	p60 := GoertzelPower(samples, sampleRate, 60.0) + 0.5*GoertzelPower(samples, sampleRate, 120.0)
	pRef := GoertzelPower(samples, sampleRate, 85.0) + 1e-9
	if p50 > p60*1.4 && p50 > pRef*10.0 && p50 > 1e-5 {
		return 50.0, float32(max(DBFloor, 10.0*math.Log10(float64(p50))))
	}
	if p60 > p50*1.4 && p60 > pRef*10.0 && p60 > 1e-5 {
		return 60.0, float32(max(DBFloor, 10.0*math.Log10(float64(p60))))
	}
	return 0, float32(DBFloor)
}

func detectAlarmBand(dbBins []float32, binHz float64) (bool, string) {
	lo := max(1, int(math.Floor(2900.0/binHz)))
	hi := min(len(dbBins)-1, int(math.Ceil(3450.0/binHz)))
	if hi <= lo {
		return false, ""
	}
	peak := float32(DBFloor)
	var sum float64
	for b := lo; b <= hi; b++ {
		if dbBins[b] > peak {
			peak = dbBins[b]
		}
		sum += float64(dbBins[b])
	}
	mean := float32(sum / float64(hi-lo+1))
	if peak > -32.0 && (peak-mean) > 14.0 {
		return true, "Smoke_T3_3kHz"
	}
	return false, ""
}

func detectUltrasonic(dbBins []float32, binHz, nyq float64) (bool, string, float32, float32) {
	lo := max(1, int(math.Floor(18000.0/binHz)))
	hi := min(len(dbBins)-1, int(math.Floor(min(47000.0, nyq-500.0)/binHz)))
	if hi <= lo+2 {
		return false, "", 0, float32(DBFloor)
	}
	peak := float32(DBFloor)
	bestBin := lo
	var sum float64
	for b := lo; b <= hi; b++ {
		if dbBins[b] > peak {
			peak = dbBins[b]
			bestBin = b
		}
		sum += float64(dbBins[b])
	}
	floor := float32(sum / float64(hi-lo+1))
	if peak < -62.0 || (peak-floor) < 12.0 {
		return false, "", 0, peak
	}
	freq := float32(float64(bestBin) * binHz)
	kind := "Coil_Whine_SMPS"
	switch {
	case freq >= 18000 && freq <= 22500:
		kind = "Ultrasonic_Beacon"
	case freq > 22500 && freq <= 30000:
		kind = "Pest_Repeller_US"
	}
	return true, kind, freq, peak
}
