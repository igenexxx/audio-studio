package ui

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"audio-studio/internal/config"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/trigger"
)

func (a *App) openScriptBrowser(currentPath string) {
	startDir := ""
	if p := strings.TrimSpace(currentPath); p != "" {
		if expanded, err := expandHomePrefix(p); err == nil {
			dir := filepath.Dir(expanded)
			if st, err := os.Stat(dir); err == nil && st.IsDir() {
				startDir = dir
			}
		}
	}
	if startDir == "" {
		if sd, err := config.ScriptsDir(); err == nil {
			_ = os.MkdirAll(sd, 0o755)
			startDir = sd
		}
	}
	if startDir == "" {
		startDir, _ = os.UserHomeDir()
	}
	if startDir == "" {
		startDir = "/"
	}
	a.loadBrowseDir(startDir)
	a.Match.SubView = MatchBrowse
}

func (a *App) loadBrowseDir(dir string) {
	clean := filepath.Clean(dir)
	a.Match.BrowseDir = clean
	a.Match.BrowseCursor = 0
	var entries []DirEntry
	parent := filepath.Dir(clean)
	if parent != clean {
		entries = append(entries, DirEntry{Name: "..", Path: parent, IsDir: true})
	}
	raw, err := os.ReadDir(clean)
	if err == nil {
		var dirs, files []DirEntry
		for _, de := range raw {
			if strings.HasPrefix(de.Name(), ".") {
				continue
			}
			full := filepath.Join(clean, de.Name())
			info, err := de.Info()
			if err != nil {
				continue
			}
			if de.IsDir() {
				dirs = append(dirs, DirEntry{Name: de.Name() + "/", Path: full, IsDir: true})
			} else {
				files = append(files, DirEntry{Name: de.Name(), Path: full, Exec: info.Mode()&0o111 != 0})
			}
		}
		slices.SortFunc(dirs, func(x, y DirEntry) int { return cmp.Compare(x.Name, y.Name) })
		slices.SortFunc(files, func(x, y DirEntry) int { return cmp.Compare(x.Name, y.Name) })
		entries = append(entries, dirs...)
		entries = append(entries, files...)
	}
	a.Match.BrowseEntries = entries
}

func (a *App) handleMatchBrowseKey(k input.KeyAction) {
	n := len(a.Match.BrowseEntries)
	switch k {
	case input.KeyUp:
		if n > 0 {
			a.Match.BrowseCursor = (a.Match.BrowseCursor + n - 1) % n
		}
	case input.KeyDown:
		if n > 0 {
			a.Match.BrowseCursor = (a.Match.BrowseCursor + 1) % n
		}
	case input.KeyEnter, input.KeySoft4:
		if n == 0 {
			return
		}
		ent := a.Match.BrowseEntries[a.Match.BrowseCursor]
		if ent.IsDir {
			a.loadBrowseDir(ent.Path)
			return
		}
		a.bindScriptAndReturn(ent.Path)
	case input.KeySoft5:
		seed := a.Match.BrowseDir
		if !strings.HasSuffix(seed, "/") {
			seed += "/"
		}
		a.openScriptPathEditor(seed)
	case input.KeySoft6:
		parent := filepath.Dir(a.Match.BrowseDir)
		if parent != a.Match.BrowseDir {
			a.loadBrowseDir(parent)
		}
	case input.KeySoft8:
		a.Match.SubView = MatchConfig
	}
}

func (a *App) openScriptPathEditor(seed string) {
	s := strings.TrimSpace(seed)
	if s == "" {
		if sd, err := config.ScriptsDir(); err == nil {
			s = sd + "/"
		} else {
			s = "~/audio-studio/scripts/"
		}
	}
	a.Match.EditBuf = s
	a.Match.EditCursor = len(s)
	a.Match.SubView = MatchEditPath
}

func (a *App) handleMatchPathEditEvent(ev input.KeyEvent) {
	switch ev.TextNav {
	case input.KeyBack:
		a.Match.SubView = MatchConfig
		return
	case input.KeyEnter:
		a.bindScriptAndReturn(a.Match.EditBuf)
		return
	case input.KeyTab:
		a.openScriptBrowser(a.Match.EditBuf)
		return
	case input.KeyLeft:
		if a.Match.EditCursor > 0 {
			a.Match.EditCursor--
		}
		return
	case input.KeyRight:
		if a.Match.EditCursor < len(a.Match.EditBuf) {
			a.Match.EditCursor++
		}
		return
	case input.KeyDel:
		if a.Match.EditCursor > 0 && len(a.Match.EditBuf) > 0 {
			a.Match.EditBuf = a.Match.EditBuf[:a.Match.EditCursor-1] + a.Match.EditBuf[a.Match.EditCursor:]
			a.Match.EditCursor--
		}
		return
	}
	if ev.Rune >= 32 && ev.Rune <= 126 && len(a.Match.EditBuf) < 160 {
		r := string(ev.Rune)
		a.Match.EditBuf = a.Match.EditBuf[:a.Match.EditCursor] + r + a.Match.EditBuf[a.Match.EditCursor:]
		a.Match.EditCursor++
	}
}

