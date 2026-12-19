package ui

import (
	"fmt"

	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

type homeItem struct {
	Tab      Tab
	Title    string
	Subtitle string
	Expert   bool
}

var allHomeItems = []homeItem{
	{TabListen, "Listen & Classify", "Live wave + SoundNet-2D ML", false},
	{TabSpectrum, "Spectrum Waterfall", "Bar Hz/dB cursor + 500Hz/96k", false},
	{TabAnomaly, "Anomaly Watch", "EWMA + AnomalyAE auto-rec", false},
	{TabSaved, "My Recordings", "Saved .wav clips & replay", false},
	{TabSettings, "Settings", "Rate, PGA gain, Expert, MCP", false},
	{TabBelt, "Belt Tuner (3D)", "GT2 pluck Hz, A/B match", true},
	{TabMatch, "Sound Match & Scripts", "32D/Seq/KWS voice -> scripts", true},
	{TabScope, "Oscilloscope & Tuner", "Triggered scope + YIN pitch", true},
	{TabUltra, "Ultrasonic & Signals", "18-48k, Doppler, US Hear", true},
	{TabGen, "Tone & Sweep Gen", "Sine, Pink, Log-Chirp out", true},
}

func (a *App) visibleHomeItems() []homeItem {
	if a.Set.Settings.ExpertMode {
		return allHomeItems
	}
	return allHomeItems[:5]
}

func (a *App) handleHomeKey(k input.KeyAction) {
	items := a.visibleHomeItems()
	if a.Home.Cursor >= len(items) {
		a.Home.Cursor = len(items) - 1
	}
	switch k {
	case input.KeyUp:
		a.Home.Cursor = (a.Home.Cursor + len(items) - 1) % len(items)
	case input.KeyDown:
		a.Home.Cursor = (a.Home.Cursor + 1) % len(items)
	case input.KeyEnter, input.KeySoft4:
		a.SetTab(items[a.Home.Cursor].Tab)
	case input.KeySoft5:
		a.Set.Settings.ExpertMode = !a.Set.Settings.ExpertMode
		a.persistSettings()
		if !a.Set.Settings.ExpertMode && a.Home.Cursor >= 5 {
			a.Home.Cursor = 0
			a.Home.Scroll = 0
		}
		if a.Set.Settings.ExpertMode {
			a.showToast("Expert Mode ON (10 tools)", fb.ColMagenta)
		} else {
			a.showToast("Simple Mode ON (5 tools)", fb.ColCyan)
		}
	case input.KeySoft6:
		a.SetTab(TabListen)
	case input.KeySoft7:
		a.SetTab(TabAnomaly)
	case input.KeySoft8:
		a.Chrome.HelpPage = 0
		a.Chrome.HelpOpen = true
	}
	a.syncHomeScroll(len(items))
}

func (a *App) syncHomeScroll(n int) {
	const vis = 5
	if a.Home.Cursor < a.Home.Scroll {
		a.Home.Scroll = a.Home.Cursor
	} else if a.Home.Cursor >= a.Home.Scroll+vis {
		a.Home.Scroll = a.Home.Cursor - vis + 1
	}
	if a.Home.Scroll > max(0, n-vis) {
		a.Home.Scroll = max(0, n-vis)
	}
}

func (a *App) drawHome(c *fb.Canvas) {
	items := a.visibleHomeItems()
	if a.Home.Cursor >= len(items) {
		a.Home.Cursor = max(0, len(items)-1)
	}
	a.syncHomeScroll(len(items))

	const (
		rowY0 = 22
		rowH  = 23
		vis   = 5
	)
	for i := range min(vis, len(items)-a.Home.Scroll) {
		idx := a.Home.Scroll + i
		it := items[idx]
		y := rowY0 + i*rowH
		selected := idx == a.Home.Cursor

		bg := fb.ColSurface
		border := fb.ColBorder
		titleCol := fb.ColFg
		if selected {
			bg = fb.ColNavActive
			border = fb.ColCyan
			titleCol = fb.ColCyan
			if it.Expert {
				border = fb.ColMagenta
				titleCol = fb.ColMagenta
			}
		}
		c.FillRect(6, y, 308, rowH-2, bg)
		c.DrawRect(6, y, 308, rowH-2, border)

		prefix := "  "
		if selected {
			prefix = "> "
		}
		c.DrawText(10, y+3, prefix+it.Title, titleCol, 1)
		c.DrawText(22, y+12, truncate(it.Subtitle, 38), fb.ColMuted, 1)

		if it.Expert {
			c.DrawText(286, y+3, "EXP", fb.ColMagenta, 1)
		} else if it.Tab == TabSaved {
			c.DrawText(278, y+3, fmt.Sprintf("%2d WAV", len(a.Saved.Items)), fb.ColEmerald, 1)
		} else if it.Tab == TabListen && a.frame.Sound.Label != "" {
			c.DrawText(254, y+3, fmt.Sprintf("%4.0fdB", a.frame.Features.RMSDBFS), fb.ColCyan, 1)
		}
	}

	expBtn := "EXP+"
	if a.Set.Settings.ExpertMode {
		expBtn = "EXP-"
	}
	a.drawNavBar(c, [5]string{"OPEN", expBtn, "LISTEN", "WATCH", "HELP"})
}
