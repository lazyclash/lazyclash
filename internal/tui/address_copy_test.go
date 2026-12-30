package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func addressCopyBackend(users ...string) *fakeBackend {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	s := &b.snapshot
	s.Generation = "first"
	s.Service.State, s.Service.Active, s.Service.PID = "active", true, 71
	s.Service.StartTimestampMonotonic = 56
	s.Source = app.ConfigSource{Installation: "fixture", Generation: s.Generation, PID: s.Service.PID, Started: s.Service.StartTimestampMonotonic}
	s.RuntimeSettings.ProxyUserCount = len(users)
	b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
		return app.ProxyAuthSettings{Usernames: users}, nil
	}
	b.getProxyAddress = func(context.Context, app.ProxyAuthSettings, string) (string, error) {
		return "fixture-address", nil
	}
	b.getControlSecret = func(context.Context, app.RuntimeSettings) (string, error) { return "", nil }
	b.getControlAddress = func(context.Context, app.RuntimeSettings, bool) (string, error) {
		return "fixture-controller", nil
	}
	return b
}

func observeAddressCopyStatus(t *testing.T, m Model, change string) Model {
	t.Helper()
	s := m.snapshot
	event := app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, Installation: s.Source.Installation,
		Snapshot: app.RuntimeSnapshot{State: "ready", Generation: s.Generation, Service: s.Service}}
	switch change {
	case "uninstall":
		event.Installation, event.Snapshot = "", app.RuntimeSnapshot{State: "uninstalled"}
	case "reload":
		event.Snapshot.Generation = "second"
	case "restart":
		event.Snapshot.Service.StartTimestampMonotonic++
	}
	m, _ = update(m, runtimeResultMsg{generation: m.runtime.generation, events: []app.RuntimeEvent{event}})
	if m.runtime.snapshot.State != event.Snapshot.State || m.runtime.snapshot.Generation != event.Snapshot.Generation {
		t.Fatal("runtime status was not observed")
	}
	return m
}

func TestSavedAddressCopyFollowsObservedConfiguration(t *testing.T) {
	for _, action := range []string{"control", "single", "picker", "selected"} {
		for _, change := range []string{"reload", "uninstall", "restart"} {
			t.Run(action+"/"+change, func(t *testing.T) {
				var m Model
				var result tea.Msg
				if action == "control" {
					m = openControlCopyTest(t, addressCopyBackend())
					result = m.activateNetwork("ports.copyHTTPControl")()
				} else {
					users := []string{"first", "second"}
					if action == "single" {
						users = users[:1]
					}
					m = focusedPortsEntry(addressCopyBackend(users...), 160, 45)
					focusControl(&m, "settings.copyProxyAddress")
					result = m.copyProxyAddress()()
					if action == "selected" {
						m, _ = update(m, result, special(tea.KeyTab))
						if m.network.Focus != network.CopyAccountID(1) {
							t.Fatal("could not select the second account")
						}
						result = m.networkKey(special(tea.KeyEnter))()
					}
				}
				defer m.stopRuntime()
				m = observeAddressCopyStatus(t, m, change)
				// Inspect only the returned command. Never execute a clipboard write.
				var write tea.Cmd
				switch reply := result.(type) {
				case controlCopyMsg:
					write = m.acceptControlCopy(reply)
				case proxyCopyMsg:
					write = m.acceptProxyCopy(reply)
				default:
					t.Fatal("unexpected address lookup")
				}
				wantPicker := action == "picker" && change == "restart"
				wantWrite := action != "picker" && change == "restart"
				if m.busy || (m.network.Open && m.network.Kind == "copyProxy") != wantPicker ||
					(write != nil) != wantWrite || (m.notification.copyNotificationIndex() >= 0) != wantWrite {
					t.Fatal("saved address or picker did not follow the configuration")
				}
			})
		}
	}
}

func TestSettingsCopyDoesNotFollowNavigation(t *testing.T) {
	for _, destination := range []string{"tab", "return"} {
		for _, stage := range []string{"account list", "address"} {
			t.Run(destination+"/"+stage, func(t *testing.T) {
				m := focusedPortsEntry(addressCopyBackend("first", "second"), 160, 45)
				defer m.stopRuntime()
				focusControl(&m, "settings.copyProxyAddress")
				pending := m.copyProxyAddress()().(proxyCopyMsg)
				if stage == "address" {
					m, _ = update(m, pending, special(tea.KeyTab))
					pending = m.networkKey(special(tea.KeyEnter))().(proxyCopyMsg)
				}
				m.layout()
				if destination == "tab" {
					m, _ = clickTarget(t, m, "settings.tab.network")
					if m.settings.Tab.ID() != "settings.tab.network" {
						t.Fatal("settings tab did not change")
					}
				} else {
					m, _ = update(m, key("1"))
					if m.page != "overview" {
						t.Fatal("could not leave settings")
					}
					m, _ = update(m, key("7"))
				}
				focus := m.focus
				m, _ = update(m, pending)
				if m.network.Open {
					m, _ = update(m, special(tea.KeyEnter))
					if m.job == "settings.copyProxyAddress" {
						t.Fatal("Enter on the new view selected an account from a late picker")
					}
					t.Fatal("old account picker appeared on the new view")
				}
				if m.page != "settings" || m.focus != focus || m.busy || m.notification.copyNotificationIndex() >= 0 {
					t.Fatal("departed copy action interrupted the new settings view")
				}
			})
		}
	}
}

func TestProxyAccountPickerClosesOnConfigurationChange(t *testing.T) {
	m := focusedPortsEntry(addressCopyBackend("first", "second"), 160, 45)
	defer m.stopRuntime()
	focusControl(&m, "settings.copyProxyAddress")
	m, _ = update(m, m.copyProxyAddress()())
	findTarget(t, m, network.CopyAccountID(1))
	m = observeAddressCopyStatus(t, m, "reload")
	if m.network.Open || hasAction(m.targets, network.CopyAccountID(1)) || m.notification.copyNotificationIndex() >= 0 {
		t.Fatal("old account choices remained available during the refresh")
	}
}
