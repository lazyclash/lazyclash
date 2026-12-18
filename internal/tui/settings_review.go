package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

// A prepared plan is valid for the draft that produced it. Returning to
// editing drops both the plan and any approval tied to its contents.
func (p *portsState) clearReview() {
	p.plan, p.saveWarnings = app.RuntimeSettingsPlan{}, nil
	if p.core != nil {
		p.core.edit, p.core.confirmation = app.CoreSettingsEdit{}, nil
	}
}

func (p *portsState) resumeEditing() {
	p.clearReview()
	p.step, p.focus, p.reveal = "edit", p.firstField(), true
	p.viewport.GotoTop()
}

func (p *portsState) beginCheck() {
	p.err, p.cancelling = "", false
	p.clearReview()
	p.step, p.focus = "preparing", "ports.cancel"
	p.viewport.GotoTop()
}

func (p *portsState) review(warnings []string) {
	p.saveWarnings = warnings
	p.step, p.focus, p.reveal = "review", "ports.back", true
	p.viewport.GotoTop()
}

// Only the root schedules work or closes a dialog. The draft decides
// whether the prepared change needs either action or another user choice.
type planAction uint8

const (
	waitForEditor planAction = iota
	closeEditor
	applyPlan
)

func (p *portsState) prepared(plan app.RuntimeSettingsPlan, locale i18n.Localizer) planAction {
	if p.kind == "terminal" && (plan.Current != p.current || plan.Proposed != p.terminalProposal()) {
		// A terminal preference must never apply a hidden listener change.
		p.resumeEditing()
		p.err = locale.T("diagnostic.settings.editChanged")
		return waitForEditor
	}
	if !plan.Changed && (p.kind != "terminal" || !p.terminal.changed(p.current.MixedPort)) {
		return closeEditor
	}
	p.plan = plan
	if warnings := settings.SaveWarnings(plan); len(warnings) > 0 {
		p.review(warnings)
		return waitForEditor
	}
	return applyPlan
}

func (p *portsState) beginApply() {
	p.step, p.focus, p.err = "applying", "ports.cancel", ""
	p.cancelling, p.refreshError, p.applied = false, "", false
	p.viewport.GotoTop()
}

type settingsApplier interface {
	snapshotReader
	ApplyTerminalSettings(context.Context, app.RuntimeSettingsPlan, app.TerminalPreferences, app.TerminalPreferences) (app.RuntimeSettingsResult, error)
	ApplyRuntimeSettings(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error)
}

// Capture the reviewed values on the UI thread. The command must not
// read the live draft after it has been scheduled.
func (p *portsState) applyCommand(ctx context.Context, id uint64, backend settingsApplier) tea.Cmd {
	plan := p.plan
	p.beginApply()
	var original, next app.TerminalPreferences
	if p.kind == "terminal" {
		original, next = p.terminal.preferences()
	}
	return func() tea.Msg {
		var result app.RuntimeSettingsResult
		var err error
		if original != next {
			result, err = backend.ApplyTerminalSettings(ctx, plan, original, next)
		} else {
			result, err = backend.ApplyRuntimeSettings(ctx, plan)
		}
		// Changed survives a failure to publish the new endpoint after commit.
		return portsMsg{id: id, kind: "apply", result: result, err: err,
			saveOutcome: observeSave(ctx, backend, err == nil || result.Changed)}
	}
}

func (p *portsState) recordApply(result app.RuntimeSettingsResult, committed bool) {
	p.result, p.applied = result, committed
	p.step, p.focus = "result", "ports.done"
	if committed {
		p.current = result.Settings
		if p.accessEditor() {
			p.access = accessDraft{}
		}
	}
	p.clearReview()
}

// A failed save still owns its draft while offering Retry. A committed
// result can legitimately refer to the generation the write just replaced.
func (p *portsState) hasPendingDraft() bool {
	return p.step == "edit" || p.step == "review" || p.step == "result" && !p.applied
}

func (p *portsState) invalidateStaleDraft(installed bool, generation string, locale i18n.Localizer) bool {
	if p.core != nil && (!installed || p.core.generation != generation) {
		// Drop private upstream addresses and any approval tied to the old generation.
		p.core, p.access = &coreDraft{}, accessDraft{}
		p.clearReview()
		p.step, p.focus, p.err = "stale", "ports.done", ""
		p.viewport.GotoTop()
		return true
	}
	if (p.kind == "auth" || p.kind == "control") &&
		(!installed || p.access.generation != generation) {
		p.access = accessDraft{}
		p.clearReview()
		p.step, p.focus, p.err = "load-error", "ports.retry", locale.T("diagnostic.settings.editChanged")
		return true
	}
	return false
}

func (p *portsState) discardDraft() {
	p.open = false
	p.viewport.SetContent("")
	p.startConflict = nil
	p.core = nil
	p.access = accessDraft{}
	p.terminal, p.bypassOriginal, p.tun = terminalDraft{}, localproxy.BypassRules{}, tunDraft{}
	p.clearReview()
}

// A delayed click can still refer to the previous screen. Only an
// uncommitted result can offer another attempt to write.
func (p *portsState) acceptsAction(id string) bool {
	if !p.open {
		return false
	}
	if p.startConflict != nil || id == "ports.cancel" {
		return true
	}
	switch p.step {
	case "review":
		return id == "ports.back" || id == "ports.apply"
	case "result":
		if p.kind == "bypass" {
			return id == "bypass.refresh"
		}
		return id == "ports.done" || id == "ports.retry" && !p.applied
	case "load-error":
		return id == "ports.retry"
	case "stale":
		return id == "ports.done"
	}
	return id != "ports.back" && id != "ports.apply" && id != "ports.retry"
}
