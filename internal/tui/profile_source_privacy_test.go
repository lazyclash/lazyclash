package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfileNamePrivacyAcrossViews(t *testing.T) {
	const name = "https://example.invalid/subscription?token=fixture"
	m := profileNavigationModel(160, 40)
	t.Cleanup(m.cancel)
	m.snapshot.Applied, m.snapshot.AppliedName = "beta", name
	m.snapshot.ProfileDetails[2].Name = name
	m.snapshot.ConfigReady, m.snapshot.HasRun, m.snapshot.GuideDismissed = true, true, true
	m.layout()
	check := func(where, text string) {
		t.Helper()
		text = ansi.Strip(text)
		if strings.Contains(text, "example.invalid") || strings.Contains(text, "fixture") || !strings.Contains(text, "beta") {
			t.Errorf("%s did not use the stable ID for a URL-shaped name", where)
		}
	}
	check("card", m.screen)
	start := findTarget(t, m, profiles.DragPrefix+"0")
	m, _ = update(m, tea.MouseClickMsg{X: start.X, Y: start.Y, Button: tea.MouseLeft})
	to := findTarget(t, m, "profile.1")
	m, _ = update(m, tea.MouseMotionMsg{X: to.X + to.W/2, Y: to.Y + to.H/2, Button: tea.MouseLeft})
	check("drag hint", m.profileView().DragHelp())
	m, _ = update(m, special(tea.KeyEscape))
	m.navigate("overview")
	m.layout()
	check("overview", m.screen)
	m.navigate("profiles")
	m.openProfileDelete("beta")
	m.layout()
	check("delete confirmation", m.screen)
	m.name = "alpha"
	check("replacement option", m.profileReplacementSelect().Items[0].Label)
	m.name = "beta"
	editor, _ := m.renderProfileEditor(m.screen)
	check("editor", editor)
	draft := &m.profileDialogs.customization.Draft
	draft.ProfileID, draft.ProfileName = "beta", name
	check("override title", m.customizationProfileName())
	if m.snapshot.ProfileDetails[2].Name != name || draft.ProfileName != name {
		t.Fatal("rendering modified the editable name")
	}
}

func TestProfileImportUsesSafeNameWithoutChangingReceipt(t *testing.T) {
	saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "travel", Name: "/private/fixture.yaml"}}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "office"}}
	b.saveProfile = func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) { return saved, nil }
	b.completeImport = func(_ context.Context, receipt app.ProfileSaveResult) error {
		if receipt != saved {
			t.Fatal("display name replaced the saved profile receipt")
		}
		return nil
	}
	m := ready(b)
	t.Cleanup(m.cancel)
	m.profilesUI.URL.SetValue("/tmp/travel.yaml")
	result := profileJobResult(t, m.beginProfileURLImport())
	if result.success != m.tr("feedback.profile_created", saved.ID) {
		t.Error("first import result exposed the source path")
	}
	m, cmd := update(m, result)
	m = finishProfileJob(t, m, cmd)
	if len(m.notification.Items) != 1 || m.notification.Items[0].Message != m.tr("profiles.imported", saved.ID) {
		t.Fatal("final import notice did not use the stable ID")
	}
}

func TestProfileSettingsAddressVisibleAndDirectlyEditable(t *testing.T) {
	initial := app.ProfileSettings{ID: "p", Name: "Example", Address: "https://example.org/private?token=secret"}
	var saved app.ProfileSettings
	b := &fakeBackend{
		snapshot:            app.Snapshot{Installed: true, Profiles: []string{initial.ID}},
		getProfileSettings:  func(context.Context, string) (app.ProfileSettings, error) { return initial, nil },
		saveProfileSettings: func(_ context.Context, values app.ProfileSettings) error { saved = values; return nil },
	}
	m := openSettingsForTest(t, profileInteractionsModel(b, 120, 32), initial.ID)
	const source = "profile-create.source"
	checkVisible := func(address string) {
		t.Helper()
		if !strings.Contains(ansi.Strip(m.View().Content), address) || !hasAction(m.targets, source+".clear") {
			t.Fatal("missing address or clear action")
		}
	}
	checkVisible(initial.Address)
	m, _ = update(m, special(tea.KeyTab), special(tea.KeyTab))
	if m.focus != source || m.View().Cursor == nil || m.profileSettingsDirty() {
		t.Fatal("Tab should directly focus the unchanged address")
	}
	m, _ = update(m, paste("-new"), special(tea.KeyTab))
	checkVisible(initial.Address + "-new")
	m, _ = clickTarget(t, m, source)
	if m.focus != source || m.View().Cursor == nil {
		t.Fatal("click did not focus the address")
	}
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if strings.Contains(ansi.Strip(m.View().Content), "secret") {
		t.Fatal("the subscription list exposed the URL after saving")
	}
	if saved.Address != initial.Address+"-new" {
		t.Fatal("saving discarded the edited address")
	}
}

