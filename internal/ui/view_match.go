package ui

import (
	"context"
	"fmt"

	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/trigger"
)

func (a *App) handleMatchBack() bool {
	switch a.Match.SubView {
	case MatchEditPath, MatchBrowse:
		a.Match.SubView = MatchConfig
		return true
	case MatchPickWav, MatchAddKWS:
		a.Match.SubView = MatchAddMenu
		return true
	case MatchAddMenu, MatchConfig:
		a.Match.SubView = MatchList
		return true
	case MatchLogs:
		if a.Match.ConfirmClearLogs {
			a.Match.ConfirmClearLogs = false
			return true
		}
		if a.Match.LogDetail {
			a.Match.LogDetail = false
			return true
		}
		a.Match.SubView = MatchList
		return true
	default:
		if a.Match.ConfirmDelete {
			a.Match.ConfirmDelete = false
			return true
		}
		return false
	}
}

func (a *App) handleMatchKey(ctx context.Context, k input.KeyAction) {
	switch a.Match.SubView {
	case MatchAddMenu:
		a.handleMatchAddMenuKey(k)
		return
	case MatchPickWav:
		a.handleMatchPickWavKey(k)
		return
	case MatchAddKWS:
		a.handleMatchAddKWSKey(k)
		return
	case MatchConfig:
		a.handleMatchConfigKey(ctx, k)
		return
	case MatchBrowse:
		a.handleMatchBrowseKey(k)
		return
	case MatchEditPath:
		a.handleMatchPathEditEvent(input.KeyEvent{Action: k, TextNav: k})
		return
	case MatchLogs:
		a.handleMatchLogsKey(k)
		return
	}

	n := len(a.Match.Profiles)
	if a.Match.ConfirmDelete {
		if k == input.KeyEnter || k == input.KeySoft7 {
			a.deleteSelectedProfile()
		}
		a.Match.ConfirmDelete = false
		return
	}
	switch k {
	case input.KeyUp:
		if n > 0 {
			a.Match.Cursor = (a.Match.Cursor + n - 1) % n
		}
	case input.KeyDown:
		if n > 0 {
			a.Match.Cursor = (a.Match.Cursor + 1) % n
		}
	case input.KeySoft4:
		a.Match.AddCursor = 0
		a.Match.SubView = MatchAddMenu
	case input.KeyEnter, input.KeySoft5:
		if n > 0 {
			a.Match.CfgCursor = 1
			a.Match.SubView = MatchConfig
		} else {
			a.Match.AddCursor = 0
			a.Match.SubView = MatchAddMenu
		}
	case input.KeySoft6:
		a.reloadTriggerLogs()
		a.Match.LogDetail = false
		a.Match.ConfirmClearLogs = false
		a.Match.SubView = MatchLogs
	case input.KeySoft7, input.KeyDel:
		if n > 0 {
			a.Match.ConfirmDelete = true
		}
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) deleteSelectedProfile() {
	if a.engine == nil || a.engine.Profiles() == nil || len(a.Match.Profiles) == 0 {
		return
	}
	p := a.Match.Profiles[a.Match.Cursor]
	if err := a.engine.Profiles().Delete(p.Name); err == nil {
		a.reloadProfiles()
		a.showToast("Removed "+truncate(p.Name, 18), fb.ColAmber)
	}
}

func (a *App) countActiveTriggers() int {
	n := 0
	for _, p := range a.Match.Profiles {
		if p.Trigger.Active() {
			n++
		}
	}
	return n
}

func (a *App) drawMatch(c *fb.Canvas) {
	switch a.Match.SubView {
	case MatchAddMenu:
		a.drawMatchAddMenu(c)
		return
	case MatchPickWav:
		a.drawMatchPickWav(c)
		return
	case MatchAddKWS:
		a.drawMatchAddKWS(c)
		return
	case MatchConfig:
		a.drawMatchConfig(c)
		return
	case MatchBrowse:
		a.drawMatchBrowse(c)
		return
	case MatchEditPath:
		a.drawMatchPathEdit(c)
		return
	case MatchLogs:
		a.drawMatchLogs(c)
		return
	}

	// Live Top Match Header Card (y = 21..53).
	c.FillRect(6, 21, 308, 32, fb.ColSurface)
	matchCol := fb.ColBorder
	topLine := "SOUND MATCH: Waiting for learned sound..."
	subLine := fmt.Sprintf("Bindings: %d active / %d sounds", a.countActiveTriggers(), len(a.Match.Profiles))
	if a.frame.BgCalibRemainMs > 0 {
		matchCol = fb.ColCyan
		topLine = fmt.Sprintf("CALIBRATING ROOM NOISE... %.1fs", float64(a.frame.BgCalibRemainMs)/1000.0)
	} else if a.frame.SeqRecRemainMs > 0 {
		matchCol = fb.ColRed
		topLine = fmt.Sprintf("RECORDING PATTERN... %.1fs", float64(a.frame.SeqRecRemainMs)/1000.0)
	} else if len(a.frame.ProfileMatch) > 0 {
		m := a.frame.ProfileMatch[0]
		if m.Confident {
			matchCol = fb.ColEmerald
		} else {
			matchCol = fb.ColAmber
		}
		topLine = fmt.Sprintf("BEST: %-14s %3.0f%%", truncate(m.Name, 14), m.Similarity*100)
	}
	if a.frame.KWS.IsCommand {
		subLine = fmt.Sprintf("KWS WORD: %s (%.0f%%) | %d active", a.frame.KWS.Word, a.frame.KWS.Confidence*100, a.countActiveTriggers())
	} else if a.frame.LastTrigger != nil {
		ev := a.frame.LastTrigger
		st := "OK"
		if ev.Status != trigger.StatusOK {
			st = "ERR"
		}
		subLine = fmt.Sprintf("LAST RUN: %s %s (%s)", truncate(ev.ProfileName, 14), st, ev.Timestamp.Local().Format("15:04:05"))
	}
	c.DrawRect(6, 21, 308, 32, matchCol)
	c.DrawText(12, 26, truncate(topLine, 30), matchCol, 1)
	a.drawTriggerStatePill(c)
	c.DrawText(12, 39, truncate(subLine, 48), fb.ColMuted, 1)

	// Profiles & Bound Scripts List (y = 56..138, 3 rich 2-line cards).
	c.FillRect(6, 56, 308, 82, fb.ColSurface)
	c.DrawRect(6, 56, 308, 82, fb.ColBorder)
	if len(a.Match.Profiles) == 0 {
		c.DrawTextCentered(160, 80, "No sound triggers configured yet", fb.ColFg, 1)
		c.DrawTextCentered(160, 96, "Press 4 +NEW (Live Mic or Saved .wav)", fb.ColCyan, 1)
	} else {
		const (
			vis  = 3
			rowH = 26
		)
		start := 0
		if a.Match.Cursor >= vis {
			start = a.Match.Cursor - vis + 1
		}
		for i := range min(vis, len(a.Match.Profiles)-start) {
			idx := start + i
			p := a.Match.Profiles[idx]
			y := 59 + i*rowH
			sel := idx == a.Match.Cursor
			if sel {
				c.FillRect(8, y, 304, rowH-2, fb.ColNavActive)
			}
			col := fb.ColFg
			if sel {
				col = fb.ColMagenta
			}
			pref := "  "
			if sel {
				pref = "> "
			}
			kindTag := "32D"
			switch p.EffectiveKind() {
			case "sequence":
				kindTag = "SEQ"
			case "keyword":
				kindTag = "KWS"
			}
			c.DrawText(10, y+3, fmt.Sprintf("%s[%s] %-16s", pref, kindTag, truncate(p.Name, 16)), col, 1)
			badge, bcol := "NO SCRIPT", fb.ColMuted
			if p.Trigger.Active() {
				badge, bcol = "ON", fb.ColEmerald
			} else if p.Trigger.ScriptPath != "" {
				badge, bcol = "OFF", fb.ColAmber
			}
			c.DrawText(256, y+3, badge, bcol, 1)

			if p.Trigger.ScriptPath != "" {
				meta := fmt.Sprintf("-> %s (%2.0f%%/%ds)",
					truncateLeft(p.Trigger.ScriptPath, 26),
					p.Trigger.EffectiveMinSimilarity()*100,
					int(p.Trigger.EffectiveCooldown().Seconds()))
				c.DrawText(16, y+13, truncate(meta, 48), fb.ColCyan, 1)
			} else {
				c.DrawText(16, y+13, "-> (no script - press Enter/5 EDIT)", fb.ColMuted, 1)
			}
		}
	}

	if a.Match.ConfirmDelete {
		drawConfirmBanner(c, "Delete custom 32D profile? [Enter/7=YES]")
	}
	a.drawNavBar(c, [5]string{"+NEW", "EDIT", "LOGS", "DEL", "HOME"})
}

func (a *App) drawTriggerStatePill(c *fb.Canvas) {
	if a.engine != nil && a.engine.Profiles() != nil && a.engine.Profiles().HasBackground() {
		c.FillRect(222, 24, 38, 11, fb.ColSurfaceAlt)
		c.DrawRect(222, 24, 38, 11, fb.ColCyan)
		c.DrawTextCentered(241, 26, "BG:ON", fb.ColCyan, 1)
	}
	lbl, col := "IDLE", fb.ColMuted
	if !a.Set.Settings.TriggersEnabled {
		lbl, col = "PAUSED", fb.ColAmber
	} else if a.countActiveTriggers() > 0 {
		lbl, col = "ARMED", fb.ColEmerald
	}
	c.FillRect(264, 24, 46, 11, fb.ColSurfaceAlt)
	c.DrawRect(264, 24, 46, 11, col)
	c.DrawTextCentered(287, 26, lbl, col, 1)
}
