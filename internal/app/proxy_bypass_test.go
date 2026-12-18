package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

func TestSaveBypassRulesWithoutDesktop(t *testing.T) {
	a, svc := installedApp(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	ctx := t.Context()
	_, before, _ := a.load()
	empty := localproxy.BypassRules{}
	draft := localproxy.BypassRules{CommonBypass: "*.corp.test, Shared.test", TerminalBypass: " BUILD.test,\nbuild.test", SystemBypass: localproxy.PrivateNetworks}
	if err := a.SaveBypassRules(ctx, empty, draft); err != nil {
		t.Fatal(err)
	}
	_, after, _ := a.load()
	if before != after || len(svc.actions) != 0 {
		t.Fatal("bypass commit touched the runtime")
	}
	saved := localproxy.BypassRules{CommonBypass: "*.corp.test,shared.test", TerminalBypass: "build.test", SystemBypass: localproxy.PrivateNetworks}
	if err := a.SaveBypassRules(ctx, empty, localproxy.BypassRules{TerminalBypass: "stale.test"}); err == nil {
		t.Fatal("stale draft overwrote a newer rule set")
	}
	if err := a.SaveBypassRules(ctx, saved, localproxy.BypassRules{CommonBypass: "changed.test", SystemBypass: "https://user:secret@host"}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unsafe validation %v", err)
	}
	s, err := a.Snapshot(ctx)
	if err != nil || s.BypassRules != saved || s.TerminalBypass.Custom != ".corp.test,shared.test,build.test" || s.SystemProxy.Bypass.Custom != "*.corp.test,shared.test,"+localproxy.PrivateNetworks {
		t.Fatalf("incorrect snapshot %+v, %q %q, %v", s.BypassRules, s.TerminalBypass.Custom, s.SystemProxy.Bypass.Custom, err)
	}
	if data, err := json.Marshal(s); err != nil || strings.Contains(string(data), "corp.test") {
		t.Fatal("rules leaked to status")
	}
	if err := a.SaveBypassRules(ctx, saved, empty); err != nil {
		t.Fatal(err)
	}
	if p, err := a.ReadPreferences(ctx); err != nil || p.BypassRules != empty {
		t.Fatal("clearing rules failed", err)
	}
}

func TestBypassPreviewSeparatesShellOriginalFromManagedValues(t *testing.T) {
	t.Setenv("LAZYCLASH_SHELL_BYPASS_BASE", "fixture|base.test,https://user:private@example.org")
	t.Setenv("no_proxy", "base.test,old.test")
	t.Setenv("NO_PROXY", "outside.test")
	p := terminalBypassPreview("old.test", shellintegration.Status{SessionID: "fixture", Loaded: true})
	if p.Inherited != "base.test" || !p.Hidden || p.Current != "base.test,old.test,outside.test" ||
		p.Effective(localproxy.TerminalBypass, "new.test") != "base.test,localhost,127.0.0.1,::1,new.test" {
		t.Fatalf("incorrect preview %+v", p)
	}
	s := Snapshot{TerminalBypass: p, SystemProxy: SystemProxyStatus{Bypass: p}}
	data, err := json.Marshal(s)
	if err != nil || strings.Contains(string(data), "base.test") || strings.Contains(string(data), "private") {
		t.Fatal("preview escaped into machine status")
	}
}

func TestSystemBypassAppliedRequiresMatchingReadback(t *testing.T) {
	preview := BypassPreview{Custom: "office.test", Inherited: "work.test"}
	preview.Current = preview.Effective(localproxy.SystemBypass, preview.Custom)
	s := SystemProxyStatus{State: "on", Bypass: preview}
	if !s.BypassApplied() {
		t.Fatal("matching desktop configuration was not confirmed")
	}
	for _, mutate := range []func(*SystemProxyStatus){
		func(s *SystemProxyStatus) { s.State = "off" },
		func(s *SystemProxyStatus) { s.Bypass.Hidden = true },
		func(s *SystemProxyStatus) { s.Bypass.Reversed = true },
		func(s *SystemProxyStatus) { s.Bypass.Custom = "changed.test" },
	} {
		current := s
		mutate(&current)
		if current.BypassApplied() {
			t.Fatalf("unconfirmed readback presented as applied: %+v", current)
		}
	}
}
