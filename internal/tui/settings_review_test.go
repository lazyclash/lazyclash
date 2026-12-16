package tui

import (
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestPortsReviewInvalidatesApprovalWhenReturningToEdit(t *testing.T) {
	p := newPortsState()
	p.open, p.kind = true, "proxy"
	p.mixed.SetValue("7899")
	p.beginCheck()
	plan := app.RuntimeSettingsPlan{Changed: true, RestartRequired: true}
	if p.prepared(plan, i18n.New(i18n.English)) != waitForEditor || !p.acceptsAction("ports.apply") || p.focus != "ports.back" {
		t.Fatal("restart plan skipped review or focused confirmation")
	}
	p.resumeEditing()
	if p.plan.Changed || len(p.saveWarnings) > 0 || p.acceptsAction("ports.apply") || p.mixed.Value() != "7899" {
		t.Fatal("back retained approval or discarded the editable draft")
	}
	p.kind = keepAliveID
	p.core = &coreDraft{enabled: true, edit: app.CoreSettingsEdit{Generation: "old"}, confirmation: &app.CoreRestartConfirmation{}}
	p.review([]string{"ports.restart_warning"})
	p.resumeEditing()
	if p.core.confirmation != nil || p.core.edit.Generation != "" || !p.core.enabled || p.focus != coreEnabledID {
		t.Fatal("back did not separate the core draft from restart approval")
	}
}

func TestPortsApplyCommandFreezesTerminalDraftAndPlan(t *testing.T) {
	p := newPortsState()
	p.open, p.kind = true, "terminal"
	p.current.MixedPort = 7897
	p.terminal.mixedPort, p.terminal.defaultEnabled = 7899, true
	p.beginCheck()
	plan := app.RuntimeSettingsPlan{Current: p.current, Proposed: p.terminalProposal(), Changed: true}
	if p.prepared(plan, i18n.New(i18n.English)) != applyPlan {
		t.Fatal("ordinary change did not proceed")
	}
	cmd := p.applyCommand(t.Context(), 7, &fakeBackend{})
	p.terminal.defaultEnabled = false
	p.plan.Proposed.MixedPort = 8099
	msg := cmd().(portsMsg)
	if msg.id != 7 || !msg.committed || msg.snapshot == nil || !msg.snapshot.TerminalDefault || msg.result.Settings.MixedPort != 7899 {
		t.Fatal("write used values modified after scheduling")
	}
}

func TestPortsReviewRejectsHiddenTerminalListenerChange(t *testing.T) {
	p := newPortsState()
	p.open, p.kind = true, "terminal"
	p.terminal.defaultEnabled = true
	p.beginCheck()
	plan := app.RuntimeSettingsPlan{Current: p.current, Proposed: p.terminalProposal(), Changed: true}
	plan.Proposed.HTTPPort = 9099
	if p.prepared(plan, i18n.New(i18n.English)) != waitForEditor || p.step != "edit" || p.err == "" || p.plan.Changed || p.acceptsAction("ports.apply") {
		t.Fatal("terminal preferences accepted an unrelated listener change")
	}
}
