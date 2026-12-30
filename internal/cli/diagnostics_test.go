package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestStatusOmitsAddressesInProfileMetadata(t *testing.T) {
	a, _ := installBackend(t)
	plan, err := a.PrepareInstall(t.Context(), release.Info{Version: "v1.20.0"}, "", false)
	testutil.NoError(t, err)
	_, err = a.InstallCore(t.Context(), plan, download.Config{}, nil)
	testutil.NoError(t, err)
	path := filepath.Join(t.TempDir(), "private-source.yaml")
	testutil.NoError(t, os.WriteFile(path, []byte("rules: ['MATCH,DIRECT']"), 0600))
	draft := app.ProfileDraft{Name: "Feed https://example.org/private-title", Description: "Local ~/private-notes", Address: path}
	first, err := a.ImportProfile(t.Context(), draft)
	testutil.NoError(t, err)
	description := strings.Repeat("A", 200)
	second, err := a.ImportProfile(t.Context(), app.ProfileDraft{Name: "Office / HK", Description: description, Address: path})
	testutil.NoError(t, err)
	local := app.ProfileDraft{Name: "来源：/Users/demo/private-profile.yaml", Description: "Local (~/private-notes)", Address: path}
	third, err := a.ImportProfile(t.Context(), local)
	testutil.NoError(t, err)
	piped := app.ProfileDraft{Name: "来源|/home/demo/private-profile.yaml", Description: "备注｜~/private-notes", Address: path}
	fourth, err := a.ImportProfile(t.Context(), piped)
	testutil.NoError(t, err)
	private := map[string]app.ProfileDraft{first.ID: draft, third.ID: local, fourth.ID: piped}

	for _, args := range [][]string{{}, {"--json"}} {
		cmd := newStatusCommand(func() *app.App { return a })
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		testutil.NoError(t, cmd.ExecuteContext(t.Context()))
		if strings.Contains(out.String(), "private-") || !strings.Contains(out.String(), first.ID) {
			t.Errorf("status %v leaked profile metadata or omitted the active profile ID", args)
		}
		if len(args) != 0 {
			var got app.Snapshot
			testutil.NoError(t, json.Unmarshal(out.Bytes(), &got))
			if got.AppliedName != first.ID || len(got.ProfileDetails) != 4 {
				t.Error("missing applied profile in JSON")
			}
			seen := map[string]bool{}
			for _, info := range got.ProfileDetails {
				seen[info.ID] = true
				if _, ok := private[info.ID]; ok && (info.Name != info.ID || info.NameBase != info.ID || info.Description != "") {
					t.Error("unsafe metadata was exposed by status --json")
				}
				if info.ID == second.ID && (info.Name != "Office / HK" || info.Description != description) {
					t.Error("ordinary metadata was changed")
				}
			}
			if !seen[first.ID] || !seen[second.ID] || !seen[third.ID] || !seen[fourth.ID] {
				t.Error("status --json omitted a profile when masking metadata")
			}
		}
	}
	for id, original := range private {
		saved, err := a.ProfileDetails(t.Context(), id)
		if err != nil || saved.Name != original.Name || saved.Description != original.Description {
			t.Fatal("status changed the editable metadata", err)
		}
	}
}

func TestHumanStatusProxyAuthenticationAndHostPlaceholders(t *testing.T) {
	const auth = "<用户名>:<密码>@"
	for _, tc := range []struct {
		name, bind, skip, wantHost string
		accounts, livePort         int
		liveAuth                   bool
	}{
		{"anonymous", "", "", "127.0.0.1", 0, 0, false},
		{"saved accounts", "", "", auth + "127.0.0.1", 1, 0, false},
		{"saved local exemption", "", "127.0.0.0/8", "127.0.0.1", 1, 0, false},
		{"live local exemption", "", "", "127.0.0.1", 1, 7897, false},
		{"live auth without saved account", "", "", auth + "127.0.0.1", 0, 7897, true},
		{"different live port", "", "", auth + "127.0.0.1", 1, 8080, false},
		{"wildcard with exempt local client", "*", "127.0.0.0/8", auth + "<局域网 IP>", 1, 7897, false},
		{"all IPv4 exempt", "0.0.0.0", "0.0.0.0/0", "<局域网 IPv4>", 1, 0, false},
		{"IPv6 with IPv4 exemptions", "::", "0.0.0.0/0", auth + "[<局域网 IPv6>]", 1, 0, false},
		{"IPv6 loopback exempt", "[::1]", "::1/128", "[::1]", 1, 0, false},
		{"LAN binding is not a source", "192.0.2.1", "192.0.2.1/32", auth + "192.0.2.1", 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := app.Snapshot{Installed: true, TerminalPort: tc.livePort, TerminalAuthRequired: tc.liveAuth}
			s.Service.Active = tc.livePort > 0
			cfg := &s.RuntimeSettings
			cfg.MixedPort, cfg.ProxyUserCount = 7897, tc.accounts
			cfg.AllowLAN, cfg.BindAddress = tc.bind != "", tc.bind
			cfg.LANAllowedIPs, cfg.SkipAuthPrefixes = mihomo.DefaultLANAllowedIPs, tc.skip
			var out bytes.Buffer
			testutil.NoError(t, printStatus(&out, i18n.New(i18n.Chinese), "test", s))
			if want := "代理入口  http://" + tc.wantHost + ":7897\n"; !strings.Contains(out.String(), want) {
				t.Fatalf("missing %q in %s", want, out.String())
			}
		})
	}
}

