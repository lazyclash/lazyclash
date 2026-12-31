package tui

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestLANAddressSuggestionsBelongToOneOpenEditor(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.Generation, b.snapshot.Service.Active = "active", true
	b.snapshot.RuntimeSettings.BindAddress = "192.0.2.1"
	b.bindAddresses = []app.BindAddressOption{{Address: "192.0.2.42", Interface: "eth0"}}
	m := focusedPortsEntry(b, 160, 45)
	defer m.stopRuntime()
	read := m.applySettingsSwitch(settings.AllowLANToggleID, true)
	m.layout()
	if m.busy || m.network.Step != "edit" || !m.network.Access.AllowLAN || m.network.Current.AllowLAN ||
		m.network.Field(network.BindAddressID).Value() != "192.0.2.1" || read == nil {
		t.Fatal("the switch must preselect its new state without waiting for addresses or saving")
	}
	late := read()
	m.closeNetwork()
	read = m.applySettingsSwitch(settings.AllowLANToggleID, true)
	m.layout()
	m, _ = clickTarget(t, m, network.BindAddressID)
	m, _ = update(m, tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, paste("192.0.2.9"))
	cancel := findTarget(t, m, "ports.cancel")
	m, _ = update(m, late)
	if hasAction(m.targets, network.BindMenuID) {
		t.Fatal("suggestions from a closed editor appeared in the new form")
	}
	m, _ = update(m, read())
	if !hasAction(m.targets, network.BindMenuID) || !m.network.Access.AllowLAN || m.network.Focus != network.BindAddressID ||
		m.network.Field(network.BindAddressID).Value() != "192.0.2.9" || findTarget(t, m, "ports.cancel") != cancel {
		t.Fatal("address suggestions moved the form or replaced an in-progress edit")
	}
	m, _ = update(m, special(tea.KeyDown))
	findTarget(t, m, network.BindOptionPrefix+"192.0.2.42")
}

func TestNetworkSnapshotEditorsDropReplacedGenerations(t *testing.T) {
	for _, kind := range []string{"proxy", "lan", "rules"} {
		t.Run(kind, func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			b.snapshot.Generation = "original"
			m := focusedPortsEntry(b, 120, 36)
			defer m.stopRuntime()
			if cmd := m.openNetwork(kind); cmd != nil || m.busy || m.network.Step != "edit" {
				t.Fatal("opening a saved network form scheduled a read")
			}
			m.snapshot.Generation, m.snapshot.RuntimeSettings.MixedPort = "replacement", 7899
			if m.activateNetwork("ports.save") != nil || m.network.Step != "load-error" || m.network.Access.Inputs != nil {
				t.Fatal("a stale draft survived a generation change")
			}
			if m.activateNetwork("ports.retry") != nil || m.network.Step != "edit" || m.network.Current.MixedPort != 7899 || m.network.Problem != "" {
				t.Fatal("retry did not restore the current snapshot")
			}
		})
	}
}

func TestNetworkEditorRejectsSettingsSupersededByAHeartbeat(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.Generation = "previous"
	m := focusedPortsEntry(b, 120, 36)
	defer m.stopRuntime()
	m.snapshot.ServiceObservedAt = time.Now()
	m.runtime.sourceAt = m.snapshot.ServiceObservedAt.Add(time.Second)
	m.runtime.source = app.ConfigSource{Installation: "instance", Generation: "active"}
	cmd := m.openNetwork("rules")
	if !m.network.Opening() {
		t.Fatal("a newer runtime generation was ignored when opening the editor")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Step != "load-error" || m.network.Access.Areas != nil || hasAction(m.targets, "ports.save") {
		t.Fatal("the unverified result became editable before the new snapshot arrived")
	}
	m.snapshot.Generation, m.snapshot.Source = "active", m.runtime.source
	m.snapshot.RuntimeSettings.LANAllowedIPs = "192.0.2.0/24"
	if m.activateNetwork("ports.retry") != nil || m.network.Step != "edit" ||
		m.network.Textarea(network.AllowedNetworksID).Value() != "192.0.2.0/24" {
		t.Fatal("retry missed the refreshed settings")
	}
}

func TestCredentialEditorsReadOnDemandAndDelayProgress(t *testing.T) {
	for _, kind := range []string{"auth", "control"} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := &fakeBackend{snapshot: settingsTestSnapshot()}
				b.snapshot.Generation = "current"
				reads := 0
				b.getSettings = func(context.Context) (app.RuntimeSettings, error) {
					t.Fatal("credential read unnecessarily fetched public settings again")
					return app.RuntimeSettings{}, nil
				}
				b.getControlSecret = func(_ context.Context, saved app.RuntimeSettings) (string, error) {
					if saved != b.snapshot.RuntimeSettings {
						t.Fatal("secret was not requested for the observed settings")
					}
					reads++
					return "saved-key", nil
				}
				b.getAuthEditor = func(_ context.Context, saved app.RuntimeSettings, generation string) (app.ProxyAuthSettings, map[string]string, error) {
					if generation != b.snapshot.Generation || saved != b.snapshot.RuntimeSettings {
						t.Fatal("passwords were not requested for the observed settings")
					}
					reads++
					return app.ProxyAuthSettings{Usernames: []string{"tester"}}, map[string]string{"tester": "password"}, nil
				}
				m := focusedPortsEntry(b, 120, 36)
				defer m.stopRuntime()
				for _, slow := range []bool{false, true} {
					start := time.Now()
					cmds := commandBatch(t, m.openNetwork(kind))
					m.layout()
					if !m.network.Opening() || m.dashboardDimmed() || len(m.targets) != 0 || strings.Contains(ansi.Strip(m.screen), m.tr("ports.loading_current")) {
						t.Fatal("a partial form flashed or the underlying page remained clickable")
					}
					if slow {
						m, _ = update(m, cmds[1]())
						if time.Since(start) != 150*time.Millisecond || m.network.Step != "loading" ||
							!strings.Contains(ansi.Strip(m.screen), m.tr("ports.loading_current")) || hasAction(m.targets, "ports.save") {
							t.Fatal("a slow read did not show delayed, read-only progress")
						}
					}
					m, _ = update(m, cmds[0]())
					if !slow {
						m, _ = update(m, cmds[1]())
					}
					if m.network.Step != "edit" || m.busy || kind == "auth" && len(m.network.Access.Auth.Rows) != 1 ||
						kind == "control" && m.network.Access.SavedSecret != "saved-key" {
						t.Fatal("the finished form was missing credentials or overwritten by delayed progress")
					}
					m.closeNetwork()
					if m.network.Access.Auth.Rows != nil || m.network.Access.SavedSecret != "" {
						t.Fatal("closing the form retained credentials")
					}
				}
				if reads != 2 {
					t.Fatalf("expected one private read on each open, got %d", reads)
				}
			})
		})
	}
}
