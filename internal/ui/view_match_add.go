package ui

import (
	"fmt"
	"time"

	"audio-studio/internal/audioml"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/wavfile"
)

const matchAddOptionCount = 5

func (a *App) handleMatchAddMenuKey(k input.KeyAction) {
	switch k {
	case input.KeyUp:
		a.Match.AddCursor = (a.Match.AddCursor + matchAddOptionCount - 1) % matchAddOptionCount
	case input.KeyDown:
		a.Match.AddCursor = (a.Match.AddCursor + 1) % matchAddOptionCount
	case input.KeyEnter, input.KeySoft4:
		switch a.Match.AddCursor {
		case 0: // Single live 32D sound
			if name := a.enrollCurrentSound(); name != "" {
				a.Match.CfgCursor = 1
				a.Match.SubView = MatchConfig
				a.showToast("Learned! Press 4 FILES to bind script", fb.ColEmerald)
			}
		case 1: // Record 2.5s Sequence DTW pattern
			if a.engine != nil {
				a.Match.NextSeq++
				name := fmt.Sprintf("Seq_%02d", a.Match.NextSeq)
				a.engine.StartSequenceRecord(name, 2500*time.Millisecond)
				a.Match.SubView = MatchList
				a.showToast("Recording 2.5s sound pattern...", fb.ColRed)
			}
		case 2: // Voice Word (Offline KWS)
			if a.engine != nil {
				a.engine.RequestKWSActive(10 * time.Second)
			}
			a.Match.KWSCursor = 0
			a.Match.SubView = MatchAddKWS
		case 3: // Import from saved .wav
			a.reloadSaved()
			a.Match.WavCursor = 0
			a.Match.SubView = MatchPickWav
		case 4: // Calibrate 3s room background contrast
			if a.engine != nil {
				a.engine.StartBackgroundCalib(3 * time.Second)
				a.Match.SubView = MatchList
				a.showToast("Stay quiet: learning 3s room noise...", fb.ColCyan)
			}
		}
	case input.KeySoft8:
		a.Match.SubView = MatchList
	}
}

func (a *App) drawMatchAddMenu(c *fb.Canvas) {
	c.FillRect(6, 21, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 21, 308, 15, fb.ColCyan)
	c.DrawText(10, 25, "ADD SOUND / PATTERN / VOICE / BG NOISE", fb.ColCyan, 1)

	opts := [matchAddOptionCount]struct {
		Tag   string
		Title string
		Col   uint16
	}{
		{"32D", "Learn Live Sound (Single 0.8s)", fb.ColCyan},
		{"SEQ", "Record Sound Pattern (2.5s DTW)", fb.ColMagenta},
		{"KWS", "Add Voice Word (Offline KWS)", fb.ColEmerald},
		{"WAV", "Import from Saved Recording (.wav)", fb.ColFg},
		{"BG ", "Calibrate Room Noise (3s Contrast)", fb.ColAmber},
	}
	for i, o := range opts {
		y := 39 + i*20
		sel := i == a.Match.AddCursor
		bg, border := fb.ColSurface, fb.ColBorder
		if sel {
			bg, border = fb.ColNavActive, o.Col
		}
		c.FillRect(6, y, 308, 18, bg)
		c.DrawRect(6, y, 308, 18, border)
		pref := "  "
		if sel {
			pref = "> "
		}
		c.DrawText(10, y+5, pref+"["+o.Tag+"] "+o.Title, o.Col, 1)
	}
	a.drawNavBar(c, [5]string{"SELECT", "", "", "", "BACK"})
}

func (a *App) handleMatchAddKWSKey(k input.KeyAction) {
	// Item 0 = Speak custom word (32D KWS embedding); Items 1..14 = Built-in Speech Commands words.
	total := 1 + len(audioml.KWSBuiltinWords)
	switch k {
	case input.KeyUp:
		a.Match.KWSCursor = (a.Match.KWSCursor + total - 1) % total
	case input.KeyDown:
		a.Match.KWSCursor = (a.Match.KWSCursor + 1) % total
	case input.KeyEnter, input.KeySoft4:
		if a.engine == nil || a.engine.Profiles() == nil {
			return
		}
		if a.Match.KWSCursor == 0 {
			a.engine.RequestKWSActive(3 * time.Second)
			a.Match.NextSeq++
			name := fmt.Sprintf("Voice_%02d", a.Match.NextSeq)
			if err := a.engine.Profiles().EnrollKeyword(name, "", a.frame.KWS.Embedding); err != nil {
				a.showToast("Voice learn failed", fb.ColRed)
				return
			}
			a.reloadProfiles()
			a.selectProfileByName(name)
			a.Match.CfgCursor = 1
			a.Match.SubView = MatchConfig
			a.showToast("Voice word learned! Bind script", fb.ColEmerald)
			return
		}
		word := audioml.KWSBuiltinWords[a.Match.KWSCursor-1]
		name := "Word_" + word
		if err := a.engine.Profiles().EnrollKeyword(name, word, [audioml.KWSEmbedDim]float32{}); err != nil {
			a.showToast("KWS enroll failed", fb.ColRed)
			return
		}
		a.reloadProfiles()
		a.selectProfileByName(name)
		a.Match.CfgCursor = 1
		a.Match.SubView = MatchConfig
		a.showToast("Added word '"+word+"' -> bind script", fb.ColEmerald)
	case input.KeySoft8:
		a.Match.SubView = MatchAddMenu
	}
}

