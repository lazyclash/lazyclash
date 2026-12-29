package cli

import (
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestSystemDNSRequiresExplicitConfirmation(t *testing.T) {
	cmd := newSystemDNSCommand(nil)
	for _, args := range [][]string{nil, {"on"}, {"enable"}, {"off", "on"}} {
		if ExitCode(cmd.Args(cmd, args)) != 2 {
			t.Fatalf("accepted %v", args)
		}
	}
	if err := cmd.Args(cmd, []string{"off"}); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Flags().Set("yes", "true"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Args(cmd, []string{"on"}); err != nil {
		t.Fatal(err)
	}
}

func TestSystemDNSStatusReportsFallback(t *testing.T) {
	var w strings.Builder
	s := app.Snapshot{Installed: true, SystemDNS: true, SystemDNSError: "resolved conflict"}
	if err := printStatus(&w, i18n.New(i18n.English), "example", s); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.String(), "System DNS policy") || !strings.Contains(w.String(), "resolved conflict") || strings.Contains(w.String(), "Managed by Mihomo") {
		t.Fatal(w.String())
	}
}
