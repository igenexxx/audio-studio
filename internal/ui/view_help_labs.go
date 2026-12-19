package ui

func helpForBelt() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "BELT TUNER (3D)",
		Summary: [2]string{
			"GT2 belt pluck Hz (2kHz FFT, +-0.2Hz lock).",
			"Tracks 5-pluck median & CoreXY Belt A vs B.",
		},
		Keys: []HelpKeyHint{
			{"Z/C", "Fine-tune target frequency (+-1 Hz)", false},
			{"F/X", "Coarse-tune target (+-5 Hz, 50-300)", false},
			{"4 PRST", "Cycle GT2 printer preset (K1C/Voron)", true},
			{"5/Ent", "Save locked Hz to Belt A / Belt B", true},
			{"6 MODE", "Toggle PLUCK peak-hold or LIVE Hz", true},
			{"7/Del", "Clear plucks & Belt A/B comparison", true},
			{"8/Esc", "Return to Home Menu", true},
		},
	}
}

func helpForScope() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "OSCILLOSCOPE & TUNER",
		Summary: [2]string{
			"Rising zero-crossing scope + YIN pitch tuner.",
			"Shows note, +-50c needle, clarity & THD %.",
		},
		Keys: []HelpKeyHint{
			{"4/F", "Cycle vertical scope gain (1x/2x/4x)", true},
			{"X", "Decrease scope gain down to 1x", false},
			{"5 FREZ", "Freeze / resume oscilloscope trace", true},
			{"6 GEN", "Jump to Tone & Sweep Generator", true},
			{"7 SPEC", "Jump to Spectrum Waterfall", true},
			{"8/Esc", "Return to Home Menu", true},
		},
	}
}

func helpForUltraScan() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "ULTRASONIC SCAN",
		Summary: [2]string{
			"18-48 kHz ultrasonic band zoom (96 kHz ALSA).",
			"Decodes beacons, 50/60Hz hum, T3 & DTMF.",
		},
		Keys: []HelpKeyHint{
			{"4 RATE", "Toggle 96 kHz (18-48k) / 48 kHz", true},
			{"5 CLR", "Clear DTMF history & peak markers", true},
			{"6/Tab", "Switch lab: SCAN -> DOPPLER -> HEAR", true},
			{"7 SPEC", "Jump to Spectrum Waterfall", true},
			{"8/Esc", "Return to Home Menu", true},
		},
	}
}

func helpForUltraDoppler() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "ULTRASONIC DOPPLER",
		Summary: [2]string{
			"Active 18.5-21.5 kHz ultrasonic motion radar.",
			"Shows +-250 Hz shift, m/s & APPROACH/RECEDE.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Start / stop active ultrasonic TX", true},
			{"Z/C", "Step Doppler carrier (18.5-21.5 kHz)", false},
			{"5 FREQ", "Next Doppler carrier frequency", true},
			{"6/Tab", "Stop TX & switch lab (HEAR / SCAN)", true},
			{"8/Esc", "Stop TX & return to Home Menu", true},
		},
	}
}

func helpForUltraHear() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "ULTRASONIC HEAR (HET)",
		Summary: [2]string{
			"Heterodyne mixer shifts 18-48kHz to 0-4.5kHz.",
			"Use headphones to avoid acoustic feedback.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Start / mute heterodyne audio out", true},
			{"Z/C", "Tune LO frequency (+-1 kHz, 18-44k)", false},
			{"F/X", "Adjust heterodyne gain (1x to 16x)", false},
			{"5 GAIN", "Step heterodyne output gain up", true},
			{"6/Tab", "Mute & switch lab (SCAN / DOPPLER)", true},
			{"8/Esc", "Mute & return to Home Menu", true},
		},
	}
}

func helpForMatchList() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "SOUND MATCH (32D/SEQ/KWS)",
		Summary: [2]string{
			"Custom 32D sounds, 2.5s DTW & KWS voice cmds.",
			"Triggers arm ONLY while on this screen.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select custom sound / trigger profile", false},
			{"4 +NEW", "Open Add Sound/Pattern/Voice/BG menu", true},
			{"5/Ent", "Edit script binding & threshold", true},
			{"6 LOGS", "Open trigger script launch logs", true},
			{"7/Del", "Delete profile (Enter/7 confirms)", true},
			{"8/Esc", "Disarm triggers & return to Home", true},
		},
	}
}

func helpForMatchAddMenu() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "SOUND MATCH (+NEW MENU)",
		Summary: [2]string{
			"Enroll live 32D, 2.5s SEQ, KWS voice word,",
			"import .wav, or calibrate 3s room BG noise.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select 32D / SEQ / KWS / WAV / BG", false},
			{"4/Ent", "Start selected learn or import flow", true},
			{"8/Esc", "Return to Sound Match list", true},
		},
	}
}

