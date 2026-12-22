package sleepcat

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestWaveSpeedIncreasesWithDepth(t *testing.T) {
	// Compare scanlines of the same parity over ten seconds at 8 fps.
	far, middle, near := waveFrame(80, 0, 20), waveFrame(80, 10, 20), waveFrame(80, 18, 20)
	if !(far < middle && middle < near) {
		t.Fatalf("wave steps from shore to foreground: %d, %d, %d", far, middle, near)
	}
	for y := range 20 {
		previous := waveFrame(0, y, 20)
		for frame := 1; frame <= 80; frame++ {
			next := waveFrame(frame, y, 20)
			if next < previous || next > previous+1 {
				t.Fatalf("wave jumped at row %d, frame %d: %d to %d", y, frame, previous, next)
			}
			previous = next
		}
	}
}

func TestLakeFitsPanel(t *testing.T) {
	for _, size := range [][3]int{{40, 5, 1}, {60, 7, 13}, {80, 12, 12}, {120, 21, 11}, {239, 43, 11}, {440, 87, 11}} {
		for _, palette := range []theme.Palette{theme.Mariana, theme.Mist} {
			for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
				o := Options{Width: size[0], Height: size[1], Light: palette == theme.Mist, Indexed: profile == colorprofile.ANSI256}
				rows := Lake(o, size[2])
				if len(rows) != size[2] || !slices.Equal(rows, Lake(o, size[2])) {
					t.Fatalf("incorrect panel height or unstable frame for %+v", o)
				}
				screen := theme.Adapt(strings.Join(rows, "\n"), profile, palette)
				for _, row := range strings.Split(screen, "\n") {
					if ansi.StringWidth(row) != o.Width || strings.Trim(ansi.Strip(row), " ▀") != "" {
						t.Fatalf("unexpected lake row for %+v", o)
					}
				}
				o.Frame++
				if screen == theme.Adapt(strings.Join(Lake(o, size[2]), "\n"), profile, palette) {
					t.Fatalf("water did not move for %+v", o)
				}
			}
		}
	}
	if Lake(Options{}, 10) != nil || Lake(Options{Width: 120, Height: 21}, 0) != nil {
		t.Fatal("lake drawn with no room")
	}
}

func TestLakeReflectsOnlySilhouettesAndLight(t *testing.T) {
	for _, day := range []bool{false, true} {
		for _, indexed := range []bool{false, true} {
			o := Options{Width: 239, Height: 43, Light: day, Indexed: indexed}
			g, c := o.geometry(), o.lakeColors()
			water := canvas(o.Width, 22)
			o.lake(water)
			if water[0][g.sunX] != c.shine || !slices.Contains(water[0][g.x:g.x+g.size], c.shadow) {
				t.Fatalf("reflections detached from the sun or cat for %+v", o)
			}
			p := slices.Concat(water...)
			if !slices.Contains(p, c.ridge) || !slices.Contains(p, c.peak) || slices.Contains(p, eye) {
				t.Fatalf("missing mountains or visible eyes for %+v", o)
			}
		}
	}
}

func TestLakeLightsFollowTheScene(t *testing.T) {
	for _, tc := range []struct {
		phase       Phase
		daylight    int
		window, sky bool
	}{
		{About, 0, true, true},
		{Idle, 0, false, true},
		{About, 5, false, false},
		{About, 10, false, true},
	} {
		o := Options{Width: 120, Height: 21, Phase: tc.phase, Light: tc.daylight != 0, Transition: tc.daylight % 10}
		g := o.geometry()
		water := canvas(o.Width, 10)
		o.lake(water)
		// The window sits to the left of the moon's path at this size.
		shine := o.lakeColors().shine
		if slices.Contains(water[0][:g.sunX-g.radius], shine) != tc.window ||
			(water[0][g.sunX] == shine) != tc.sky {
			t.Fatalf("unexpected light on the lake: %+v", tc)
		}
	}
}

func TestGTAVILakeReflectsNeonAtDusk(t *testing.T) {
	o := Options{Width: 150, Height: 29, Phase: About, ViceCity: true}
	water := canvas(o.Width, 14)
	o.lake(water)
	g, c := o.geometry(), o.lakeColors()
	// Both hotels face the water. The central shadow, pink towers and
	// warm reflection under the sun should survive the cool highlights.
	if !slices.Contains(water[2][:g.x], "#56e4ed") ||
		!slices.Contains(water[3][g.x+g.size:], "#56e4ed") {
		t.Fatal("hotel lights missing from the reflected skyline")
	}
	dusk := slices.Concat(water...)
	for _, ink := range []string{"#438cb1", c.shadow, c.peak, c.shine} {
		if !slices.Contains(dusk, ink) {
			t.Fatalf("missing reflected light %s", ink)
		}
	}
	o.Light = true
	o.lake(water)
	day := slices.Concat(water...)
	if slices.Contains(day, "#56e4ed") || slices.Contains(day, "#438cb1") {
		t.Fatal("neon reflections remained in daylight")
	}
}
