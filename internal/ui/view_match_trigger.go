package ui

import (
	"context"
	"fmt"
	"strings"

	"audio-studio/internal/audioml"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/trigger"
)

const matchConfigRowCount = 5

var triggerCooldownSteps = []int{2, 5, 10, 15, 30, 60, 120, 300}

func (a *App) selectedProfile() (audioml.SoundProfile, bool) {
	if len(a.Match.Profiles) == 0 || a.Match.Cursor < 0 || a.Match.Cursor >= len(a.Match.Profiles) {
		return audioml.SoundProfile{}, false
	}
	return a.Match.Profiles[a.Match.Cursor], true
}

func (a *App) saveProfileTrigger(name string, rule audioml.TriggerRule) {
	if a.engine == nil || a.engine.Profiles() == nil {
		return
	}
	if err := a.engine.Profiles().SetTrigger(name, rule); err != nil {
		a.showToast("Save trigger failed", fb.ColRed)
		return
	}
	a.reloadProfiles()
}

func (a *App) handleMatchConfigKey(ctx context.Context, k input.KeyAction) {
	p, ok := a.selectedProfile()
	if !ok {
		a.Match.SubView = MatchList
		return
	}
	switch k {
	case input.KeyUp:
		a.Match.CfgCursor = (a.Match.CfgCursor + matchConfigRowCount - 1) % matchConfigRowCount
	case input.KeyDown:
		a.Match.CfgCursor = (a.Match.CfgCursor + 1) % matchConfigRowCount
	case input.KeyLeft:
		a.adjustTriggerConfig(p, -1)
	case input.KeyRight:
		a.adjustTriggerConfig(p, 1)
	case input.KeyEnter:
		a.activateTriggerConfigRow(p)
	case input.KeySoft4:
		a.openScriptBrowser(p.Trigger.ScriptPath)
	case input.KeySoft5:
		a.openScriptPathEditor(p.Trigger.ScriptPath)
	case input.KeySoft6:
		a.runProfileTriggerTest(ctx, p)
	case input.KeySoft7, input.KeyDel:
		r := p.Trigger
		r.ScriptPath = ""
		r.Enabled = false
		a.saveProfileTrigger(p.Name, r)
		a.showToast("Trigger script cleared", fb.ColAmber)
	case input.KeySoft8:
		a.Match.SubView = MatchList
	}
}

func (a *App) activateTriggerConfigRow(p audioml.SoundProfile) {
	switch a.Match.CfgCursor {
	case 0:
		a.adjustTriggerConfig(p, 1)
	case 1:
		a.openScriptBrowser(p.Trigger.ScriptPath)
	case 2:
		if a.engine != nil && a.engine.Profiles() != nil {
			th, _, _, err := a.engine.Profiles().AutoCalibrateThreshold(p.Name)
			if err == nil {
				a.reloadProfiles()
				a.showToast(fmt.Sprintf("Auto Min Match: %2.0f%%", th*100), fb.ColEmerald)
				return
			}
		}
		a.adjustTriggerConfig(p, 1)
	case 3:
		a.adjustTriggerConfig(p, 1)
	case 4:
		if a.engine != nil && a.engine.Profiles() != nil {
			if p.EffectiveKind() == audioml.KindKeyword && p.BuiltinWord == "" {
				if err := a.engine.Profiles().EnrollKeyword(p.Name, "", a.frame.KWS.Embedding); err == nil {
					a.reloadProfiles()
					a.showToast("Refined voice "+truncate(p.Name, 16), fb.ColEmerald)
				}
			} else if a.frame.Sound.Label != "" {
				if err := a.engine.Profiles().Enroll(p.Name, a.frame.Sound.Label, a.frame.Sound.Embedding); err == nil {
					a.reloadProfiles()
					a.showToast("Refined "+truncate(p.Name, 18), fb.ColEmerald)
				}
			}
		}
	}
}

