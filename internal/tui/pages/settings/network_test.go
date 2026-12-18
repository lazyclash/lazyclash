package settings

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

func TestNetworkCardUsesScopeSpecificTUNLabel(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(language)}
		o.Snapshot.Installed, o.Snapshot.Capabilities.TUN.Supported = true, true
		for _, tc := range []struct{ scope, name string }{
			{"uid", "dashboard.network.virtualNIC"},
			{"host", "dashboard.network.tun"},
		} {
			o.Snapshot.Capabilities.TUNScope = tc.scope
			card := NetworkCard(o, 80)
			line := ansi.Strip(strings.Join(card.Lines, "\n"))
			if !strings.Contains(line, o.Locale.T(tc.name)) || strings.Contains(line, " · ") {
				t.Fatalf("unexpected %s label or summary:\n%s", tc.scope, line)
			}
		}
	}
}

func TestNetworkCardShowsFourStatusLinks(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(lang)}
		tr, s := o.Locale.T, &o.Snapshot
		s.Installed, s.Service.Active = true, true
		s.TerminalProxy = shellintegration.Status{State: "enabling", Desired: true, Shell: "zsh"}
		s.Capabilities.SystemProxy.Supported = true
		s.SystemProxy = app.SystemProxyStatus{State: "on", Desktop: "GNOME", CanDisable: true}
		s.Capabilities.TUN.Supported = true
		s.TUN, s.TUNActual = true, new(true)
		s.TerminalBypass.Custom = "alpha.test,beta.test"
		s.SystemProxy.Bypass.Custom = "office.test"
		s.BypassRules.CommonBypass, s.BypassRules.TerminalBypass, s.BypassRules.SystemBypass = "alpha.test", "beta.test", "office.test"
		s.RuntimeSettings.MixedPort = 17897
		rows := []struct{ id, status string }{
			{"network.terminalDetails", "◌ " + tr("dashboard.network.enabling")},
			{"network.systemDetails", tr("dashboard.network.on")},
			{"network.tunDetails", tr("dashboard.network.on")},
			{"network.bypassDetails", tr("bypass.customCount", 3)},
		}
		for _, width := range []int{16, 24, 36, 80} {
			c := NetworkCard(o, width)
			if len(c.Targets) != len(rows) {
				t.Fatalf("width %d: missing detail links: %+v", width, c.Targets)
			}
			for _, line := range c.Lines {
				if ansi.StringWidth(line) != width {
					t.Fatalf("width %d: network row overflow %q", width, line)
				}
			}
			for i, row := range rows {
				h := c.Targets[i]
				if h.ID != row.id || h.X != 0 || h.W != width || h.H < 1 || h.Y+h.H > len(c.Lines) {
					t.Fatalf("width %d: invalid detail target: %+v", width, h)
				}
				value := ansi.Strip(strings.Join(c.Lines[h.Y:h.Y+h.H], "\n"))
				if !strings.Contains(value, settingsDetailChevron) || strings.Contains(value, "…") {
					t.Fatalf("width %d: clipped status or arrow: %q", width, value)
				}
				if strings.Contains(value, ".test") || strings.Contains(value, "GNOME") || strings.Contains(value, "zsh") {
					t.Fatalf("network details leaked into the summary: %q", value)
				}
				if strings.Contains(value, " · ") || strings.Contains(value, "17897") || (width >= 24 && !strings.HasSuffix(strings.TrimSpace(value), row.status+" "+settingsDetailChevron)) {
					t.Fatalf("width %d: expected only status and arrow in %q", width, value)
				}
				if width == 80 && (h.H != 1 || !strings.HasSuffix(value, settingsDetailChevron+"  ")) {
					t.Fatalf("misaligned detail link %q", value)
				}
			}
		}
	}
}

func TestNetworkCardPrioritizesAuthMismatch(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(lang)}
		s := &o.Snapshot
		s.Installed, s.Service.Active, s.TerminalAuthRequired, s.TerminalPort = true, true, true, 7890
		for _, state := range []string{"off", "waiting", "unsupported"} {
			s.TerminalProxy.State = state
			for _, width := range []int{36, 80} {
				card := NetworkCard(o, width)
				row := ansi.Strip(card.Lines[card.Targets[0].Y])
				if !strings.Contains(row, o.Locale.T("settings.network.authMismatch")) || strings.Contains(row, " · ") {
					t.Fatalf("%s/%s/%d: missing or obscured cause %q", lang, state, width, row)
				}
			}
		}
	}
}