func (a *App) bindScriptAndReturn(rawPath string) {
	p, ok := a.selectedProfile()
	if !ok {
		a.Match.SubView = MatchList
		return
	}
	clean := strings.TrimSpace(rawPath)
	r := p.Trigger
	r.ScriptPath = clean
	r.Enabled = clean != ""
	a.saveProfileTrigger(p.Name, r)
	a.Match.SubView = MatchConfig
	if clean == "" {
		a.showToast("Script unbound", fb.ColAmber)
	} else if _, err := trigger.ResolveScriptPath(clean); err != nil {
		a.showToast("Saved ("+truncate(err.Error(), 24)+")", fb.ColAmber)
	} else {
		a.showToast("Trigger bound & ARMED", fb.ColEmerald)
	}
}

func (a *App) drawMatchBrowse(c *fb.Canvas) {
	c.FillRect(6, 21, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 21, 308, 15, fb.ColCyan)
	c.DrawText(10, 25, "DIR: "+truncateLeft(a.Match.BrowseDir, 42), fb.ColCyan, 1)

	c.FillRect(6, 39, 308, 99, fb.ColSurface)
	c.DrawRect(6, 39, 308, 99, fb.ColBorder)
	if len(a.Match.BrowseEntries) == 0 {
		c.DrawTextCentered(160, 76, "Empty folder (no scripts yet)", fb.ColFg, 1)
		c.DrawTextCentered(160, 92, "Press 5 TYPE or copy .sh via SSH", fb.ColMuted, 1)
	} else {
		const vis = 5
		start := 0
		if a.Match.BrowseCursor >= vis {
			start = a.Match.BrowseCursor - vis + 1
		}
		for i := range min(vis, len(a.Match.BrowseEntries)-start) {
			idx := start + i
			ent := a.Match.BrowseEntries[idx]
			y := 43 + i*18
			sel := idx == a.Match.BrowseCursor
			if sel {
				c.FillRect(8, y, 304, 16, fb.ColNavActive)
			}
			col := fb.ColMuted
			tag := ""
			if ent.IsDir {
				col = fb.ColCyan
				tag = "DIR"
			} else if ent.Exec {
				col = fb.ColEmerald
				tag = "+x"
			}
			c.DrawText(12, y+4, truncate(ent.Name, 38), col, 1)
			if tag != "" {
				c.DrawText(286, y+4, tag, col, 1)
			}
		}
	}
	a.drawNavBar(c, [5]string{"PICK", "TYPE", "UP", "", "BACK"})
}

func (a *App) drawMatchPathEdit(c *fb.Canvas) {
	c.FillRect(6, 21, 308, 117, fb.ColSurface)
	c.DrawRect(6, 21, 308, 117, fb.ColCyan)
	c.DrawText(12, 27, "EDIT SCRIPT PATH (QWERTY DIRECT INPUT)", fb.ColCyan, 1)

	// Scrollable single-line input box (y = 44..66).
	c.FillRect(12, 44, 296, 22, fb.ColBg)
	c.DrawRect(12, 44, 296, 22, fb.ColEmerald)
	const maxChars = 46
	viewStart := 0
	if a.Match.EditCursor > maxChars-2 {
		viewStart = a.Match.EditCursor - (maxChars - 2)
	}
	viewEnd := min(len(a.Match.EditBuf), viewStart+maxChars)
	visible := a.Match.EditBuf[viewStart:viewEnd]
	c.DrawText(16, 51, visible, fb.ColFg, 1)
	cx := 16 + (a.Match.EditCursor-viewStart)*6
	if cx >= 16 && cx <= 300 {
		c.FillRect(cx, 50, 5, 9, fb.ColCyan)
	}

	// Real-time path validation status.
	statusTxt, statusCol := "FILE OK (+x executable)", fb.ColEmerald
	if _, err := trigger.ResolveScriptPath(a.Match.EditBuf); err != nil {
		statusTxt = "STATUS: " + truncate(err.Error(), 38)
		statusCol = fb.ColAmber
	}
	c.DrawText(12, 76, statusTxt, statusCol, 1)
	c.DrawText(12, 94, "Type: a-z 0-9 / . - _ ~   Bksp: Delete", fb.ColMuted, 1)
	c.DrawText(12, 108, "Enter: SAVE   Tab: BROWSE   Esc: CANCEL", fb.ColFg, 1)
	c.DrawText(12, 122, "Tip: chmod +x ~/audio-studio/scripts/my.sh", fb.ColMuted, 1)
	a.drawNavBar(c, [5]string{"SAVE", "FILES", "", "DEL", "CANCEL"})
}

func truncateLeft(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[len(s)-maxLen:]
	}
	return "..." + s[len(s)-(maxLen-3):]
}

func expandHomePrefix(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}
