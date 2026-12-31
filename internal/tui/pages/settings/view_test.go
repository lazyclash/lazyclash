package settings

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestSettingsValuesNotesAndCommandActionsStayOnLeft(t *testing.T) {
	for _, width := range []int{60, 100, 220} {
		o := Options{}
		block := settingsSection(o, width, "Service", []settingsRow{
			{label: "Version", value: "v1.2.3"},
			{label: "Controller API", value: "127.0.0.1:9097"},
			{label: "Ports", note: "HTTP/SOCKS5 port: 7897", actions: []action{{id: "runtime-settings", label: "Edit", enabled: true}}},
		})
		var values []int
		for _, line := range block.Lines {
			plain := ansi.Strip(line)
			for _, value := range []string{"v1.2.3", "127.0.0.1:9097"} {
				if index := strings.Index(plain, value); index >= 0 {
					values = append(values, ansi.StringWidth(plain[:index]))
				}
			}
		}
		if len(values) != 2 || values[0] != values[1] || values[0] != 18 {
			t.Fatalf("width %d moved values away from their label column: %v", width, values)
		}
		if len(block.Targets) != 1 || block.Targets[0].X != values[0] {
			t.Fatalf("width %d did not align the action with values: %+v", width, block.Targets)
		}
		if note := ansi.Strip(block.Lines[block.Targets[0].Y+1]); !strings.HasPrefix(note, "  HTTP/SOCKS5 port: 7897") {
			t.Fatalf("width %d moved the port note away from the left inset: %q", width, note)
		}
		for _, line := range block.Lines {
			if ansi.StringWidth(line) > width {
				t.Fatalf("row exceeded width %d: %q", width, line)
			}
		}
	}
}