func TestStatusProxyLineKeepsLANPlaceholderTogether(t *testing.T) {
	const prefix = "代理入口  http://<用户名>:<密码>@"
	const host = "<局域网 IP>:17897"
	const address = "http://<用户名>:<密码>@" + host
	for _, tc := range []struct {
		width int
		want  string
	}{
		{0, prefix + host},
		{50, prefix + host},
		{40, prefix + "\n          " + host},
		{23, "代理入口  http://\n      <用户名>:<密码>@\n      " + host},
		{17, "代理入口  http://\n<用户名>:<密码>@\n" + host},
	} {
		if got := statusProxyLine("代理入口", address, tc.width); got != tc.want {
			t.Errorf("width %d: got %q, want %q", tc.width, got, tc.want)
		}
	}
}

func TestHumanStatusDistinguishesInstalledAndRunningVersions(t *testing.T) {
	s := app.Snapshot{
		Installed: true, Version: "v2", RunningVersion: "v1",
		ControlSocket:   "/run/user/1000/lazyclash/control.sock",
		Capabilities:    app.Capabilities{Backend: service.SystemdBackend, Autostart: app.Capability{Supported: true}, Scope: "system"},
		Service:         service.Status{Active: true, State: "active", EnableState: "enabled"},
		RuntimeSettings: app.RuntimeSettings{MixedPort: 7897}, AppliedName: "office\nprofile",
	}
	var out bytes.Buffer
	testutil.NoError(t, printStatus(&out, i18n.New(i18n.Chinese), "lazyclash-test", s))
	for _, want := range []string{"系统 · lazyclash-test.service", "v2", "运行版本  v1", "http://127.0.0.1:7897", "控制 API  可用", "本地控制套接字  /run/user/1000/lazyclash/control.sock", "officeprofile"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("summary missing %q: %s", want, out.String())
		}
	}
}

func TestHumanStatusUserAutostartRequiresLingerForBoot(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		locale := i18n.New(lang)
		tr := locale.T
		boot := tr("cli.status.autostart") + "  " + tr("dashboard.status.enabled")
		auto := tr("settings.automaticStart") + "  " + tr("dashboard.status.enabled")
		for _, tc := range []struct {
			scope, state  string
			known, linger bool
			want          string
		}{
			{"user", "enabled", true, true, boot},
			{"user", "enabled", true, false, auto + "\n" + tr("cli.status.lingerLogin")},
			{"user", "enabled", false, false, auto + "\n" + tr("cli.status.lingerUnknown")},
			{"user", "disabled", false, false, tr("cli.status.autostart") + "  " + tr("dashboard.status.disabled")},
			{"system", "enabled", false, false, boot},
			{"user", "", false, false, ""},
		} {
			s := app.Snapshot{Installed: true,
				Capabilities: app.Capabilities{Backend: service.SystemdBackend, Scope: tc.scope, Autostart: app.Capability{Supported: true}},
				Service:      service.Status{State: "inactive", EnableState: tc.state, Enabled: tc.state == "enabled", LingerKnown: tc.known, Linger: tc.linger}}
			var out bytes.Buffer
			testutil.NoError(t, printStatus(&out, locale, "test", s))
			_, tail, ok := strings.Cut(out.String(), tr("cli.status.api")+"  "+tr("cli.status.apiIdle")+"\n")
			if !ok || strings.TrimSpace(tail) != tc.want {
				t.Errorf("%s %s %q: expected %q, got %q", lang, tc.scope, tc.state, tc.want, tail)
			}
			for line := range strings.SplitSeq(tail, "\n") {
				if ansi.StringWidth(line) > 40 {
					t.Errorf("autostart text exceeds 40 columns: %q", line)
				}
			}
		}
	}
}

