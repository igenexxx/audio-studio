package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/wavfile"
)

func (a *App) filteredSavedItems() []wavfile.ClipMeta {
	out := make([]wavfile.ClipMeta, 0, len(a.Saved.Items))
	for _, it := range a.Saved.Items {
		isAnom := it.Source == wavfile.SourceAnomaly
		if isAnom == a.Saved.ShowAnomalies {
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(x, y wavfile.ClipMeta) int {
		switch a.Saved.SortMode {
		case SortOldest:
			if c := cmp.Compare(x.CreatedAt, y.CreatedAt); c != 0 {
				return c
			}
			return cmp.Compare(x.Name, y.Name)
		case SortName:
			return cmp.Compare(x.Name, y.Name)
		default:
			if c := cmp.Compare(y.CreatedAt, x.CreatedAt); c != 0 {
				return c
			}
			return cmp.Compare(y.Name, x.Name)
		}
	})
	return out
}

func (a *App) savedFolderCounts() (manual, anomalies int) {
	for _, it := range a.Saved.Items {
		if it.Source == wavfile.SourceAnomaly {
			anomalies++
		} else {
			manual++
		}
	}
	return manual, anomalies
}

func (a *App) selectedSavedItem() (wavfile.ClipMeta, bool) {
	items := a.filteredSavedItems()
	if len(items) == 0 {
		return wavfile.ClipMeta{}, false
	}
	if a.Saved.Cursor >= len(items) {
		a.Saved.Cursor = len(items) - 1
	}
	return items[a.Saved.Cursor], true
}

func (a *App) handleSavedBack() bool {
	if a.Saved.Analyzed != nil {
		a.Saved.Analyzed = nil
		return true
	}
	if a.Saved.ConfirmDelete {
		a.Saved.ConfirmDelete = false
		return true
	}
	if a.Saved.PlayerOpen {
		a.stopPlayback()
		a.Saved.PlayerOpen = false
		return true
	}
	if len(a.Saved.Selected) > 0 {
		clear(a.Saved.Selected)
		a.showToast("Selection cleared", fb.ColMuted)
		return true
	}
	return false
}

func (a *App) selectedVisibleCount(items []wavfile.ClipMeta) int {
	cnt := 0
	for _, it := range items {
		if a.Saved.Selected[it.Name] {
			cnt++
		}
	}
	return cnt
}

func (a *App) toggleMarkCurrentClip(items []wavfile.ClipMeta) {
	if len(items) == 0 || a.Saved.Cursor >= len(items) {
		return
	}
	if a.Saved.Selected == nil {
		a.Saved.Selected = make(map[string]bool)
	}
	name := items[a.Saved.Cursor].Name
	if a.Saved.Selected[name] {
		delete(a.Saved.Selected, name)
	} else {
		a.Saved.Selected[name] = true
		if a.Saved.Cursor+1 < len(items) {
			a.Saved.Cursor++
		}
	}
}

func (a *App) toggleSelectAllVisible(items []wavfile.ClipMeta) {
	if len(items) == 0 {
		return
	}
	if a.Saved.Selected == nil {
		a.Saved.Selected = make(map[string]bool)
	}
	if a.selectedVisibleCount(items) == len(items) {
		clear(a.Saved.Selected)
		a.showToast("Cleared selection", fb.ColMuted)
		return
	}
	clear(a.Saved.Selected)
	for _, it := range items {
		a.Saved.Selected[it.Name] = true
	}
	a.showToast(fmt.Sprintf("Selected all %d files", len(items)), fb.ColAmber)
}

func (a *App) handleSavedKey(ctx context.Context, k input.KeyAction) {
	if a.Saved.Analyzed != nil {
		if k == input.KeySoft5 || k == input.KeyEnter || k == input.KeySoft8 {
			a.Saved.Analyzed = nil
		}
		return
	}
	if a.Saved.PlayerOpen {
		a.handleSavedPlayerKey(ctx, k)
		return
	}
	items := a.filteredSavedItems()
	n := len(items)
	if a.Saved.Cursor >= n && n > 0 {
		a.Saved.Cursor = n - 1
	}
	if a.Saved.ConfirmDelete {
		if k == input.KeyEnter || k == input.KeySoft7 {
			a.deleteMarkedOrCurrentClips(items)
		}
		a.Saved.ConfirmDelete = false
		return
	}
	switch k {
	case input.KeyUp:
		if n > 0 {
			a.Saved.Cursor = (a.Saved.Cursor + n - 1) % n
		}
	case input.KeyDown:
		if n > 0 {
			a.Saved.Cursor = (a.Saved.Cursor + 1) % n
		}
	case input.KeyLeft, input.KeyRight:
		a.Saved.ShowAnomalies = !a.Saved.ShowAnomalies
		a.Saved.Cursor = 0
		clear(a.Saved.Selected)
	case input.KeyEnter:
		a.openSelectedClipPlayer()
	case input.KeySpace, input.KeySoft4:
		a.toggleMarkCurrentClip(items)
	case input.KeySoft5:
		a.toggleSelectAllVisible(items)
	case input.KeySoft6:
		a.Saved.SortMode = (a.Saved.SortMode + 1) % 3
		a.Saved.Cursor = 0
		a.showToast("Sort: "+savedSortLabel(a.Saved.SortMode), fb.ColCyan)
	case input.KeySoft7, input.KeyDel:
		if n > 0 {
			a.Saved.ConfirmDelete = true
		}
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) deleteMarkedOrCurrentClips(items []wavfile.ClipMeta) {
	if a.engine == nil || a.engine.Library() == nil {
		return
	}
	var targets []string
	for _, it := range items {
		if a.Saved.Selected[it.Name] {
			targets = append(targets, it.Name)
		}
	}
	if len(targets) == 0 {
		a.deleteSelectedClip()
		return
	}
	deleted := 0
	for _, name := range targets {
		if err := a.engine.Library().Delete(name); err == nil {
			deleted++
		}
	}
	clear(a.Saved.Selected)
	a.reloadSaved()
	if deleted == 0 {
		a.showToast("Batch delete failed", fb.ColRed)
		return
	}
	a.showToast(fmt.Sprintf("Deleted %d files", deleted), fb.ColAmber)
}

func (a *App) deleteSelectedClip() {
	if a.engine == nil || a.engine.Library() == nil {
		return
	}
	item, ok := a.selectedSavedItem()
	if !ok {
		return
	}
	if err := a.engine.Library().Delete(item.Name); err != nil {
		a.showToast("Delete failed", fb.ColRed)
		return
	}
	delete(a.Saved.Selected, item.Name)
	a.reloadSaved()
	a.showToast("Deleted "+truncate(item.Name, 20), fb.ColAmber)
}

func (a *App) drawSaved(c *fb.Canvas) {
	if a.Saved.Analyzed != nil {
		a.drawSavedAnalysis(c)
		return
	}
	if a.Saved.PlayerOpen {
		a.drawSavedPlayer(c)
		return
	}

	// Folder selector bar (y = 20..36): MANUAL (manual/) | ANOMALIES (anomalies/) + sort badge.
	manCnt, anmCnt := a.savedFolderCounts()
	manBg, manBdr, manCol := fb.ColSurface, fb.ColBorder, fb.ColMuted
	anmBg, anmBdr, anmCol := fb.ColSurface, fb.ColBorder, fb.ColMuted
	if !a.Saved.ShowAnomalies {
		manBg, manBdr, manCol = fb.ColNavActive, fb.ColCyan, fb.ColCyan
	} else {
		anmBg, anmBdr, anmCol = fb.ColNavActive, fb.ColRed, fb.ColRed
	}
	c.FillRect(6, 20, 118, 15, manBg)
	c.DrawRect(6, 20, 118, 15, manBdr)
	c.DrawTextCentered(65, 24, fmt.Sprintf("MANUAL (%d)", manCnt), manCol, 1)

	c.FillRect(128, 20, 126, 15, anmBg)
	c.DrawRect(128, 20, 126, 15, anmBdr)
	c.DrawTextCentered(191, 24, fmt.Sprintf("ANOMALIES (%d)", anmCnt), anmCol, 1)

	c.FillRect(258, 20, 56, 15, fb.ColSurfaceAlt)
	c.DrawRect(258, 20, 56, 15, fb.ColBorder)
	c.DrawTextCentered(286, 24, savedSortLabel(a.Saved.SortMode), fb.ColAmber, 1)

	items := a.filteredSavedItems()
	if len(items) == 0 {
		c.FillRect(14, 52, 292, 62, fb.ColSurface)
		c.DrawRect(14, 52, 292, 62, fb.ColBorder)
		if a.Saved.ShowAnomalies {
			c.DrawTextCentered(160, 68, "No anomaly recordings yet", fb.ColFg, 1)
			c.DrawTextCentered(160, 84, "Saved under recordings/anomalies/ (Z/C tab)", fb.ColMuted, 1)
		} else {
			c.DrawTextCentered(160, 68, "No manual recordings yet", fb.ColFg, 1)
			c.DrawTextCentered(160, 84, "Use Listen (4 REC) | Z/C: Anomalies", fb.ColMuted, 1)
		}
		a.drawNavBar(c, [5]string{"MARK", "ALL", "SORT", "DEL", "HOME"})
		return
	}

	const (
		vis   = 4
		rowH  = 25
		rowY0 = 39
	)
	if a.Saved.Cursor >= len(items) {
		a.Saved.Cursor = len(items) - 1
	}
	selCnt := a.selectedVisibleCount(items)
	start := 0
	if a.Saved.Cursor >= vis {
		start = a.Saved.Cursor - vis + 1
	}
	for i := range min(vis, len(items)-start) {
		idx := start + i
		it := items[idx]
		y := rowY0 + i*rowH
		cur := idx == a.Saved.Cursor
		marked := a.Saved.Selected[it.Name]
		bg, border, titleCol := fb.ColSurface, fb.ColBorder, fb.ColFg
		if marked {
			border = fb.ColAmber
			titleCol = fb.ColAmber
		}
		if cur {
			bg, border, titleCol = fb.ColNavActive, fb.ColCyan, fb.ColCyan
			if a.Saved.ShowAnomalies {
				border, titleCol = fb.ColRed, fb.ColRed
			}
		}
		c.FillRect(6, y, 308, rowH-2, bg)
		c.DrawRect(6, y, 308, rowH-2, border)
		boxTxt, boxCol := "[ ]", fb.ColMuted
		if marked {
			boxTxt, boxCol = "[x]", fb.ColAmber
		}
		c.DrawText(9, y+3, boxTxt, boxCol, 1)
		c.DrawText(30, y+3, truncate(it.Name, 22), titleCol, 1)
		c.DrawText(224, y+3, fmt.Sprintf("%.1fs %dk", it.DurationSec, it.SampleRate/1000), fb.ColMuted, 1)
		c.DrawText(30, y+13, fmt.Sprintf("%-14s %4.0fdB %s",
			truncate(it.TopClass, 14), it.RMSDBFS, fmtClipShortTime(it.CreatedAt)), fb.ColMuted, 1)
	}
	if a.Saved.ConfirmDelete {
		if selCnt > 0 {
			drawConfirmBanner(c, fmt.Sprintf("Delete %d marked files? [Enter/7=YES]", selCnt))
		} else {
			drawConfirmBanner(c, "Delete selected .wav? [Enter/7=YES]")
		}
	}
	markLbl := "MARK"
	if a.Saved.Selected[items[a.Saved.Cursor].Name] {
		markLbl = "UNMK"
	}
	allLbl := "ALL"
	if selCnt == len(items) && len(items) > 0 {
		allLbl = "NONE"
	}
	delLbl, delCol := "DEL", uint16(0)
	if selCnt > 0 {
		delLbl = fmt.Sprintf("DEL%d", selCnt)
		delCol = fb.ColRed
	}
	a.drawNavBarStyled(c, [5]string{markLbl, allLbl, "SORT", delLbl, "HOME"}, [5]uint16{0, 0, 0, delCol, 0})
}

func savedSortLabel(m SavedSortMode) string {
	switch m {
	case SortOldest:
		return "OLDEST"
	case SortName:
		return "A-Z"
	default:
		return "NEWEST"
	}
}

func fmtClipShortTime(rfc3339 string) string {
	full := fmtClipTime(rfc3339)
	if len(full) >= 16 {
		return full[5:16] // MM-DD HH:MM
	}
	return full
}
