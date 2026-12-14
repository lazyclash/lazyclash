package theme

import (
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func TestRowHoverIsDarkerThanCardAndCanvas(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		for _, light := range []bool{false, true} {
			palette := framePalette{profile: profile, light: light}
			gray := func(token string) uint8 {
				bg := palette.color(lipgloss.Color(token), 48)
				return color.GrayModel.Convert(bg).(color.Gray).Y
			}
			hover, card, canvas := gray(SettingsRowHover), gray(Panel), gray(Background)
			if hover >= card || card >= canvas {
				t.Errorf("%s light=%t: want hover < card < canvas, got %d, %d, %d", profile, light, hover, card, canvas)
			}
		}
	}
}

func TestRenderKeepsEnclosingSurface(t *testing.T) {
	style := lipgloss.NewStyle().Foreground(lipgloss.Color(Foreground)).Background(lipgloss.Color(Panel))
	open, _, _ := strings.Cut(style.Render("x"), "x")
	for _, s := range []string{"", "    ", " 节点 A\n香港 ", "\x1b[1mA\x1b[22m B"} {
		if got, want := Render(s, Foreground, Panel, false), style.Render(s); got != want {
			t.Errorf("plain or partial reset: got %q, want %q", got, want)
		}
	}
	const nested = "\x1b[31m红\x1b[0m\x1b[m 中文\n\x1b[1mA\x1b[m  "
	restored := "\x1b[31m红\x1b[0m" + open + "\x1b[m" + open + " 中文\n\x1b[1mA\x1b[m" + open + "  "
	if got, want := Render(nested, Foreground, Panel, false), style.Render(restored); got != want {
		t.Errorf("nested: got %q, want %q", got, want)
	}
	if got, want := Render(nested, Foreground, Panel, true), Backdrop(ansi.Strip(nested)); got != want {
		t.Errorf("dimmed: got %q, want %q", got, want)
	}
}