func (a *App) adjustTriggerConfig(p audioml.SoundProfile, dir int) {
	r := p.Trigger
	switch a.Match.CfgCursor {
	case 0:
		if r.ScriptPath == "" {
			a.showToast("Pick a script first (4 FILES)", fb.ColAmber)
			return
		}
		r.Enabled = !r.Enabled
	case 2:
		cur := int(r.EffectiveMinSimilarity()*100 + 0.5)
		next := max(50, min(98, cur+dir*2))
		r.MinSimilarity = float32(next) / 100.0
	case 3:
		cur := int(r.EffectiveCooldown().Seconds())
		idx := 0
		for i, v := range triggerCooldownSteps {
			if v >= cur {
				idx = i
				break
			}
		}
		nextIdx := (idx + len(triggerCooldownSteps) + dir) % len(triggerCooldownSteps)
		r.CooldownSec = triggerCooldownSteps[nextIdx]
	default:
		return
	}
	a.saveProfileTrigger(p.Name, r)
}

func (a *App) runProfileTriggerTest(ctx context.Context, p audioml.SoundProfile) {
	if a.engine == nil || a.engine.Triggers() == nil {
		a.showToast("Trigger engine unavailable", fb.ColRed)
		return
	}
	if strings.TrimSpace(p.Trigger.ScriptPath) == "" {
		a.showToast("Set script path first", fb.ColAmber)
		return
	}
	a.showToast("Running test script...", fb.ColCyan)
	go func() {
		ev := a.engine.Triggers().FireTest(ctx, p)
		a.reloadTriggerLogs()
		if ev.Status == trigger.StatusOK {
			a.showToast(fmt.Sprintf("TEST OK (%dms)", ev.DurationMs), fb.ColEmerald)
		} else {
			a.showToast("TEST "+ev.Status+": "+truncate(ev.Error, 18), fb.ColRed)
		}
	}()
}

func (a *App) drawMatchConfig(c *fb.Canvas) {
	p, ok := a.selectedProfile()
	if !ok {
		return
	}
	c.FillRect(6, 21, 308, 16, fb.ColSurfaceAlt)
	c.DrawRect(6, 21, 308, 16, fb.ColMagenta)
	c.DrawText(10, 25, fmt.Sprintf("TRIG: %-18s [%dx %s]", truncate(p.Name, 18), p.Samples, truncate(p.BaseClass, 10)), fb.ColMagenta, 1)

	scriptDisp := "(none)"
	scriptCol := fb.ColMuted
	if p.Trigger.ScriptPath != "" {
		scriptDisp = truncateLeft(p.Trigger.ScriptPath, 30)
		scriptCol = fb.ColCyan
		if _, err := trigger.ResolveScriptPath(p.Trigger.ScriptPath); err != nil {
			scriptCol = fb.ColAmber
		}
	}
	rows := [matchConfigRowCount]struct {
		Label string
		Val   string
		Col   uint16
	}{
		{"Trigger", onOff(p.Trigger.Enabled), boolCol(p.Trigger.Enabled, fb.ColEmerald, fb.ColAmber)},
		{"Script", scriptDisp, scriptCol},
		{"Min Match", fmt.Sprintf("%2.0f%% (Z/C|Ent=AUTO)", p.Trigger.EffectiveMinSimilarity()*100), fb.ColCyan},
		{"Cooldown", fmt.Sprintf("%ds  (Z/C)", int(p.Trigger.EffectiveCooldown().Seconds())), fb.ColCyan},
		{"Refine 32D", "Enter to average live sound", fb.ColFg},
	}

	for i, r := range rows {
		y := 40 + i*19
		sel := i == a.Match.CfgCursor
		bg, border := fb.ColSurface, fb.ColBorder
		if sel {
			bg, border = fb.ColNavActive, fb.ColCyan
		}
		c.FillRect(6, y, 308, 17, bg)
		c.DrawRect(6, y, 308, 17, border)
		pref := "  "
		if sel {
			pref = "> "
		}
		c.DrawText(10, y+4, pref+r.Label, fb.ColFg, 1)
		c.DrawText(108, y+4, truncate(r.Val, 33), r.Col, 1)
	}
	a.drawNavBar(c, [5]string{"FILES", "TYPE", "TEST", "CLEAR", "BACK"})
}
