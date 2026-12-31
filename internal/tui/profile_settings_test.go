package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
)

func finishProfileSettingsLoad(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatal("missing profile settings lookup")
	}
	msg := cmd()
	for {
		cmds, ok := msg.(tea.BatchMsg)
		if !ok {
			break
		}
		msg = cmds[0]()
	}
	if _, ok := msg.(profileSettingsLoadedMsg); !ok {
		t.Fatalf("unexpected settings response %T", msg)
	}
	m, _ = update(m, msg)
	return m
}

func openSettingsForTest(t *testing.T, m Model, id string) Model {
	t.Helper()
	cmd := m.openProfileSettings(id)
	return finishProfileSettingsLoad(t, m, cmd)
}

func TestProfileSettingsWaitForPrivateValuesWithoutFlashingAnEmptyForm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		value := app.ProfileSettings{ID: "item", Name: "Example", Address: "https://example.invalid/private"}
		b := &fakeBackend{snapshot: app.Snapshot{Profiles: []string{"item"}, ProfileDetails: profileFixtures("item")}}
		b.getProfileSettings = func(context.Context, string) (app.ProfileSettings, error) { return value, nil }
		m := profileInteractionsModel(b, 120, 36)
		defer m.stopRuntime()
		read := commandBatch(t, m.openProfileSettings("item"))
		m.layout()
		if m.dashboardDimmed() || len(m.targets) != 0 || strings.Contains(ansi.Strip(m.screen), m.tr("profile_settings.title")) {
			t.Fatal("a short read showed an empty form or left the page clickable")
		}
		m, _ = update(m, read[0](), read[1]())
		if m.busy || m.profileDialogs.fields.source.Value() != value.Address || m.message != "" || !m.dashboardDimmed() {
			t.Fatal("delayed progress interrupted the loaded profile form")
		}
		m.closeProfileCreate()
		read = commandBatch(t, m.openProfileSettings("item"))
		m, _ = update(m, read[1]())
		if !m.busy || !strings.Contains(ansi.Strip(m.screen), m.tr("profile_settings.loading")) {
			t.Fatal("a slow profile read omitted progress")
		}
		late := read[0]()
		m, _ = update(m, special(tea.KeyEscape), late)
		if m.busy || m.form != "" || m.profileDialogs.fields.settings != nil || strings.Contains(m.screen, value.Address) {
			t.Fatal("a canceled read restored private profile fields")
		}
	})
}

func TestProfileSettingsSaveTogetherAndRetainFailedEdits(t *testing.T) {
	original := app.ProfileSettings{ID: "p-id", Name: "Provider name", Description: "old", Address: "https://provider.example/secret", UserAgent: "Previous/1.0"}
	var saved []app.ProfileSettings
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: []string{"p-id"}, ProfileDetails: []app.ProfileInfo{{ID: "p-id", Name: original.Name}}},
		getProfileSettings: func(context.Context, string) (app.ProfileSettings, error) { return original, nil },
		saveProfileSettings: func(_ context.Context, s app.ProfileSettings) error {
			saved = append(saved, s)
			if len(saved) == 1 {
				return errors.New("unreadable source")
			}
			return nil
		}}
	m := profileInteractionsModel(b, 120, 32)
	m = openSettingsForTest(t, m, original.ID)
	if m.profileDialogs.fields.name.Value() != original.Name || m.profileDialogs.fields.description.Value() != original.Description || m.profileDialogs.fields.source.Value() != original.Address || m.profileDialogs.fields.userAgent.Value() != original.UserAgent {
		t.Fatal("fields not prefilled")
	}
	m.profileDialogs.fields.userAgent.SetValue("")
	if !m.profileSettingsDirty() {
		t.Fatal("clearing only the User-Agent was not detected as an edit")
	}
	m.profileDialogs.fields.name.SetValue("new name")
	m.profileDialogs.fields.description.SetValue("")
	m.profileCreateSetField(profileCreateSource)
	for _, invalid := range []string{"", "https://"} {
		m.profileDialogs.fields.source.SetValue(invalid)
		m, _ = update(m, special(tea.KeyEnter))
		if m.busy || m.failure == "" || m.form != "profile-settings" || len(saved) != 0 {
			t.Fatal("missing or malformed source escaped form validation")
		}
	}
	m.profileDialogs.fields.source.SetValue("https://example.invalid/new")
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if m.form != "profile-settings" || m.failure == "" || m.profileDialogs.fields.source.Value() != "https://example.invalid/new" || m.profileDialogs.fields.name.Value() != "new name" {
		t.Fatal("failed save lost draft")
	}
	m.profileDialogs.fields.source.SetValue(original.Address)
	m, _ = update(m, special(tea.KeyTab))
	assertFocus(t, m, "profile-create.user-agent")
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, paste("Updated/2.0"), special(tea.KeyTab))
	assertFocus(t, m, "profile-create.timeout")
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != profileProxyUpdatesID {
		t.Fatal("remote settings skipped the proxy update switch")
	}
	for _, want := range []int{profileCreateCancel, profileCreateSave} {
		m, _ = update(m, special(tea.KeyTab))
		if m.focus != profileCreateFieldID(want) || m.busy {
			t.Fatalf("Tab focused %s, want %s before saving", m.focus, profileCreateFieldID(want))
		}
	}
	m, cmd = update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if len(saved) != 2 || saved[1].ID != original.ID || saved[1].Address != original.Address || saved[1].Description != "" || saved[1].Name != "new name" || saved[1].UserAgent != "Updated/2.0" || m.form != "" || m.focus != "profile.0" {
		t.Fatal("settings save did not submit one complete form or restore card focus")
	}
	if strings.Contains(ansi.Strip(m.screen), original.Address) {
		t.Fatal("private source remained visible after save")
	}
}

