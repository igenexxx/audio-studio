package ui

func helpForHome(expert bool) ScreenHelp {
	summary := [2]string{
		"Main launcher for Audio Studio (Simple Mode).",
		"Press 5 EXP+ to unlock +5 engineering labs.",
	}
	if expert {
		summary = [2]string{
			"Main launcher in Expert Mode (all 10 tools).",
			"Adds Belt, Match, Scope, Ultrasonic & Tone.",
		}
	}
	return ScreenHelp{
		ScreenTitle: "HOME MENU",
		Summary:     summary,
		Keys: []HelpKeyHint{
			{"F/X", "Move selection up / down", false},
			{"4/Ent", "Open highlighted audio tool", true},
			{"5 EXP", "Toggle Simple / Expert Mode (saved)", true},
			{"6 LSTN", "Quick-open Listen & Classify", true},
			{"7 WTCH", "Quick-open Anomaly Watch", true},
			{"8 HELP", "Show this context Help window", true},
			{"Esc", "Exit prompt (Enter/Esc confirms)", false},
			{"Q", "Quit Audio Studio immediately", false},
		},
	}
}

func helpForListen() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "LISTEN & CLASSIFY",
		Summary: [2]string{
			"Live waveform, dBFS meter & SoundNet-2D ML.",
			"28 sound classes + 32D custom match & .wav.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Start / stop manual .wav recording", true},
			{"5 PLAY", "Replay last clip (or 2s ring snap)", true},
			{"6 LERN", "Enroll live sound as 32D profile", true},
			{"7 HOLD", "Freeze / resume live waveform view", true},
			{"8/Esc", "Return to Home Menu", true},
			{"H", "Show or hide this Help window", false},
		},
	}
}

func helpForSpectrum() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "SPECTRUM WATERFALL",
		Summary: [2]string{
			"64-bar RTA + 2D waterfall with bar cursor.",
			"Supports 48k, 96kUS & 30-500Hz belt zoom.",
		},
		Keys: []HelpKeyHint{
			{"Z/C", "Move bar cursor left / right (+-1)", false},
			{"F/X", "Jump bar cursor (+-4 columns)", false},
			{"4 SCAL", "Cycle scale (LOG / LIN / MEL)", true},
			{"5 PEAK", "Cycle peak caps (DECAY / HOLD / OFF)", true},
			{"6 BAND", "Cycle 48k -> 96kUS -> 30-500Hz zoom", true},
			{"7 FREZ", "Freeze & snap cursor to peak bar", true},
			{"8/Esc", "Return to Home Menu", true},
		},
	}
}

func helpForAnomaly(showLog bool) ScreenHelp {
	if showLog {
		return ScreenHelp{
			ScreenTitle: "ANOMALY WATCH (LOGS)",
			Summary: [2]string{
				"Timestamped confirmed anomaly event list.",
				"Auto-saved 5s clips are tagged WAV on right.",
			},
			Keys: []HelpKeyHint{
				{"7 HEAT", "Switch back to 32-band fault heatmap", true},
				{"Del", "Clear all confirmed anomaly logs", false},
				{"4/Ent", "Learn 5s normal room/machine baseline", true},
				{"5 ARMD", "Toggle 2s+3s anomaly auto-recording", true},
				{"6 SENS", "Cycle sensitivity (low / med / high)", true},
				{"8/Esc", "Return to Home Menu", true},
			},
		}
	}
	return ScreenHelp{
		ScreenTitle: "ANOMALY WATCH",
		Summary: [2]string{
			"Fuses EWMA BandBaseline & AnomalyAE-2D ML.",
			"32-band fault heatmap + 2s+3s auto-record.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Learn 5s normal room/machine baseline", true},
			{"5 ARMD", "Toggle 2s+3s anomaly auto-recording", true},
			{"6 SENS", "Cycle sensitivity (low / med / high)", true},
			{"7 LOG", "View confirmed anomaly event log", true},
			{"Del", "Clear confirmed anomaly event log", false},
			{"8/Esc", "Return to Home Menu", true},
		},
	}
}

func helpForSavedList(showAnomalies bool) ScreenHelp {
	title := "MY RECORDINGS (MANUAL)"
	summary := [2]string{
		"Manual .wav clips in recordings/manual/.",
		"Press Z/C to switch to ANOMALIES folder.",
	}
	if showAnomalies {
		title = "MY RECORDINGS (ANOMALIES)"
		summary = [2]string{
			"Auto-recorded anomaly clips (2s pre + 3s).",
			"Press Z/C to switch back to MANUAL folder.",
		}
	}
	return ScreenHelp{
		ScreenTitle: title,
		Summary:     summary,
		Keys: []HelpKeyHint{
			{"F/X", "Select recording in active folder", false},
			{"Z/C", "Switch MANUAL / ANOMALIES folder tab", false},
			{"Enter", "Open Waveform & Audio Player", false},
			{"4/Spc", "Mark/unmark [x] for batch delete", true},
			{"5 ALL", "Select all / clear all visible files", true},
			{"6 SORT", "Cycle sort (NEWEST / OLDEST / A-Z)", true},
			{"7/Del", "Delete marked or selected .wav(s)", true},
			{"8/Esc", "Clear marks or return to Home Menu", true},
		},
	}
}

func helpForSavedPlayer() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "RECORDING PLAYER",
		Summary: [2]string{
			"Full-width .wav amplitude envelope player.",
			"Play on speaker or run offline DSP+ML info.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Play / stop .wav clip on speaker", true},
			{"5 INFO", "Run offline DSP + ML clip analysis", true},
			{"7/Del", "Delete this .wav (Enter/7 confirms)", true},
			{"8/Esc", "Stop & return to My Recordings list", true},
		},
	}
}

func helpForSavedAnalysis() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "RECORDING ANALYSIS",
		Summary: [2]string{
			"Offline SoundNet-2D, AnomalyAE & YIN pitch.",
			"Shows RMS, peak, THD %, ultrasonic & DTMF.",
		},
		Keys: []HelpKeyHint{
			{"5/Ent", "Close analysis & return to Player", true},
			{"8/Esc", "Close analysis & return to Player", true},
		},
	}
}

func helpForSettings(expert bool) ScreenHelp {
	title := "SETTINGS (SIMPLE)"
	summary := [2]string{
		"Mic Gain & Speaker sliders, Sample Rate,",
		"Expert Mode, Auto-Rec, Triggers & MCP opt-in.",
	}
	if expert {
		title = "SETTINGS (EXPERT)"
		summary = [2]string{
			"Full codec, PGA/ALC, 96k rate, Anomaly CD,",
			"Script Triggers & opt-in MCP Server (--mcp).",
		}
	}
	return ScreenHelp{
		ScreenTitle: title,
		Summary:     summary,
		Keys: []HelpKeyHint{
			{"F/X", "Select setting row (10 options)", false},
			{"Z/C", "Adjust slider or cycle option value", false},
			{"Enter", "Toggle / advance highlighted setting", false},
			{"4 -/CH", "Slider down or toggle/cycle option", true},
			{"5 +/RS", "Slider up or reset defaults (toggle)", true},
			{"6 RST", "Reset all defaults (on slider rows)", true},
			{"8/Esc", "Return to Home Menu", true},
		},
	}
}
