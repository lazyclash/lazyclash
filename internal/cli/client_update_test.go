package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/buildinfo"
	"github.com/nelvko/lazyclash/internal/clientrelease"
)

func TestClientUpgradeCheckNoInstance(t *testing.T) {
	old := buildinfo.Version
	buildinfo.Version = "dev"
	defer func() { buildinfo.Version = old }()
	home := filepath.Join(t.TempDir(), "absent")
	out, stderr, err := localizedInstanceCLI(t, home, "upgrade", "--check")
	var release clientrelease.Result
	if err != nil || stderr != "" || json.Unmarshal([]byte(out), &release) != nil || release.Status != clientrelease.NotComparable || release.CanInstall || release.CurrentVersion != "dev" {
		t.Fatalf("check: %s %s %v", out, stderr, err)
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("check created instance")
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		out, _, err := localizedInstanceCLI(t, home, "--lang", lang, "upgrade", "--help")
		if err != nil || !strings.Contains(out, "Homebrew") || !strings.Contains(out, "npm") || !strings.Contains(out, "--yes") || strings.Contains(out, "Mihomo") {
			t.Fatalf("%s %v", out, err)
		}
	}
}
