package tui

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestChineseTUNSettingsShowScopeWithSharedTitle(t *testing.T) {
	for _, tc := range []struct{ scope, label string }{{"uid", "仅当前用户"}, {"host", "整台主机"}} {
		b := hostTUNBackend()
		b.snapshot.Capabilities.TUNScope = tc.scope
		if tc.scope == "uid" {
			b.snapshot.Capabilities.Scope = "user"
		}
		m := ready(b)
		defer m.stopRuntime()
		m.locale, m.page, m.focus = i18n.New(i18n.Chinese), "settings", "network.tunDetails"
		m.width, m.height = 160, 45
		m.activate(m.focus)
		for _, size := range [][2]int{{160, 45}, {80, 24}, {40, 16}} {
			m.width, m.height = size[0], size[1]
			m.layout()
			text := ansi.Strip(m.screen)
			if !strings.Contains(text, "虚拟网卡设置") || !strings.Contains(text, tc.label) {
				t.Fatalf("%s at %v missing title or scope:\n%s", tc.scope, size, text)
			}
		}
	}
}

func TestNetworkTUNDraftRequiresSaveAndHostConfirmation(t *testing.T) {
	b := hostTUNBackend()
	var changes []bool
	b.tun = func(_ context.Context, enabled bool) error {
		changes = append(changes, enabled)
		b.snapshot.TUN = enabled
		return nil
	}
	m := ready(b)
	defer m.stopRuntime()
	m.width, m.height, m.page, m.focus = 120, 32, "settings", "network.tunDetails"
	open := func() {
		t.Helper()
		m.activate(m.focus)
		m.layout()
		if !strings.Contains(ansi.Strip(m.screen), m.tr("network.tunConfig.hostTitle")) {
			t.Fatal("host TUN settings must name the host scope")
		}
		if !m.ports.open || m.ports.tun.enabled != m.snapshot.TUN {
			t.Fatal("TUN settings did not open with the saved policy")
		}
	}

	open()
	m, _ = click(m, findTarget(t, m, "tun.policy"))
	m, _ = update(m, key("esc"))
	if m.ports.open || m.focus != "network.tunDetails" || len(changes) != 0 {
		t.Fatal("cancelling a TUN edit applied it or lost the originating control")
	}
	open()
	m, _ = click(m, findTarget(t, m, "tun.save"))
	if m.ports.open || m.form != "" || m.busy || len(changes) != 0 {
		t.Fatal("saving the original setting should only dismiss the dialog")
	}
	open()
	m, _ = click(m, findTarget(t, m, "tun.policy"))
	m, _ = click(m, findTarget(t, m, "tun.save"))
	if m.ports.open || m.form != "tun-confirm" || m.tunFocus != "tun.cancel" || m.busy || m.snapshot.TUN {
		t.Fatal("enabling TUN bypassed the confirmation or changed observed state")
	}
	m, _ = update(m, key("esc"))
	if m.focus != "network.tunDetails" || m.form != "" || len(changes) != 0 {
		t.Fatal("cancelling host confirmation applied the policy or lost focus")
	}
	open()
	m, _ = click(m, findTarget(t, m, "tun.policy"))
	m, _ = click(m, findTarget(t, m, "tun.save"))
	m, cmd := click(m, findTarget(t, m, "tun.confirm"))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if len(changes) != 1 || !changes[0] || !m.snapshot.TUN {
		t.Fatal("confirmed host policy was not applied exactly once")
	}
	open()
	m, _ = click(m, findTarget(t, m, "tun.policy"))
	if m.ports.tun.enabled {
		t.Fatal("clicking the enabled policy did not edit the draft")
	}
	m, cmd = click(m, findTarget(t, m, "tun.save"))
	if !m.busy || !m.snapshot.TUN {
		t.Fatal("disabling did not start the asynchronous TUN update")
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.form != "" || m.ports.open || m.focus != "network.tunDetails" || len(changes) != 2 || changes[1] || m.snapshot.TUN {
		t.Fatalf("disabling: form=%q, open=%t, focus=%q, writes=%v, saved=%t", m.form, m.ports.open, m.focus, changes, m.snapshot.TUN)
	}
}

func TestNetworkTUNSaveAfterConcurrentPolicyChange(t *testing.T) {
	for _, edit := range []bool{false, true} {
		m := ready(hostTUNBackend())
		m.openNetworkConfig("tun")
		if edit {
			m.networkTUNActivate("tun.policy")
		}
		m.snapshot.TUN = true
		if cmd := m.networkTUNActivate("tun.save"); cmd != nil || m.busy || m.ports.open || m.form != "" || !m.snapshot.TUN {
			t.Fatalf("saving draft edited=%t after an external change requested a write", edit)
		}
		m.stopRuntime()
	}
}

func TestNetworkTUNShowsObservedStateAndRestrictsEditing(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		t.Run(lang, func(t *testing.T) {
			b := hostTUNBackend()
			m := ready(b)
			defer m.stopRuntime()
			m.locale = i18n.New(lang)
			m.page, m.focus = "settings", "network.tunDetails"
			m.snapshot.TUN, m.snapshot.Service.Active, m.snapshot.Service.State = true, true, "active"
			actual := false
			m.openNetworkConfig("tun")
			for _, observation := range []struct {
				apiError, state string
				actual          *bool
			}{
				{"", "dashboard.control.off", &actual},
				{"failed to read proxies", "dashboard.control.off", &actual},
				{"", "dashboard.status.unknown", nil},
			} {
				m.snapshot.APIError, m.snapshot.TUNActual = observation.apiError, observation.actual
				d, _, _ := m.networkTUNDocument(76)
				plain := ansi.Strip(strings.Join(d.lines, "\n"))
				policy := findTarget(t, Model{targets: d.targets}, "tun.policy")
				row := ansi.Strip(d.lines[policy.Y])
				if !strings.Contains(plain, layout.Pair(m.tr("network.tunConfig.runtime"), m.tr(observation.state), 76)) ||
					!policy.Switch || !strings.Contains(row, m.tr("network.tunConfig.policy")) || !strings.HasSuffix(row, "░░░██") {
					t.Fatalf("form confused the observed and saved states:\n%s", plain)
				}
			}
			m.snapshot.TUNError, m.snapshot.TUNDiagnostic = fs.ErrPermission.Error(), fs.ErrPermission
			d, _, _ := m.networkTUNDocument(96)
			text := ansi.Strip(strings.Join(d.lines, "\n"))
			if !strings.Contains(text, m.tr("network.tunConfig.routeDenied")) ||
				!strings.Contains(text, layout.Pair(m.tr("network.tunConfig.runtime"), m.tr("dashboard.status.unknown"), 96)) {
				t.Fatalf("missing routing reason: %s", text)
			}
			m.snapshot.Capabilities.TUN.Supported = false
			m.snapshot.Capabilities.Scope = "user"
			d, buttons, subtitle := m.networkTUNDocument(76)
			if subtitle != m.tr("tun.user_scope") {
				t.Fatalf("unavailable user TUN has the wrong scope: %s", subtitle)
			}
			if len(d.targets) != 0 || len(buttons) != 1 || buttons[0].ID != "ports.cancel" {
				t.Fatal("ordinary user service exposed TUN configuration controls")
			}
			m.networkTUNActivate("tun.policy")
			if cmd := m.networkTUNActivate("tun.save"); cmd != nil || !m.ports.open || !m.ports.tun.enabled || m.form != "" || m.busy {
				t.Fatal("direct activation bypassed the host-only scope")
			}
		})
	}
}