func TestStatusOmitsUnverifiedAutostart(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		locale := i18n.New(lang)
		for _, state := range []string{"enabled", "disabled"} {
			// The fallback inspection saw the unit, but ownership verification failed.
			s := app.Snapshot{Installed: true, ServiceError: "unverified unit",
				Capabilities: app.Capabilities{Backend: service.SystemdBackend, Scope: "user", Autostart: app.Capability{Supported: true}},
				Service:      service.Status{State: "inactive", EnableState: state, Enabled: state == "enabled", LingerKnown: true}}
			var out, doctor bytes.Buffer
			testutil.NoError(t, printStatus(&out, locale, "test", s))
			if strings.Contains(out.String(), locale.T("cli.status.autostart")) || strings.Contains(out.String(), locale.T("settings.automaticStart")) ||
				strings.Count(out.String(), "lazyclash doctor") != 1 {
				t.Errorf("%s %s: unexpected status for an unverified unit: %s", lang, state, out.String())
			}
			if err := diagnose(&doctor, locale, s); err == nil || err.Error() != s.ServiceError {
				t.Errorf("missing ownership error: %v", err)
			}
		}
	}
}

func TestDiagnosisTreatsStoppedCoreAndLingerAsNormal(t *testing.T) {
	s := app.Snapshot{Installed: true, Capabilities: app.Capabilities{Backend: service.SystemdBackend, Autostart: app.Capability{Supported: true}, Scope: "user"},
		Service: service.Status{State: "inactive", LingerKnown: true}, APIError: "Start the service to view proxy groups"}
	var out bytes.Buffer
	testutil.NoError(t, diagnose(&out, i18n.New(i18n.English), s))
	if !strings.Contains(out.String(), "Linger") || !strings.Contains(out.String(), "lazyclash core start") {
		t.Fatalf("missing actionable findings: %s", out.String())
	}
	for _, state := range []string{"failed", "active"} {
		s.Service.State, s.Service.Active = state, state == "active"
		s.APIError = "connection refused"
		if err := diagnose(&out, i18n.New(i18n.English), s); err == nil {
			t.Errorf("doctor accepted %s with an unavailable API", state)
		}
	}
}

func TestBuiltinManagerStatusAndDoctor(t *testing.T) {
	s := app.Snapshot{Installed: true, Capabilities: app.Capabilities{Backend: service.BuiltinBackend, Scope: "user"},
		Service: service.Status{State: "active", Active: true, PID: 81, SupervisorPID: 79}}
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		locale := i18n.New(lang)
		var summary, doctor bytes.Buffer
		testutil.NoError(t, printStatus(&summary, locale, "lazyclash-test", s))
		for _, want := range []string{locale.T("runtime.backend.builtin"), locale.T("cli.status.corePID") + "  81",
			locale.T("cli.status.supervisorPID") + "  79", locale.T("cli.status.autostart") + "  " + locale.T("dashboard.status.unsupported")} {
			if !strings.Contains(summary.String(), want) {
				t.Errorf("status missing %q: %s", want, summary.String())
			}
		}
		testutil.NoError(t, diagnose(&doctor, locale, s))
		if strings.Contains(summary.String(), ".service") || !strings.Contains(doctor.String(), locale.T("runtime.backend.builtin")) ||
			strings.Contains(strings.ToLower(doctor.String()), "linger") || strings.Contains(doctor.String(), "systemd") {
			t.Fatalf("misleading status or diagnosis: %s %s", summary.String(), doctor.String())
		}
		failed := s
		failed.Service.State, failed.Service.Result, failed.Service.ExitCode = "failed", "signal", 9
		err := diagnose(&doctor, locale, failed)
		if err == nil || strings.Contains(locale.Error(err), "systemd") || !strings.Contains(locale.Error(err), "9") {
			t.Fatalf("unhelpful exit diagnostic: %v", err)
		}
	}
}

