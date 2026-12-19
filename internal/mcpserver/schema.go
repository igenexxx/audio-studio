package mcpserver

// ToolDef describes one MCP tool entry returned by tools/list (SSOT).
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolCatalog returns the canonical Audio Studio MCP tool definitions.
func ToolCatalog() []ToolDef {
	return []ToolDef{
		{
			Name:        "audio_status",
			Description: "Return ES8389/PipeWire/SIM codec status, sample rate, mixer PGA/ALC, loaded .czml INT8 model hashes, and latest live dBFS.",
			InputSchema: objSchema(nil, nil),
		},
		{
			Name:        "audio_listen_classify",
			Description: "Capture live audio for duration_ms (500..5000 ms) and run SoundNet-2D (28 classes + 32D embedding), YIN pitch, and spectral diagnostics.",
			InputSchema: objSchema(map[string]any{
				"duration_ms": map[string]any{"type": "integer", "minimum": 500, "maximum": 5000, "description": "Capture window in milliseconds (default 1200)"},
			}, nil),
		},
		{
			Name:        "audio_spectrum_snapshot",
			Description: "Return 64-bin live spectrum (LOG/LIN/MEL or 30-500 Hz high-res bass_500hz), per-bar {bar, freq_hz, db} readings, dominant peak, and 18-48 kHz ultrasonic band snapshot.",
			InputSchema: objSchema(map[string]any{
				"sample_rate": map[string]any{"type": "integer", "enum": []int{16000, 48000, 96000}, "description": "Optional rate override (96000 enables direct ALSA ultrasonic)"},
				"scale":       map[string]any{"type": "string", "enum": []string{"log", "lin", "mel"}, "description": "Frequency scale mapping"},
				"band":        map[string]any{"type": "string", "enum": []string{"full", "bass_500hz"}, "description": "full (40Hz..Nyquist) or bass_500hz (high-res 30-500 Hz 2 kHz FFT)"},
			}, nil),
		},
		{
			Name:        "audio_belt_measure",
			Description: "Measure 3D-printer GT2 belt pluck frequency (45-340 Hz, +/-0.2 Hz high-res 2 kHz FFT with sub-harmonic verification, 5-pluck median, and TIGHTEN/OK/LOOSEN advice).",
			InputSchema: objSchema(map[string]any{
				"target_hz":   map[string]any{"type": "number", "minimum": 50, "maximum": 300, "description": "Optional target belt frequency in Hz (default 110 Hz K1C/Voron)"},
				"duration_ms": map[string]any{"type": "integer", "minimum": 300, "maximum": 5000, "description": "Wait window for pluck capture in milliseconds (default 800)"},
				"reset":       map[string]any{"type": "boolean", "description": "If true, clear locked pluck and 5-pluck history before measuring"},
			}, nil),
		},
		{
			Name:        "audio_anomaly_check",
			Description: "Optionally learn room/machine baseline (learn_sec) or inspect current fused BandBaseline + AnomalyAE-2D anomaly score, verdict, per-band heat, and log.",
			InputSchema: objSchema(map[string]any{
				"learn_sec": map[string]any{"type": "integer", "minimum": 0, "maximum": 15, "description": "If >0, trigger baseline calibration for learn_sec seconds"},
			}, nil),
		},
		{
			Name:        "audio_decode_signals",
			Description: "Run deterministic Goertzel DTMF, 50/60 Hz mains hum, T3/T4 smoke alarm, and 18-48 kHz ultrasonic carrier/coil-whine inspection.",
			InputSchema: objSchema(nil, nil),
		},
		{
			Name:        "audio_recordings_list",
			Description: "List saved .wav recordings and metadata inside ~/audio-studio/recordings/.",
			InputSchema: objSchema(nil, nil),
		},
		{
			Name:        "audio_recording_analyze",
			Description: "Run offline DSP, SoundNet-2D, AnomalyAE-2D, YIN pitch, and signal decoders on a saved .wav recording.",
			InputSchema: objSchema(map[string]any{
				"filename": map[string]any{"type": "string", "description": "Basename of the .wav file inside ~/audio-studio/recordings/"},
			}, []string{"filename"}),
		},
		{
			Name:        "audio_recording_delete",
			Description: "Delete a saved .wav recording inside ~/audio-studio/recordings/. Requires explicit confirm=true.",
			InputSchema: objSchema(map[string]any{
				"filename": map[string]any{"type": "string", "description": "Basename of the .wav file to delete"},
				"confirm":  map[string]any{"type": "boolean", "description": "Must be true to confirm deletion"},
			}, []string{"filename", "confirm"}),
		},
		{
			Name:        "audio_profile_enroll",
			Description: "Enroll the live sound's 32D SupCon embedding under a custom profile name for on-device Few-Shot matching.",
			InputSchema: objSchema(map[string]any{
				"name": map[string]any{"type": "string", "description": "Profile name (e.g. K1C_Fan_Normal, Doorbell)"},
			}, []string{"name"}),
		},
		{
			Name:        "audio_profile_match",
			Description: "List enrolled 32D custom acoustic profiles (including bound script triggers) and top-3 cosine similarity matches against the live audio frame.",
			InputSchema: objSchema(nil, nil),
		},
		{
			Name:        "audio_profile_set_trigger",
			Description: "Bind, update, or clear an executable script trigger on an enrolled 32D sound profile. Fires automatically only while Sound Match (32D) is open.",
			InputSchema: objSchema(map[string]any{
				"name":           map[string]any{"type": "string", "description": "Enrolled profile name"},
				"script_path":    map[string]any{"type": "string", "description": "Path to executable script (empty string clears trigger)"},
				"enabled":        map[string]any{"type": "boolean", "description": "Enable or pause trigger for this profile"},
				"min_similarity": map[string]any{"type": "number", "minimum": 0.50, "maximum": 0.98, "description": "Optional cosine similarity threshold (default 0.76)"},
				"cooldown_sec":   map[string]any{"type": "integer", "minimum": 2, "maximum": 300, "description": "Optional cooldown between launches in seconds (default 10)"},
			}, []string{"name"}),
		},
		{
			Name:        "audio_profile_test_trigger",
			Description: "Manually test-execute the script bound to a custom sound profile and log the launch event. Requires confirm_exec=true.",
			InputSchema: objSchema(map[string]any{
				"name":         map[string]any{"type": "string", "description": "Enrolled profile name with a bound script"},
				"confirm_exec": map[string]any{"type": "boolean", "description": "Must be true to permit executing the external script"},
			}, []string{"name", "confirm_exec"}),
		},
		{
			Name:        "audio_trigger_logs_list",
			Description: "List newest-first script trigger launch events persisted in ~/audio-studio/trigger_log.jsonl.",
			InputSchema: objSchema(map[string]any{
				"limit":   map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "Maximum events to return (default 50)"},
				"profile": map[string]any{"type": "string", "description": "Optional profile name filter"},
			}, nil),
		},
		{
			Name:        "audio_trigger_logs_clear",
			Description: "Clear all persisted script trigger launch logs (~/audio-studio/trigger_log.jsonl). Requires confirm=true.",
			InputSchema: objSchema(map[string]any{
				"confirm": map[string]any{"type": "boolean", "description": "Must be true to confirm clearing logs"},
			}, []string{"confirm"}),
		},
		{
			Name:        "audio_profile_calibrate_background",
			Description: "Capture room ambient noise (1000..8000 ms) into SoundProfileIndex Background Contrast prototypes to reject false triggers.",
			InputSchema: objSchema(map[string]any{
				"duration_ms": map[string]any{"type": "integer", "minimum": 1000, "maximum": 8000, "description": "Calibration duration in ms (default 3000)"},
			}, nil),
		},
		{
			Name:        "audio_profile_enroll_sequence",
			Description: "Record a multi-frame 32D temporal sound pattern (1500..3500 ms) for Subsequence DTW matching (double-claps, melodies, multi-beeps).",
			InputSchema: objSchema(map[string]any{
				"name":        map[string]any{"type": "string", "description": "Sequence profile name"},
				"duration_ms": map[string]any{"type": "integer", "minimum": 1500, "maximum": 3500, "description": "Recording duration in ms (default 2500)"},
			}, []string{"name"}),
		},
		{
			Name:        "audio_profile_enroll_keyword",
			Description: "Enroll an offline KWSNet-2D voice keyword profile: either a built-in Speech Commands word (yes/no/up/down/left/right/on/off/stop/go/forward/backward/follow/marvin) or a custom spoken 32D wake-word.",
			InputSchema: objSchema(map[string]any{
				"name":         map[string]any{"type": "string", "description": "Voice keyword profile name"},
				"builtin_word": map[string]any{"type": "string", "description": "Optional built-in command word; omit to enroll live custom spoken 32D wake-word"},
				"duration_ms":  map[string]any{"type": "integer", "minimum": 400, "maximum": 3000, "description": "Capture window when enrolling a custom spoken word (default 900)"},
			}, []string{"name"}),
		},
		{
			Name:        "audio_profile_auto_threshold",
			Description: "Automatically compute and persist the optimal cosine similarity threshold for a profile using its positive exemplars and calibrated room background.",
			InputSchema: objSchema(map[string]any{
				"name": map[string]any{"type": "string", "description": "Enrolled profile name"},
			}, []string{"name"}),
		},
		{
			Name:        "audio_kws_listen",
			Description: "Run offline KWSNet-2D keyword spotting on live audio, returning top-3 Speech Commands words, 32D voice embedding, and matching custom keyword profiles.",
			InputSchema: objSchema(map[string]any{
				"duration_ms": map[string]any{"type": "integer", "minimum": 400, "maximum": 4000, "description": "Listen window in ms (default 900)"},
			}, nil),
		},
		{
			Name:        "audio_doppler_probe",
			Description: "Run a bounded active ultrasonic Doppler radar burst (18.5..21.5 kHz, <= 5000 ms) returning carrier lock dB, peak shift Hz, velocity m/s, and motion state (APPROACH/RECEDE/WAVE/STILL). Requires confirm_audio=true.",
			InputSchema: objSchema(map[string]any{
				"carrier_hz":    map[string]any{"type": "number", "minimum": 18500, "maximum": 21500, "description": "Ultrasonic carrier frequency in Hz (default 19500)"},
				"duration_ms":   map[string]any{"type": "integer", "minimum": 400, "maximum": 5000, "description": "Active probe duration in ms (default 1200)"},
				"confirm_audio": map[string]any{"type": "boolean", "description": "Must be true to permit active ultrasonic speaker emission"},
			}, []string{"confirm_audio"}),
		},
		{
			Name:        "audio_generate_tone",
			Description: "Synthesize and play a test tone (sine/square/white/pink/chirp) on the CardputerZero speaker (Half-Duplex safe). Requires confirm_audio=true; capped at <=10s and <=70% volume.",
			InputSchema: objSchema(map[string]any{
				"wave":          map[string]any{"type": "string", "enum": []string{"sine", "square", "white", "pink", "chirp"}},
				"freq_hz":       map[string]any{"type": "number", "minimum": 40, "maximum": 20000},
				"duration_sec":  map[string]any{"type": "number", "minimum": 0.1, "maximum": 10.0},
				"level_pct":     map[string]any{"type": "integer", "minimum": 5, "maximum": 70},
				"confirm_audio": map[string]any{"type": "boolean", "description": "Must be true to permit speaker playback"},
			}, []string{"confirm_audio"}),
		},
	}
}

func objSchema(props map[string]any, req []string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(req) > 0 {
		s["required"] = req
	}
	return s
}