func (a *App) drawMatchAddKWS(c *fb.Canvas) {
	c.FillRect(6, 21, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 21, 308, 15, fb.ColEmerald)
	liveW := a.frame.KWS.Word
	if liveW == "" {
		liveW = "listening..."
	}
	c.DrawText(10, 25, fmt.Sprintf("OFFLINE VOICE KWS  (live: %s)", truncate(liveW, 14)), fb.ColEmerald, 1)

	total := 1 + len(audioml.KWSBuiltinWords)
	c.FillRect(6, 39, 308, 99, fb.ColSurface)
	c.DrawRect(6, 39, 308, 99, fb.ColBorder)

	const vis = 5
	start := 0
	if a.Match.KWSCursor >= vis {
		start = a.Match.KWSCursor - vis + 1
	}
	for i := range min(vis, total-start) {
		idx := start + i
		y := 43 + i*18
		sel := idx == a.Match.KWSCursor
		if sel {
			c.FillRect(8, y, 304, 16, fb.ColNavActive)
		}
		if idx == 0 {
			c.DrawText(12, y+4, "> [32D] Speak Custom Word (any language)", fb.ColMagenta, 1)
		} else {
			word := audioml.KWSBuiltinWords[idx-1]
			col := fb.ColFg
			if sel {
				col = fb.ColEmerald
			}
			c.DrawText(12, y+4, fmt.Sprintf("  [CMD] Built-in command: %q", word), col, 1)
		}
	}
	a.drawNavBar(c, [5]string{"SELECT", "", "", "", "BACK"})
}

func (a *App) handleMatchPickWavKey(k input.KeyAction) {
	n := len(a.Saved.Items)
	switch k {
	case input.KeyUp:
		if n > 0 {
			a.Match.WavCursor = (a.Match.WavCursor + n - 1) % n
		}
	case input.KeyDown:
		if n > 0 {
			a.Match.WavCursor = (a.Match.WavCursor + 1) % n
		}
	case input.KeyEnter, input.KeySoft4:
		if n == 0 {
			return
		}
		a.importSavedClipToMatch(a.Saved.Items[a.Match.WavCursor])
	case input.KeySoft8:
		a.Match.SubView = MatchAddMenu
	}
}

func (a *App) importSavedClipToMatch(item wavfile.ClipMeta) {
	if a.engine == nil || a.engine.Profiles() == nil {
		return
	}
	clip, err := wavfile.ReadFile(item.Path)
	if err != nil {
		a.showToast("WAV read failed", fb.ColRed)
		return
	}
	res := a.engine.AnalyzeClip(clip)
	profName := truncate(item.Name, 22)
	if err := a.engine.Profiles().Enroll(profName, res.Sound.Label, res.Sound.Embedding); err != nil {
		a.showToast("Import failed", fb.ColRed)
		return
	}
	a.reloadProfiles()
	a.selectProfileByName(profName)
	a.Match.CfgCursor = 1
	a.Match.SubView = MatchConfig
	a.showToast("Imported! Press 4 FILES to bind script", fb.ColEmerald)
}

func (a *App) drawMatchPickWav(c *fb.Canvas) {
	c.FillRect(6, 21, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 21, 308, 15, fb.ColCyan)
	c.DrawText(10, 25, "IMPORT SOUND FROM RECORDINGS (.WAV)", fb.ColCyan, 1)

	c.FillRect(6, 39, 308, 99, fb.ColSurface)
	c.DrawRect(6, 39, 308, 99, fb.ColBorder)
	if len(a.Saved.Items) == 0 {
		c.DrawTextCentered(160, 76, "No saved .wav recordings yet", fb.ColFg, 1)
		c.DrawTextCentered(160, 92, "Record a sound in Listen (4 REC) first", fb.ColMuted, 1)
	} else {
		const vis = 4
		start := 0
		if a.Match.WavCursor >= vis {
			start = a.Match.WavCursor - vis + 1
		}
		for i := range min(vis, len(a.Saved.Items)-start) {
			idx := start + i
			it := a.Saved.Items[idx]
			y := 43 + i*23
			sel := idx == a.Match.WavCursor
			if sel {
				c.FillRect(8, y, 304, 21, fb.ColNavActive)
			}
			col := fb.ColFg
			if sel {
				col = fb.ColCyan
			}
			c.DrawText(12, y+2, truncate(it.Name, 26), col, 1)
			c.DrawText(246, y+2, fmt.Sprintf("%.1fs %dk", it.DurationSec, it.SampleRate/1000), fb.ColMuted, 1)
			c.DrawText(12, y+11, fmt.Sprintf("%-18s %s", truncate(it.TopClass, 18), fmtClipTime(it.CreatedAt)), fb.ColMuted, 1)
		}
	}
	a.drawNavBar(c, [5]string{"IMPORT", "", "", "", "BACK"})
}
