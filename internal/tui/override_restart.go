package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const overrideRestartForm = "override-restart"

// Keep the editor or manager intact until the user accepts a restart.
type overrideRestart struct {
	edit          app.OverrideEdit
	approval      *app.CoreRestartConfirmation
	parent, focus string
}

func (m *Model) saveOverride(edit app.OverrideEdit, approval *app.CoreRestartConfirmation) tea.Cmd {
	parent, backend := m.form, m.backend
	save := func(ctx context.Context) (*overrideRestart, error) {
		required, err := backend.SaveOverrideEdit(ctx, edit, approval)
		if err != nil || required == nil {
			return nil, err
		}
		return &overrideRestart{edit: edit, approval: required, parent: parent, focus: "overrideRestart.cancel"}, nil
	}
	if parent == customizationForm {
		return m.runCustomizationJob("override", func(ctx context.Context) customizationResult {
			review, err := save(ctx)
			return customizationResult{review: review, err: err}
		})
	}
	success := m.tr("profile_editor.saved")
	return m.beginAction(m.tr("profile_editor.saving"), func(ctx context.Context) resultMsg {
		review, err := save(ctx)
		if review != nil || err != nil {
			return resultMsg{overrideReview: review, keepSnapshot: review != nil, err: err}
		}
		return resultMsg{success: success}
	}, m.profileNotification("document.save."+string(app.ProfileOverrides), m.tr("profile_settings.save"), edit.Document.ID))
}

func (m *Model) reviewOverride(id uint64, review *overrideRestart) tea.Cmd {
	if !m.busy || id != m.id || m.form != review.parent {
		return nil
	}
	cancelled := m.opCtx.Err() != nil
	m.finishJob(id)
	m.message = ""
	if m.quitting {
		return tea.Quit
	}
	if !cancelled {
		m.profileDialogs.restart = *review
		m.form, m.hover = overrideRestartForm, ""
	}
	return nil
}

func (m *Model) overrideRestartAction(id string) tea.Cmd {
	if m.form != overrideRestartForm || m.busy || m.quitting {
		return nil
	}
	if id != "overrideRestart.cancel" && (id != "overrideRestart.confirm" || !m.targetVisible(id)) {
		return nil
	}
	r := m.profileDialogs.restart
	m.form, m.hover = r.parent, ""
	m.profileDialogs.restart = overrideRestart{}
	if id == "overrideRestart.confirm" {
		return m.saveOverride(r.edit, r.approval)
	}
	return nil
}

func (m *Model) renderOverrideRestart(base string) (string, []layout.Region) {
	width := min(66, m.width)
	r := &m.profileDialogs.restart
	title := "profile_editor.override_restart"
	if r.edit.Toggle {
		title = "profile_editor.override_toggle_restart"
	} else if len(r.edit.Text) == 0 {
		title = "profile_editor.override_remove_restart"
	}
	b := modal.Confirmation(width, m.modalHeight(), m.tr(title), []string{m.tr("ports.restart_warning")},
		m.modalButton("overrideRestart.cancel", m.tr("wizard.cancel"), widget.ButtonSecondary, r.focus),
		m.modalButton("overrideRestart.confirm", m.tr("ports.apply_restart"), widget.ButtonDangerConfirm, r.focus))
	if len(b.Targets) == 0 {
		r.focus = "overrideRestart.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}