func TestProfileSettingsRenameRetainsPrivateAddress(t *testing.T) {
	initial := app.ProfileSettings{ID: "p", Name: "Example", Address: "https://example.org/" + strings.Repeat("secret", 1500)}
	var saved app.ProfileSettings
	b := &fakeBackend{
		snapshot:            app.Snapshot{Profiles: []string{initial.ID}},
		getProfileSettings:  func(context.Context, string) (app.ProfileSettings, error) { return initial, nil },
		saveProfileSettings: func(_ context.Context, values app.ProfileSettings) error { saved = values; return nil },
	}
	m := openSettingsForTest(t, profileInteractionsModel(b, 120, 32), initial.ID)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "secret") || !strings.Contains(view, m.tr("profile_settings.address")) || !hasAction(m.targets, "tooltip:profile-create.source") ||
		hasAction(m.targets, "profile-create.source") || m.profileSettingsDirty() {
		t.Fatal("the read-only address was hidden, actionable, or changed on load")
	}
	m, _ = update(m, paste("-renamed"))
	m, cmd := clickTarget(t, m, "profile-create.save")
	finishProfileJob(t, m, cmd)
	if saved.Name != initial.Name+"-renamed" || saved.Address != initial.Address {
		t.Fatal("renaming should retain the entire private address even without a core")
	}
}

func TestProfileSettingsProtectChangedSourceUntilCleared(t *testing.T) {
	initial := app.ProfileSettings{ID: "p", Name: "Example", Address: "/tmp/local.yaml"}
	var saved app.ProfileSettings
	b := &fakeBackend{
		snapshot:            app.Snapshot{Installed: true, Profiles: []string{initial.ID}},
		getProfileSettings:  func(context.Context, string) (app.ProfileSettings, error) { return initial, nil },
		saveProfileSettings: func(_ context.Context, values app.ProfileSettings) error { saved = values; return nil },
	}
	m := openSettingsForTest(t, profileInteractionsModel(b, 120, 32), initial.ID)
	const source = "profile-create.source"
	m, _ = clickTarget(t, m, source+".clear")
	m, _ = update(m, paste("https://example.org/private?token=secret"), special(tea.KeyHome))
	for range len("https://") {
		m, _ = update(m, special(tea.KeyDelete))
		if m.paths.Active {
			t.Fatal("a partial address was used for path completion")
		}
	}
	m, _ = update(m, special(tea.KeyTab))
	m, _ = clickTarget(t, m, "profile-create.save")
	if m.busy || m.failure != m.tr("profile_settings.partial_address") ||
		!strings.Contains(ansi.Strip(m.View().Content), "secret") {
		t.Fatal("a partial address should stay visible for correction without being saved as a path")
	}
	m, _ = clickTarget(t, m, source)
	m, _ = clickTarget(t, m, source+".clear")
	m, _ = update(m, paste("/tmp/other.yaml"))
	if !m.paths.Active || m.privateProfileSource() {
		t.Fatal("clearing the URL did not restore local path completion")
	}
	m, cmd := update(m, special(tea.KeyEnter))
	finishProfileJob(t, m, cmd)
	if saved.Address != "/tmp/other.yaml" {
		t.Fatal("an explicit local file replacement was not saved")
	}
}

func TestProfileSettingsRequireVisibleFieldAndFreshEnter(t *testing.T) {
	initial := app.ProfileSettings{ID: "p", Name: "Example", Address: "https://example.org/private?token=secret"}
	b := &fakeBackend{
		snapshot:           app.Snapshot{Installed: true, Profiles: []string{initial.ID}},
		getProfileSettings: func(context.Context, string) (app.ProfileSettings, error) { return initial, nil },
	}
	// Leave room for only two framed inputs so Page Up hides the address.
	m := openSettingsForTest(t, profileInteractionsModel(b, 80, 15), initial.ID)
	for range 2 {
		m, _ = update(m, special(tea.KeyTab))
	}
	m, _ = update(m, special(tea.KeyPgUp))
	if m.focus != "profile-create.source" || hasAction(m.targets, m.focus) {
		t.Fatal("expected the address to have scrolled out of view")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
	if m.form != "profile-settings" || !hasAction(m.targets, m.focus) || m.View().Cursor == nil || !strings.Contains(ansi.Strip(m.View().Content), "secret") {
		t.Fatal("Enter should return to the editor without submitting the form on repeat")
	}
	m, _ = update(m, paste("-edited"), special(tea.KeyPgUp), special(tea.KeyEnter))
	if m.busy || m.form != "profile-settings" || !hasAction(m.targets, m.focus) || m.View().Cursor == nil {
		t.Fatal("Enter should restore focus to the offscreen draft without submitting")
	}
	for _, field := range []int{profileCreateUserAgent, profileCreateTimeout, profileCreateProxyUpdates} {
		m, _ = update(m, special(tea.KeyTab), special(tea.KeyPgUp))
		id := profileCreateFieldID(field)
		if m.focus != id || hasAction(m.targets, id) {
			t.Fatalf("expected %s to be selected and offscreen", id)
		}
		m, _ = update(m, special(tea.KeyEnter))
		if m.focus != id || !hasAction(m.targets, id) || m.profileDialogs.fields.proxyUpdates {
			t.Fatalf("Enter activated offscreen control %s", id)
		}
	}
}