func helpForMatchPickWav() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "IMPORT SOUND (.WAV)",
		Summary: [2]string{
			"Pick a saved .wav recording to extract its",
			"32D SoundNet embedding as a Match profile.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select saved .wav recording", false},
			{"4/Ent", "Import 32D profile & bind script", true},
			{"8/Esc", "Return to +NEW menu", true},
		},
	}
}

func helpForMatchAddKWS() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "ADD VOICE WORD (KWS)",
		Summary: [2]string{
			"Enroll a custom spoken 32D wake-word or pick",
			"one of 14 built-in offline Speech Commands.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select custom word or built-in cmd", false},
			{"4/Ent", "Enroll voice word & open trigger cfg", true},
			{"8/Esc", "Return to +NEW menu", true},
		},
	}
}

func helpForMatchConfig() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "TRIGGER CONFIG",
		Summary: [2]string{
			"Bind executable script, tune Min Match % &",
			"cooldown, or refine profile from live audio.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select row (Trig/Script/Min/CD/Ref)", false},
			{"Z/C", "Adjust Min Match % or Cooldown sec", false},
			{"Enter", "Toggle / Auto-Thresh / Refine 32D", false},
			{"4 FILE", "Browse filesystem for .sh script", true},
			{"5 TYPE", "Edit script path with QWERTY keys", true},
			{"6 TEST", "Run test launch & log output", true},
			{"7/Del", "Clear script path & disable trigger", true},
			{"8/Esc", "Return to Sound Match list", true},
		},
	}
}

func helpForMatchBrowse() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "BROWSE SCRIPTS",
		Summary: [2]string{
			"Browse ~/audio-studio/scripts/ or filesystem",
			"to pick an executable (+x) trigger script.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select directory or executable file", false},
			{"4/Ent", "Open folder or bind selected script", true},
			{"5 TYPE", "Open QWERTY path editor in folder", true},
			{"6 UP", "Go up to parent directory", true},
			{"8/Esc", "Return to Trigger Config", true},
		},
	}
}

func helpForMatchEditPath() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "EDIT SCRIPT PATH",
		Summary: [2]string{
			"Direct QWERTY path input (live +x check).",
			"Type a-z 0-9 / . - _ ~ without hotkeys.",
		},
		Keys: []HelpKeyHint{
			{"a-z0-9", "Type script path characters directly", false},
			{"Z/C", "Move text cursor left / right", false},
			{"Bksp", "Delete character before cursor", false},
			{"Enter", "Save path & return to Trigger Config", true},
			{"Tab", "Switch to directory file browser", true},
			{"Esc", "Cancel edit & return to Trigger Cfg", true},
		},
	}
}

func helpForMatchLogs(detail bool) ScreenHelp {
	if detail {
		return ScreenHelp{
			ScreenTitle: "TRIGGER LOG DETAIL",
			Summary: [2]string{
				"Full launch event: timestamp, similarity %,",
				"exit code, duration ms & stdout/stderr.",
			},
			Keys: []HelpKeyHint{
				{"4/Ent", "Return to Trigger Launch Logs list", true},
				{"8/Esc", "Return to Trigger Launch Logs list", true},
			},
		}
	}
	return ScreenHelp{
		ScreenTitle: "TRIGGER LAUNCH LOGS",
		Summary: [2]string{
			"Persisted script launch history stored in",
			"~/audio-studio/trigger_log.jsonl.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select script launch log entry", false},
			{"4/Ent", "Open exit code & stdout/stderr view", true},
			{"7/Del", "Clear all logs (Enter/7 confirms)", true},
			{"8/Esc", "Return to Sound Match list", true},
		},
	}
}

func helpForGen() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "TONE & SWEEP GEN",
		Summary: [2]string{
			"Half-duplex safe speaker test generator.",
			"Ear-safe <=70% level; mutes Anomaly Watch.",
		},
		Keys: []HelpKeyHint{
			{"Z/C", "Adjust frequency (+-2 semitones)", false},
			{"F/X", "Adjust output level (10% to 70%)", false},
			{"4 WAVE", "Cycle Sine/Square/White/Pink/Chirp", true},
			{"5/Ent", "Start / stop 3s speaker tone output", true},
			{"6 PRST", "Jump to next standard test frequency", true},
			{"7 SCOP", "Jump to Oscilloscope & Tuner", true},
			{"8/Esc", "Stop output & return to Home Menu", true},
		},
	}
}
