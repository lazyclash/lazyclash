package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

type overrideReviewBackend struct {
	*overrideEditFixtureBackend
	review *app.CoreRestartConfirmation
}

func (b *overrideReviewBackend) SaveOverrideEdit(ctx context.Context, edit app.OverrideEdit, confirmation *app.CoreRestartConfirmation) (*app.CoreRestartConfirmation, error) {
	if confirmation == nil {
		b.review = &app.CoreRestartConfirmation{}
		return b.review, nil
	}
	if confirmation != b.review {
		panic("confirmed the wrong change")
	}
	return b.overrideEditFixtureBackend.SaveOverrideEdit(ctx, edit, confirmation)
}

func TestOverrideRestartConfirmationKeepsDraftAndReturnsToManager(t *testing.T) {
	const text = "keep-alive-idle: 75\n"
	for _, global := range []bool{true, false} {
		m, b := openOverrideEditFixture(t, global, "")
		m.backend = &overrideReviewBackend{overrideEditFixtureBackend: b}
		m = replaceInlineProfileText(m, text)
		for _, cancel := range []bool{true, false} {
			var cmd tea.Cmd
			m, cmd = clickTarget(t, m, profileEditorSave)
			m, _ = update(m, profileJobMessage(t, cmd))
			if m.form != overrideRestartForm || m.profileDialogs.restart.focus != "overrideRestart.cancel" || m.busy || b.writes != 0 ||
				!strings.Contains(ansi.Strip(m.screen), m.tr("ports.restart_warning")) || !m.ctrlCHasDraft() {
				t.Fatal("restart did not wait on the safe action with the draft suspended")
			}
			if cancel {
				m, _ = update(m, special(tea.KeyEnter))
				if m.form != "profile-document" || string(m.profileDialogs.editor.inline.draftBytes()) != text || b.writes != 0 {
					t.Fatal("cancelled save lost the draft")
				}
			}
		}
		m, _ = update(m, special(tea.KeyTab), tea.WindowSizeMsg{Width: 16, Height: 6}, tea.WindowSizeMsg{Width: 40, Height: 24})
		if m.profileDialogs.restart.focus != "overrideRestart.cancel" {
			t.Fatal("resize left confirmation selected")
		}
		m, cmd := clickTarget(t, m, "overrideRestart.confirm")
		m, reload := update(m, profileJobMessage(t, cmd))
		if m.form != customizationForm || b.writes != 1 || string(b.written) != text || m.profileDialogs.restart.approval != nil {
			t.Fatal("did not apply exactly once")
		}
		m.finishCustomization(t, reload)
	}
}

func TestOverrideToggleWaitsForRestartConfirmation(t *testing.T) {
	m, b := openOverrideEditFixture(t, true, "keep-alive-idle: 75\n")
	m.backend = &overrideReviewBackend{overrideEditFixtureBackend: b}
	m, _ = update(m, special(tea.KeyEscape))
	m.clickCustomization(t, overrides.ToggleID)
	if m.form != overrideRestartForm || b.overrideWrites != 0 {
		t.Fatal("published toggle before acceptance")
	}
	m.clickCustomization(t, "overrideRestart.confirm")
	if m.form != customizationForm || b.overrideWrites != 1 || !b.saved.GlobalOverrideEnabled {
		t.Fatal("toggle not published after acceptance")
	}
}