func TestProfileSettingsExpiryFollowsLoadedSource(t *testing.T) {
	const id = "work"
	old := time.Date(2030, 5, 6, 12, 0, 0, 0, time.Local)
	renewed := old.AddDate(1, 0, 0)
	for _, tc := range []struct {
		name    string
		expires int64
	}{
		{"changed expiry", renewed.Unix()},
		{"no quota", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Another session changed the URL on the same host after the card was read.
			card := app.ProfileInfo{ID: id, Name: "Old", Origin: "provider.invalid", Kind: "remote", Quota: &profile.Quota{ExpiresAt: old.Unix()}}
			current := app.ProfileSettings{ID: id, Name: "Renewed", Address: "https://provider.invalid/new", ExpiresAt: tc.expires}
			b := &fakeBackend{
				snapshot:           app.Snapshot{Installed: true, Profiles: []string{id}, ProfileDetails: []app.ProfileInfo{card}},
				getProfileSettings: func(context.Context, string) (app.ProfileSettings, error) { return current, nil },
			}
			m := profileInteractionsModel(b, 160, 45)
			m, cmd := update(m, special(tea.KeyEnter))
			m = finishProfileSettingsLoad(t, m, cmd)
			if m.profileSettingsDirty() || m.profileDialogs.fields.source.Value() != current.Address {
				t.Fatal("settings did not load the current address")
			}
			check := func(wantDate bool) {
				t.Helper()
				frame, _ := m.renderProfileForm("")
				view := ansi.Strip(frame)
				if strings.Contains(view, old.Format(time.DateOnly)) || strings.Contains(view, renewed.Format(time.DateOnly)) != wantDate ||
					strings.Contains(view, m.tr("profiles.expires")) != wantDate {
					t.Errorf("unexpected expiry in settings for %s", tc.name)
				}
			}
			check(tc.expires != 0)
			m.profileDialogs.fields.name.SetValue("Renamed")
			check(tc.expires != 0)
			m.profileDialogs.fields.source.SetValue("https://provider.invalid/draft")
			check(false)
			m.profileDialogs.fields.source.SetValue(current.Address)
			check(tc.expires != 0)
		})
	}
}

func TestProfileSettingsKeyboardResizeAndExternalChanges(t *testing.T) {
	m := profileNavigationModel(160, 40)
	m = openSettingsForTest(t, m, "gamma")
	for _, size := range [][2]int{{80, 24}, {60, 20}, {40, 16}, {160, 40}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, field := range []int{profileCreateDescription, profileCreateSource, profileCreateUserAgent, profileCreateTimeout, profileCreateProxyUpdates, profileCreateCancel, profileCreateSave, profileCreateName} {
			m, _ = update(m, special(tea.KeyTab))
			if m.focus != profileCreateFieldID(field) {
				t.Fatalf("focus %s at %v", m.focus, size)
			}
			findTarget(t, m, m.focus)
		}
	}
	next := m.snapshot
	next.Profiles = []string{"gamma", "alpha"}
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: next})
	if m.name != "gamma" || m.form != "profile-settings" {
		t.Fatal("reorder retargeted settings")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != "" || m.focus != "profile.0" {
		t.Fatalf("Escape did not restore current card position: form=%q focus=%q names=%v", m.form, m.focus, profileview.IDs(m.snapshot.Profiles))
	}
	m = openSettingsForTest(t, m, "gamma")
	next.Profiles = []string{"alpha"}
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: next})
	if m.form != "" || m.name != "" {
		t.Fatal("removed profile retained its settings form")
	}
}

