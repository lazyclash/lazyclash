package tui

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestProfileDialogEditorsFollowFormLifetime(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	t.Logf("Model %d bytes, profileDialogs %d bytes", reflect.TypeFor[Model]().Size(), reflect.TypeFor[profileDialogs]().Size())
	checkClosed := func() {
		t.Helper()
		if m.profileDialogs.fields.profileInputs != nil || m.profileDialogs.customization.customizationWidgets != nil {
			t.Fatal("idle model retained subscription editors")
		}
	}
	checkClosed()
	m.openProfileCreate()
	m, _ = update(m, tea.PasteMsg{Content: "file"})
	m, _ = update(m, special(tea.KeyHome))
	next, _ := update(m, tea.PasteMsg{Content: "my-"})
	if m.profileDialogs.fields.source.Value() != "file" || next.profileDialogs.fields.source.Value() != "my-file" {
		t.Fatal("inserting into a source modified the previous frame")
	}
	m, _ = update(next, special(tea.KeyEscape))
	checkClosed()

	m = acceptCustomizationFixture(t, m, m.openProfileCustomizationPage(backend.snapshot.Applied, "", "rules"))
	m, _ = click(m, findTarget(t, m, incrementalFilter))
	m, _ = update(m, tea.PasteMsg{Content: "domain"})
	m, _ = update(m, special(tea.KeyHome))
	next, _ = update(m, tea.PasteMsg{Content: "a"})
	if m.profileDialogs.customization.incremental.filter.Value() != "domain" ||
		next.profileDialogs.customization.incremental.filter.Value() != "adomain" {
		t.Fatal("editing the rule filter modified the previous frame")
	}
	m.closeCustomization()
	checkClosed()
}
