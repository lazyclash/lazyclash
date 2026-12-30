package tui

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestIPv6SettingRemainsEditableWithTUN(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{160, 40} {
			t.Run(lang+"/"+strconv.Itoa(width), func(t *testing.T) {
				m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
				defer m.stopRuntime()
				m.locale = i18n.New(lang)
				m.page, m.settings.Tab, m.width, m.height = "settings", settings.Network, width, 45
				m.snapshot.CoreSettings.IPv6 = "off"
				for _, tun := range []bool{false, true, false} {
					m.snapshot.TUN = tun
					m.layout()
					findTarget(t, m, layout.TooltipPrefix+"settings.ipv6")
					if face := settingsPaintedTarget(t, m.screen, m.targets, "settings.ipv6"); !strings.Contains(face, "██░░") {
						t.Fatalf("saved IPv6 switch = %q", face)
					}
				}
			})
		}
	}
}

func TestIPv6SwitchReviewsTUNRestart(t *testing.T) {
	for _, method := range []string{"click", "space", "reload"} {
		t.Run(method, func(t *testing.T) {
			s := settingsTestSnapshot()
			s.Generation, s.TUN, s.TUNActual = "ipv6", true, new(true)
			s.Service.State, s.Service.Active = "active", true
			from, to := "on", "off"
			if method == "space" {
				from, to = to, from
			}
			s.CoreSettings.IPv6 = from
			b := &coreEditBackend{fakeBackend: &fakeBackend{snapshot: s}, restart: method != "reload"}
			m := ready(b.fakeBackend)
			defer m.stopRuntime()
			m.backend = b
			m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settings.Network, network.IPv6ID, 160, 45
			m.layout()
			var cmd tea.Cmd
			if method == "space" {
				m, cmd = update(m, special(tea.KeySpace))
			} else {
				m, cmd = clickTarget(t, m, network.IPv6ID)
			}
			m, _ = update(m, profileJobMessage(t, cmd))
			if !b.restart {
				if m.network.Open || m.snapshot.CoreSettings.IPv6 != to || b.commits != 1 {
					t.Fatal("reload did not finish in a single action")
				}
				return
			}
			if !m.network.Open || m.network.Step != "review" || m.network.Focus != "ports.back" ||
				b.requests != 1 || b.commits != 0 || m.snapshot.CoreSettings.IPv6 != from {
				t.Fatal("the switch did not wait for explicit confirmation")
			}
			if assertCtrlCOnlyWarns(t, m).ctrlQuit.hint != ctrlCDiscardHint {
				t.Fatal("IPv6 restart review did not warn about the pending change")
			}
			if !strings.Contains(ansi.Strip(m.screen), m.tr("dashboard.control."+from)+" → "+m.tr("dashboard.control."+to)) {
				t.Fatal("review does not show the requested change")
			}
			for _, label := range []string{"ports.restart_warning", "settings.ipv6TUN", "ports.apply_restart"} {
				if !strings.Contains(ansi.Strip(m.screen), m.tr(label)) {
					t.Fatalf("missing %q in IPv6 confirmation", label)
				}
			}
			m, _ = update(m, special(tea.KeyEnter))
			if m.network.Step != "edit" || m.network.Core.Enabled != (to == "on") || b.commits != 0 || m.network.Core.Confirmation != nil {
				t.Fatal("default Enter did not preserve the unconfirmed IPv6 draft")
			}
			if method == "space" {
				m, _ = update(m, special(tea.KeyEscape))
				if m.network.Open || b.commits != 0 || m.snapshot.CoreSettings.IPv6 != from || m.focus != network.IPv6ID {
					t.Fatal("cancelling the draft changed the switch")
				}
				return
			}
			m = submitCoreEdit(t, m, "ports.save")
			m = submitCoreEdit(t, m, "ports.apply")
			if m.network.Open || m.focus != network.IPv6ID || b.commits != 1 || m.snapshot.CoreSettings.IPv6 != to {
				t.Fatal("the confirmed IPv6 edit did not save exactly once")
			}
		})
	}
}
