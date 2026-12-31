package tui

import (
	"context"
	"strings"

	"github.com/charmbracelet/x/ansi"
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

func openAddressCopy(t *testing.T, b *fakeBackend, width, height int) Model {
	t.Helper()
	b.getSettings = func(ctx context.Context) (app.RuntimeSettings, error) {
		return b.snapshot.RuntimeSettings, ctx.Err()
	}
	m := portsModel(t, b)
	m.network.Focus, m.network.Reveal = network.CopyAddressID, true
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
	return m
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
					m = openAddressCopy(t, addressCopyBackend(users...), 160, 45)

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

func TestCancelledLookupNeverCopiesOrReopensAccounts(t *testing.T) {
	for _, stage := range []string{"account list", "address"} {
		t.Run(stage, func(t *testing.T) {
			m := openAddressCopy(t, addressCopyBackend("first", "second"), 160, 45)
			defer m.stopRuntime()
			m.network.Mixed.SetValue("1234")
			pending := m.copyProxyAddress()().(proxyCopyMsg)
			if stage == "address" {
				m, _ = update(m, pending, special(tea.KeyTab))
				pending = m.networkKey(special(tea.KeyEnter))().(proxyCopyMsg)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.acceptProxyCopy(pending) != nil || m.busy || m.notification.copyNotificationIndex() >= 0 {
				t.Fatal("cancelled request wrote to the clipboard")
			}
			if !m.network.Open || m.network.Kind != "proxy" || m.network.Mixed.Value() != "1234" {
				t.Fatal("late lookup replaced the port draft")
			}
			m, _ = update(m, special(tea.KeyEscape))
			m, _ = update(m, pending)
			if m.network.Open || m.focus != "runtime-settings" {
				t.Fatal("duplicate response reopened a dialog")
			}
		})
	}
}

func TestProxyAccountPickerClosesOnConfigurationChange(t *testing.T) {
	m := openAddressCopy(t, addressCopyBackend("first", "second"), 160, 45)
	defer m.stopRuntime()

	m, _ = update(m, m.copyProxyAddress()())
	findTarget(t, m, network.CopyAccountID(1))
	m = observeAddressCopyStatus(t, m, "reload")
	if m.network.Kind == "copyProxy" || hasAction(m.targets, network.CopyAccountID(1)) || m.notification.copyNotificationIndex() >= 0 {
		t.Fatal("old account choices remained available during the refresh")
	}
}

func TestPortsShowSavedAddressWithDraftAndLongIPv6(t *testing.T) {
	const host = "[2001:db8:1234:5678:90ab:cdef:1234:5678]"
	for _, users := range [][]string{nil, {"one", "two"}} {
		b := addressCopyBackend(users...)
		saved := &b.snapshot.RuntimeSettings
		saved.AllowLAN, saved.BindAddress = true, host
		m := openAddressCopy(t, b, 120, 32)
		defer m.stopRuntime()
		m.network.Mixed.SetValue("4567")
		for _, width := range []int{26, 40, 65} {
			doc, _, _ := m.networkDocument(width)
			user := ""
			if len(users) != 0 {
				user = m.tr("settings.proxyUserinfo")
			}
			var plain string
			for _, line := range doc.Lines {
				plain += strings.TrimSpace(ansi.Strip(line))
			}
			if !strings.Contains(plain, m.tr("access.savedAddress")) || !strings.Contains(plain, saved.ProxyAddress(user)) ||
				!hasAction(doc.Targets, network.CopyAddressID) {
				t.Fatalf("missing saved endpoint or copy control at %d: %s", width, plain)
			}
		}
		if len(users) == 0 {
			if write := m.copyProxyAddress(); write == nil || write() != tea.SetClipboard(saved.ProxyAddress(""))() {
				t.Fatal("copied a draft endpoint")
			}
		}
	}
}