func TestTUNStatusReportsRoutingScopeAndLostSession(t *testing.T) {
	locale := i18n.New(i18n.English)
	for _, scope := range []string{"user", "system"} {
		s := app.Snapshot{Installed: true, TUN: true, TUNActual: new(true),
			Service:      service.Status{State: "active", Active: true, PID: 70},
			Capabilities: app.Capabilities{Scope: scope, TUNScope: "host"}}
		var summary, doctor bytes.Buffer
		label := "Host TUN"
		if err := printStatus(&summary, locale, "lazyclash-test", s); err != nil || !strings.Contains(summary.String(), label+"  "+locale.T("dashboard.network.on")) {
			t.Fatal("TUN scope missing", summary.String(), err)
		}
		only := locale.T("network.tunConfig.ipv4Only")
		if strings.Contains(summary.String(), only) {
			t.Fatal("dual-stack TUN reported as IPv4 only")
		}
		summary.Reset()
		s.TUNIPv4Only = true
		testutil.NoError(t, printStatus(&summary, locale, "lazyclash-test", s))
		if !strings.Contains(summary.String(), label+"  "+locale.T("dashboard.network.on")+" · "+only) {
			t.Fatal("IPv4-only TUN status missing", summary.String())
		}
		s.TUNActual, s.TUNError = new(false), "missing routing session"
		if err := diagnose(&doctor, locale, s); err == nil || !strings.Contains(err.Error(), s.TUNError) {
			t.Fatal("doctor accepted an unverified TUN", doctor.String(), err)
		}
	}
}

func TestTerminalProxyStatusNextSteps(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		l := i18n.New(lang)
		s := app.Snapshot{Installed: true, TerminalPort: 17891, Service: service.Status{State: "active", Active: true}}
		s.TerminalProxy.ActivationCommand = "source '/home/a b/bash.sh'"
		check := func(state string, want ...string) {
			t.Helper()
			s.TerminalProxy.State = state
			var out bytes.Buffer
			testutil.NoError(t, printStatus(&out, l, "test", s))
			for _, v := range want {
				if !strings.Contains(out.String(), v) {
					t.Errorf("missing %q in %s", v, out.String())
				}
			}
			if state != "pending" && strings.Contains(out.String(), "source '") {
				t.Fatal("stale activation command")
			}
		}
		check("unsupported", l.T("cli.terminal.manual"))
		s.TerminalProxy.CanStartBash = true
		check("unsupported", l.T("dashboard.network.temporary"), l.T("cli.terminal.temporary"))
		s.TerminalProxy.External = true
		check("unsupported", l.T("terminal.state.external"), l.T("cli.terminal.temporary"))
		s.TerminalProxy.External = false
		s.TerminalPortIssue = app.TerminalProbeFailed
		check("unsupported", l.T("network.manualConfig.probeFailed"))
		if status, hint := terminalStatus(l, s); strings.Contains(status, l.T("dashboard.network.temporary")) || hint == l.T("cli.terminal.temporary") {
			t.Fatalf("offered a new session after probe failed: %q %q", status, hint)
		}
		s.TerminalProxy.CanStartBash, s.TerminalPortIssue = false, 0
		check("outdated", l.T("cli.terminal.update"))
		s.TerminalProxy.Pending = true
		check("pending", s.TerminalProxy.ActivationCommand)
		s.TerminalProxy.Pending = false
		s.TerminalProxy.Detail = "read-only variable"
		check("error", "read-only variable", l.T("cli.terminal.settings"))
		check("syncing", l.T("cli.terminal.syncing"))
		s.TerminalBypass.Current = "*"
		check("on", "127.0.0.1:17891", l.T("bypass.all"))
		s.TerminalPort = 0
		s.TerminalPortIssue = app.TerminalProbeFailed
		check("on", l.T("network.manualConfig.probeFailed"))
		s.Service = service.Status{State: "inactive"}
		check("on", l.T("cli.terminal.variables"), l.T("network.manualConfig.stopped"), "lazyclash off", "lazyclash on")
	}
}

func TestStatusSuggestsDoctorOnce(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		s := app.Snapshot{Installed: true, ServiceError: "unavailable"}
		for _, state := range []string{"on", "off", "uninstalled"} {
			s.TerminalProxy.State = state
			var out bytes.Buffer
			testutil.NoError(t, printStatus(&out, i18n.New(lang), "test", s))
			if strings.Count(out.String(), "lazyclash doctor") != 1 {
				t.Fatalf("unexpected diagnostic hints: %s", out.String())
			}
		}
	}
}
