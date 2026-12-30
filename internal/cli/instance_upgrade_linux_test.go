package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstanceUpgradeForegroundCommandsAndPipedConfirmation(t *testing.T) {
	home := t.TempDir()
	base := filepath.Join(home, "installation")
	if err := os.Mkdir(base, 0700); err != nil {
		t.Fatal(err)
	}
	// The record is parseable by the manager selector but contains a
	// conflicting grant. Even a piped yes must never permit its replacement.
	const raw = `{"id":"0123456789abcdef01234567","tun_key":"0123456789abcdef012345670123456789abcdef01234567","backend":"builtin","network_admin":true}`
	path := filepath.Join(base, "instance.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args   []string
		manage bool
	}{
		{[]string{"--version"}, false}, {[]string{"--help"}, false}, {[]string{"about"}, false},
		{[]string{"status", "--json"}, true}, {[]string{"doctor"}, true}, {[]string{"core", "uninstall", "--yes"}, true},
	} {
		cmd := newCommand(home, "lazyclash-test", append([]string{"--lang", "en"}, tc.args...))
		in := strings.NewReader("yes\n")
		var out, stderr bytes.Buffer
		cmd.SetIn(in)
		cmd.SetOut(&out)
		cmd.SetErr(&stderr)
		if upgradeConfirmation(cmd) != nil {
			t.Fatal("piped input was considered a confirmation terminal")
		}
		err := cmd.Execute()
		if tc.manage {
			if err == nil || !strings.Contains(err.Error(), "Cannot verify the previous installation") || out.Len() != 0 {
				t.Fatalf("%v did not reject the unverified installation: %v", tc.args, err)
			}
		} else if err != nil || out.Len() == 0 {
			t.Fatalf("%v unexpectedly initialized the installation: %v", tc.args, err)
		}
		if in.Len() != 4 || strings.Contains(stderr.String(), "0123456789abcdef") {
			t.Fatal("consumed input or exposed installation data")
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != raw {
			t.Fatal("modified an unverified installation")
		}
	}
}
