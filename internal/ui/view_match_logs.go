package ui

import (
	"fmt"
	"strings"

	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/trigger"
)

func (a *App) handleMatchLogsKey(k input.KeyAction) {
	if a.Match.ConfirmClearLogs {
		if k == input.KeyEnter || k == input.KeySoft7 {
			a.clearTriggerLogs()
		}
		a.Match.ConfirmClearLogs = false
		return
	}
	if a.Match.LogDetail {
		if k == input.KeyEnter || k == input.KeySoft4 || k == input.KeySoft8 {
			a.Match.LogDetail = false
		}
		return
	}
	n := len(a.Match.Logs)
	switch k {
	case input.KeyUp:
		if n > 0 {
			a.Match.LogCursor = (a.Match.LogCursor + n - 1) % n
		}
	case input.KeyDown:
		if n > 0 {
			a.Match.LogCursor = (a.Match.LogCursor + 1) % n
		}
	case input.KeyEnter, input.KeySoft4:
		if n > 0 {
			a.Match.LogDetail = true
		}
	case input.KeySoft7, input.KeyDel:
		if n > 0 {
			a.Match.ConfirmClearLogs = true
		}
	case input.KeySoft8:
		a.Match.SubView = MatchList
	}
}

func (a *App) clearTriggerLogs() {
	if a.engine == nil || a.engine.Triggers() == nil {
		return
	}
	if err := a.engine.Triggers().Logs().Clear(); err != nil {
		a.showToast("Clear logs failed", fb.ColRed)
		return
	}
	a.Match.Logs = nil
	a.Match.LogCursor = 0
	a.Match.LogDetail = false
	a.showToast("Trigger logs cleared", fb.ColAmber)
}

func (a *App) drawMatchLogs(c *fb.Canvas) {
	if a.Match.LogDetail && a.Match.LogCursor >= 0 && a.Match.LogCursor < len(a.Match.Logs) {
		a.drawMatchLogDetail(c, a.Match.Logs[a.Match.LogCursor])
		return
	}

	c.FillRect(6, 21, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 21, 308, 15, fb.ColCyan)
	c.DrawText(10, 25, fmt.Sprintf("TRIGGER LAUNCH LOGS (%d)", len(a.Match.Logs)), fb.ColCyan, 1)
	c.DrawText(208, 25, "trigger_log.jsonl", fb.ColMuted, 1)

	c.FillRect(6, 39, 308, 99, fb.ColSurface)
	c.DrawRect(6, 39, 308, 99, fb.ColBorder)
	if len(a.Match.Logs) == 0 {
		c.DrawTextCentered(160, 76, "No script launches logged yet", fb.ColFg, 1)
		c.DrawTextCentered(160, 92, "Logs are written when a match fires a script", fb.ColMuted, 1)
	} else {
		const vis = 5
		start := 0
		if a.Match.LogCursor >= vis {
			start = a.Match.LogCursor - vis + 1
		}
		for i := range min(vis, len(a.Match.Logs)-start) {
			idx := start + i
			ev := a.Match.Logs[idx]
			y := 43 + i*18
			sel := idx == a.Match.LogCursor
			if sel {
				c.FillRect(8, y, 304, 16, fb.ColNavActive)
			}
			stLbl, stCol := triggerStatusBadge(ev.Status)
			line := fmt.Sprintf("%s %-14s %3.0f%%",
				ev.Timestamp.Local().Format("15:04:05"), truncate(ev.ProfileName, 14), ev.Similarity*100)
			if ev.Source == trigger.SourceTest {
				line = fmt.Sprintf("%s %-14s TEST", ev.Timestamp.Local().Format("15:04:05"), truncate(ev.ProfileName, 14))
			}
			c.DrawText(12, y+4, line, fb.ColFg, 1)
			c.DrawText(278, y+4, stLbl, stCol, 1)
		}
	}

	if a.Match.ConfirmClearLogs {
		drawConfirmBanner(c, "Clear ALL trigger logs? [Enter/7=YES]")
	}
	a.drawNavBar(c, [5]string{"OPEN", "", "", "CLEAR", "BACK"})
}

func (a *App) drawMatchLogDetail(c *fb.Canvas, ev trigger.Event) {
	stLbl, stCol := triggerStatusBadge(ev.Status)
	c.FillRect(6, 21, 308, 117, fb.ColSurface)
	c.DrawRect(6, 21, 308, 117, stCol)

	c.DrawText(12, 26, fmt.Sprintf("%s  %s", ev.Timestamp.Local().Format("2006-01-02 15:04:05"), stLbl), stCol, 1)
	c.DrawText(264, 26, strings.ToUpper(ev.Source), fb.ColMuted, 1)
	c.DrawText(12, 41, "PROF: "+truncate(ev.ProfileName, 22), fb.ColMagenta, 1)
	c.DrawText(12, 55, fmt.Sprintf("SIM:%3.0f%%  RMS:%4.0fdB  EXIT:%d  %dms",
		ev.Similarity*100, ev.RMSDBFS, ev.ExitCode, ev.DurationMs), fb.ColFg, 1)
	c.DrawText(12, 70, "SH: "+truncateLeft(ev.ScriptPath, 42), fb.ColCyan, 1)

	msgLabel, msgText, msgCol := "OUT: ", ev.Output, fb.ColEmerald
	if ev.Error != "" {
		msgLabel, msgText, msgCol = "ERR: ", ev.Error, fb.ColRed
	} else if msgText == "" {
		msgText, msgCol = "(no stdout/stderr)", fb.ColMuted
	}
	c.DrawText(12, 86, msgLabel+truncate(msgText, 41), msgCol, 1)
	c.DrawText(12, 120, "Press Enter or Esc to return to log list", fb.ColMuted, 1)
	a.drawNavBar(c, [5]string{"BACK", "", "", "", "BACK"})
}

func triggerStatusBadge(status string) (string, uint16) {
	switch status {
	case trigger.StatusOK:
		return "OK", fb.ColEmerald
	case trigger.StatusTimeout:
		return "TMO", fb.ColAmber
	case trigger.StatusInvalid:
		return "INV", fb.ColRed
	default:
		return "ERR", fb.ColRed
	}
}
