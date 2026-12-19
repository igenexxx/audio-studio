package ui

import (
	"fmt"

	"audio-studio/internal/fb"
)

// Canonical CardputerZero bottom softkey geometry (SSOT from DESIGN.md).
const (
	HeaderH   = 18
	SubPillY  = 20
	NavBarY   = 143
	NavKeyY   = 153
	NavTileW  = 54
	NavTileH  = 21
	ToastY    = 22
	ToastH    = 15
	ToastSecs = 36 // ~2.0s at 55ms tick
)

// NavKeyCentersX are the exact X centers of the 5 bottom softkeys aligned with keys 4..8.
var NavKeyCentersX = [5]int{49, 105, 161, 217, 273}

func (a *App) drawHeader(c *fb.Canvas) {
	c.FillRect(0, 0, fb.ScreenW, HeaderH-1, fb.ColSurface)
	c.HLine(0, HeaderH-1, fb.ScreenW, fb.ColBorder)
	a.drawHeaderBreadcrumb(c)
	a.drawHeaderBadges(c)
}

func (a *App) drawHeaderBreadcrumb(c *fb.Canvas) {
	if a.Chrome.Tab == TabHome {
		c.FillRect(4, 3, 76, 11, fb.ColCyan)
		c.DrawText(7, 5, "AUDIO STUDIO", fb.ColBg, 1)
		modeLbl, modeCol := "SIMPLE", fb.ColMuted
		if a.Set.Settings.ExpertMode {
			modeLbl, modeCol = "EXPERT", fb.ColMagenta
		}
		c.DrawText(85, 5, modeLbl, modeCol, 1)
		return
	}
	c.DrawText(6, 5, truncate(a.Chrome.Tab.Title(), 25), fb.ColCyan, 1)
}

func (a *App) drawHeaderBadges(c *fb.Canvas) {
	if a.Set.Settings.ExpertMode && a.Chrome.Tab != TabHome {
		c.FillRect(184, 3, 24, 11, fb.ColSurfaceAlt)
		c.DrawRect(184, 3, 24, 11, fb.ColMagenta)
		c.DrawTextCentered(196, 5, "EXP", fb.ColMagenta, 1)
	}
	a.drawHeaderRateBadge(c)
	a.drawHeaderDeviceBadge(c)
}

func (a *App) drawHeaderRateBadge(c *fb.Canvas) {
	sr := a.frame.SampleRate
	if sr <= 0 {
		sr = a.Set.Settings.SampleRate
	}
	txt := fmt.Sprintf("%dk", sr/1000)
	col := fb.ColCyan
	if a.Set.Settings.SampleRate >= 96000 {
		if a.frame.UltrasonicOK {
			txt = "96kUS"
			col = fb.ColMagenta
		} else if a.frame.SampleRate > 0 {
			txt = "48LIM"
			col = fb.ColAmber
		}
	}
	c.FillRect(212, 3, 38, 11, fb.ColSurfaceAlt)
	c.DrawRect(212, 3, 38, 11, col)
	c.DrawTextCentered(231, 5, txt, col, 1)
}

func (a *App) drawHeaderDeviceBadge(c *fb.Canvas) {
	col := fb.ColEmerald
	label := a.frame.BackendLabel
	if label == "" {
		label = a.Chrome.DeviceLabel
	}
	if a.Chrome.SimMode || label == "" || label == "SIM" {
		col = fb.ColAmber
		label = "SIM"
	}
	if a.frame.Recording {
		col = fb.ColRed
		label = "REC"
	}
	c.FillRect(254, 3, 62, 11, fb.ColSurfaceAlt)
	c.DrawRect(254, 3, 62, 11, col)
	c.DrawTextCentered(285, 5, truncate(label, 9), col, 1)
}

func (a *App) drawNavBar(c *fb.Canvas, labels [5]string) {
	a.drawNavBarStyled(c, labels, [5]uint16{})
}

func (a *App) drawNavBarStyled(c *fb.Canvas, labels [5]string, accents [5]uint16) {
	c.FillRect(0, NavBarY, fb.ScreenW, fb.ScreenH-NavBarY, fb.ColNavBg)
	c.HLine(0, NavBarY, fb.ScreenW, fb.ColBorder)
	keys := [5]string{"4", "5", "6", "7", "8"}
	topY := NavKeyY - NavTileH/2 + 2
	for i, cx := range NavKeyCentersX {
		bx := cx - NavTileW/2
		borderCol := fb.ColBorder
		badgeCol := fb.ColCyan
		txtCol := fb.ColFg
		if accents[i] != 0 {
			borderCol = accents[i]
			badgeCol = accents[i]
			txtCol = accents[i]
		}
		c.FillRect(bx, topY, NavTileW, NavTileH, fb.ColSurfaceAlt)
		c.DrawRect(bx, topY, NavTileW, NavTileH, borderCol)
		c.FillRect(bx+2, topY+2, 8, 9, badgeCol)
		c.DrawText(bx+3, topY+3, keys[i], fb.ColBg, 1)
		c.DrawTextCentered(bx+32, topY+7, truncate(labels[i], 6), txtCol, 1)
	}
}

func (a *App) drawToast(c *fb.Canvas) {
	if a.Chrome.ToastText == "" || a.Chrome.ToastTicks <= 0 {
		return
	}
	msg := truncate(a.Chrome.ToastText, 48)
	w := min(len(msg)*6+14, fb.ScreenW-16)
	x := (fb.ScreenW - w) / 2
	col := a.Chrome.ToastCol
	if col == 0 {
		col = fb.ColCyan
	}
	c.FillRect(x, ToastY, w, ToastH, fb.ColSurface)
	c.DrawRect(x, ToastY, w, ToastH, col)
	c.DrawTextCentered(fb.ScreenW/2, ToastY+4, msg, col, 1)
}

func drawConfirmBanner(c *fb.Canvas, msg string) {
	c.FillRect(8, 124, fb.ScreenW-16, 16, fb.ColSurface)
	c.DrawRect(8, 124, fb.ScreenW-16, 16, fb.ColRed)
	c.DrawTextCentered(fb.ScreenW/2, 129, truncate(msg, 48), fb.ColRed, 1)
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 1 {
		return s[:maxLen]
	}
	return s[:maxLen-1] + "."
}

func fmtFreq(hz float32) string {
	if hz <= 0 {
		return "-- Hz"
	}
	if hz >= 1000 {
		return fmt.Sprintf("%.2fkHz", hz/1000.0)
	}
	return fmt.Sprintf("%.0fHz", hz)
}