func TestProfileSettingsRetainDraftWhenOriginalDisappears(t *testing.T) {
	for _, tc := range []struct {
		name, language string
		save, readFail bool
	}{
		{"failed save", i18n.English, true, false},
		{"failed save and readback", i18n.English, true, true},
		{"background refresh", i18n.Chinese, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := app.ProfileSettings{ID: "old", Name: "Office", Address: "https://example.invalid/mock"}
			snapshot := func(id string) app.Snapshot {
				return app.Snapshot{Installed: true, Profiles: []string{id}, ProfileDetails: []app.ProfileInfo{{ID: id, Name: original.Name, Kind: "remote"}}}
			}
			b := &fakeBackend{snapshot: snapshot(original.ID)}
			b.getProfileSettings = func(context.Context, string) (app.ProfileSettings, error) { return original, nil }
			attempts := 0
			b.saveProfileSettings = func(_ context.Context, s app.ProfileSettings) error {
				attempts++
				if s.ID != original.ID || s.Name != "Renamed" || s.Description != "unsaved changes" {
					t.Fatal("submitted a different profile or draft")
				}
				return diag.New("diagnostic.profile.missing", "profile does not exist")
			}
			m := profileInteractionsModel(b, 160, 40)
			m.locale = i18n.New(tc.language)
			m = profileMenuRightClick(t, m, "profile.0")
			m, cmd := chooseProfileMenuItem(t, m, "settings")
			m = finishProfileSettingsLoad(t, m, cmd)
			m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, paste("Renamed"), special(tea.KeyTab), paste("unsaved changes"))

			// A different profile now occupies the same slot with the same display name.
			b.snapshot = snapshot("new")
			if tc.save {
				if tc.readFail {
					b.snapshotErr = errors.New("snapshot unavailable")
				}
				m, cmd = clickTarget(t, m, "profile-create.save")
				m = finishProfileJob(t, m, cmd)
			} else {
				m, _ = update(m, special(tea.KeyEnter))
				assertFocus(t, m, "profile-create.save")
				m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: b.snapshot})
			}
			if m.form != "profile-settings" || m.name != original.ID || !m.profileSettingsDirty() ||
				m.profileDialogs.fields.name.Value() != "Renamed" || m.profileDialogs.fields.description.Value() != "unsaved changes" ||
				m.profileDialogs.fields.source.Value() != original.Address {
				t.Fatal("removed profile lost or retargeted its settings draft")
			}
			check := func() {
				t.Helper()
				if hasAction(m.targets, "profile-create.save") || m.focus == "profile-create.save" || m.busy ||
					!strings.Contains(ansi.Strip(m.screen), m.tr("profile_settings.removed")) {
					t.Fatal("missing profile must explain why the draft cannot be saved")
				}
			}
			check()
			m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
			m, _ = clickTarget(t, m, "profile-create.source")
			m, _ = update(m, paste("-edited"), special(tea.KeyEnter))
			check()
			if tc.readFail && (len(m.notification.Items) != 1 || !m.notification.Items[0].Critical) {
				t.Fatal("lost the separate readback failure")
			}
			if tc.save {
				m, _ = update(m, special(tea.KeyEscape))
			} else {
				m, _ = clickTarget(t, m, "profile-create.cancel")
			}
			if m.form != "" || m.profileDialogs.fields.settings != nil || strings.Contains(ansi.Strip(m.screen), original.Address) ||
				tc.save && attempts != 1 || !tc.save && attempts != 0 {
				t.Fatal("closing the draft leaked an address, retained the form or submitted again")
			}
		})
	}
}

func TestProfileSettingsMissingDuringLoadReportsFailure(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: []string{"old"}}}
	b.getProfileSettings = func(context.Context, string) (app.ProfileSettings, error) {
		return app.ProfileSettings{}, diag.New("diagnostic.profile.missing", "profile does not exist")
	}
	m := profileInteractionsModel(b, 120, 32)
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: app.Snapshot{Installed: true}})
	m = finishProfileSettingsLoad(t, m, cmd)
	if m.form != "" || m.busy || m.failure == "" || len(m.notification.Items) != 1 || m.notification.Items[0].Kind != "error" {
		t.Fatal("missing profile suppressed the pending settings lookup error")
	}
}