func TestNetworkCardKeepsFailureReasonsOnNarrowScreens(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(lang)}
		s := &o.Snapshot
		s.Installed, s.Service.Active, s.Capabilities.TUN.Supported = true, true, true
		s.TUNError = "route lookup failed"
		for _, tc := range []struct {
			state  string
			port   app.TerminalPortIssue
			reason string
		}{
			{"unsupported", app.TerminalPortDisabled, "settings.network.portDisabled"},
			{"unsupported", app.TerminalBindExcluded, "settings.network.bindExcluded"},
			{"unsupported", app.TerminalAccessDenied, "settings.network.accessDenied"},
			{"unsupported", app.TerminalProbeFailed, "settings.network.probeFailed"},
			{"error", 0, "settings.network.syncUnknown"},
			{"conflict", 0, "settings.network.integrationError"},
		} {
			s.TerminalProxy.State, s.TerminalPortIssue = tc.state, tc.port
			for _, width := range []int{36, 80} {
				card := NetworkCard(o, width)
				for i, key := range map[int]string{0: tc.reason, 2: "settings.network.routesUnknown"} {
					row := ansi.Strip(card.Lines[card.Targets[i].Y])
					if !strings.Contains(row, o.Locale.T(key)) || strings.Contains(row, " · ") {
						t.Fatalf("%s/%d: expected %s without secondary hints in %q", lang, width, key, row)
					}
				}
			}
		}
	}
}

func TestNetworkCardSummarizesOnlyCurrentObservation(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := Options{Locale: i18n.New(lang)}
		tr, s := o.Locale.T, &o.Snapshot
		s.Installed, s.TerminalDefault, s.Service.Active = true, true, true
		s.TerminalPort = 7890
		s.TerminalProxy = shellintegration.Status{State: "off", Shell: "bash"}
		s.SystemProxy = app.SystemProxyStatus{State: "on", Desktop: "StaleDesktop"}
		check := func(expected ...string) {
			t.Helper()
			c := NetworkCard(o, 80)
			for i, key := range expected {
				h := c.Targets[i]
				line := ansi.Strip(c.Lines[h.Y])
				if !strings.HasSuffix(strings.TrimSpace(line), tr(key)+" "+settingsDetailChevron) {
					t.Fatalf("expected only proxy status and arrow in %q", line)
				}
				if strings.Contains(line, "StaleDesktop") {
					t.Fatalf("want %q in %q", tr(key), line)
				}
			}
		}
		s.TerminalBypass.Inherited = "inherited.test"
		check("dashboard.network.off", "dashboard.status.unavailable", "dashboard.status.unavailable", "access.rulesDefault")
		s.Capabilities.SystemProxy.Supported = true
		s.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true}
		check("dashboard.network.off", "dashboard.network.off")
		s.SystemProxy = app.SystemProxyStatus{State: "conflict"}
		check("dashboard.network.off", "system.summary.conflict")
		s.Capabilities.SystemProxy.Supported = false
		s.TerminalDefault = false
		s.TerminalProxy.State = "on"
		check("dashboard.network.on")
		// Undo leaves this shell on. New shells still default to off.
		s.TerminalProxy = shellintegration.Status{State: "enabling", Shell: "bash", Desired: true, Applied: true, RevisionOnly: true}
		check("dashboard.network.on")
		for _, tc := range []struct{ state, key string }{
			{"uninstalled", "notSetUp"}, {"outdated", "outdated"},
			{"customized", "customized"}, {"waiting", "waiting"},
		} {
			s.TerminalProxy = shellintegration.Status{State: tc.state, Shell: "bash"}
			check("settings.network." + tc.key)
		}
		s.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: "dash"}
		check("network.manualConfig.setup")
		s.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: "other"}
		check("network.manualConfig.address")
		s.TerminalProxy = shellintegration.Status{State: "disabling", Shell: "zsh", Applied: true}
		s.Capabilities.TUN.Supported, s.TUN, s.TUNActual = true, true, new(false)
		check("dashboard.network.disabling", "dashboard.status.unavailable", "tun.notApplied")
		s.TUNActual = nil
		s.TerminalProxy.State = "pending"
		check("dashboard.network.pending", "dashboard.status.unavailable", "dashboard.status.unknown")
		o.StateUnavailable = true
		c := NetworkCard(o, 80)
		text := ansi.Strip(strings.Join(c.Lines, "\n"))
		if len(c.Targets) != 0 || strings.Count(text, tr("dashboard.status.unknown")) != 4 || strings.Contains(text, "zsh") {
			t.Fatalf("stale snapshot exposed live network state: %s", text)
		}
	}
}
