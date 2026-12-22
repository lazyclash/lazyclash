package sleepcat

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

var sizes = [][2]int{
	{40, 5}, {40, 6}, {56, 7}, {56, 8}, {64, 14}, {72, 9}, {76, 10}, {80, 13}, {84, 14}, {96, 17}, {100, 18},
	{48, 56}, {214, 11}, {128, 28}, {135, 31}, {214, 40}, {321, 60},
}

func TestSceneFitsCells(t *testing.T) {
	for _, size := range sizes {
		for _, palette := range []theme.Palette{theme.Mariana, theme.Mist} {
			for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
				for _, phase := range []Phase{Idle, Download, Interrupted, Awake, About} {
					o := Options{Width: size[0], Height: size[1], Light: palette == theme.Mist, Indexed: profile == colorprofile.ANSI256, Phase: phase}
					rows := Render(o)
					if len(rows) != o.Height {
						t.Fatalf("%+v has %d rows", o, len(rows))
					}
					content := theme.Adapt(strings.Join(rows, "\n"), profile, palette)
					if !strings.Contains(content, "▀") || strings.Contains(ansi.Strip(content), "?") != (phase == Interrupted) {
						t.Fatalf("missing artwork or incorrect interruption marker for %+v", o)
					}
					for i, row := range strings.Split(content, "\n") {
						if w := ansi.StringWidth(row); w != o.Width {
							t.Fatalf("%+v row %d width %d", o, i, w)
						}
					}
				}
			}
		}
	}
}

func TestRegions(t *testing.T) {
	for w := 40; w <= 360; w++ {
		for h := 5; h <= 80; h++ {
			for _, o := range []Options{{Phase: Idle}, {Phase: Download}, {Phase: About}, {Phase: About, ViceCity: true}} {
				o.Width, o.Height = w, h
				cat, sky := Regions(o)
				chart, _ := Chart(o)
				if layout.Overlap(cat, sky) || layout.Overlap(cat, chart) || layout.Overlap(sky, chart) {
					t.Fatalf("overlap for %+v", o)
				}
				for _, r := range []layout.Region{cat, sky} {
					if visible, ok := layout.Clip(r, 0, 0, w, h); !ok || visible != r {
						t.Fatalf("off-screen target for %+v: %+v", o, r)
					}
				}
				if (chart.W > 0) != (o.Phase == Download) {
					t.Fatalf("unexpected chart for %+v", o)
				}
				z := o.geometry().zoom
				if cat.W > 40*z || cat.W < 14*z || cat.W%(2*z) != 0 {
					t.Fatalf("cat is outside stencil size for %+v", o)
				}
			}
		}
	}
}

func TestGTAVICoastOnlyOnAbout(t *testing.T) {
	for _, phase := range []Phase{Idle, Download, Verify, Geo, Interrupted, Installed, Awake, About} {
		o := Options{Width: 150, Height: 29, Phase: phase}
		sky, water := Render(o), Lake(o, 7)
		o.ViceCity = true
		if slices.Equal(sky, Render(o)) == (phase == About) || slices.Equal(water, Lake(o, 7)) == (phase == About) {
			t.Fatalf("unexpected sunset or reflection for phase %d", phase)
		}
	}
}

func TestGTAVISunsetReversesWithItsReflection(t *testing.T) {
	for _, size := range [][2]int{{40, 5}, {56, 13}, {80, 17}, {96, 26}, {150, 29}, {240, 40}} {
		o := Options{Width: size[0], Height: size[1], Phase: About, ViceCity: true}
		for step := 1; step <= 9; step++ {
			o.Light, o.Transition = true, step
			sky, water := Render(o), Lake(o, 5)
			o.Light, o.Transition = false, Reverse(step)
			if !slices.Equal(sky, Render(o)) || !slices.Equal(water, Lake(o, 5)) {
				t.Fatalf("sky or reflection jumped when reversing at %+v", o)
			}
		}
	}
}

func TestLargeSpritesRepeatEverySourcePixelOnBothAxes(t *testing.T) {
	// Use an even width for the 40-pixel cat and an odd one for the
	// 57-pixel logo so that centering introduces no half-pixel offsets.
	for _, part := range []struct {
		name  string
		width int
		draw  func(Options, pixels, geometry, scenery)
	}{
		{"cat", 96, Options.cat},
		{"wordmark", 95, Options.wordmark},
	} {
		for _, phase := range []Phase{Idle, Verify, Geo, Awake} {
			o := Options{Width: part.width, Height: 18, Phase: phase, Frame: 4}
			source := canvas(o.Width, 2*o.Height)
			part.draw(o, source, o.geometry(), o.palette())
			for _, scale := range []int{2, 3, 4} {
				big := o
				big.Width *= scale
				big.Height *= scale
				dst := canvas(big.Width, 2*big.Height)
				part.draw(big, dst, big.geometry(), big.palette())
				for y, row := range dst {
					for x, got := range row {
						if want := source[y/scale][x/scale]; got != want {
							t.Fatalf("%s at %dx (%+v): pixel %d,%d = %q, want %q", part.name, scale, big, x, y, got, want)
						}
					}
				}
			}
		}
	}
}

func TestWordmarkClearsTheEarsAndSkyControl(t *testing.T) {
	// Include both sides of lettering and scale changes, with the Zs at
	// both ends of their drift. Check individual pixels, not bounding boxes.
	for _, size := range [][2]int{
		{46, 24}, {64, 14}, {72, 16}, {78, 16}, {80, 13}, {80, 17}, {85, 18}, {95, 18}, {128, 30}, {128, 31},
		{135, 31}, {168, 33}, {168, 36}, {168, 37}, {214, 40}, {214, 49}, {215, 11}, {320, 75},
	} {
		for _, frame := range []int{0, 4, 8, 15, 18, 20} {
			// At frames 18 and 20, both the left ear and the Zs move.
			o := Options{Width: size[0], Height: size[1], Light: true, Phase: Verify, Frame: frame}
			g, c := o.geometry(), o.palette()
			logo := canvas(o.Width, 2*o.Height)
			objects := canvas(o.Width, 2*o.Height)
			o.wordmark(logo, g, c)
			o.orb(objects, g, c)
			o.cat(objects, g, c)
			for y, row := range logo {
				for x, pixel := range row {
					if pixel != "" && objects[y][x] != "" {
						t.Fatalf("wordmark collision at %d,%d in %+v", x, y, o)
					}
				}
			}
		}
	}
}

func TestChartIsUnobstructed(t *testing.T) {
	for _, size := range sizes {
		for transition := 0; transition <= 9; transition++ {
			o := Options{Width: size[0], Height: size[1], Phase: Download, Light: true, Transition: transition, Frame: 15}
			g, c := o.geometry(), o.palette()
			p := canvas(o.Width, o.Height*2)
			o.sky(p, g, c)
			o.wordmark(p, g, c)
			o.cat(p, g, c)
			rect, bg := Chart(o)
			if len(bg) != rect.H || rect.W < 1 || rect.H < 1 {
				t.Fatalf("invalid chart or backgrounds %+v", o)
			}
			for y, color := range bg {
				for x := rect.X; x < rect.X+rect.W; x++ {
					row := 2 * (rect.Y + y)
					if p[row][x] != color || p[row+1][x] != color {
						t.Fatalf("%+v decoration covers chart at (%d,%d)", o, x, row/2)
					}
				}
			}
		}
	}
}

func TestCatOnlyOpensEyesOnFirstStart(t *testing.T) {
	for _, size := range sizes {
		for _, phase := range []Phase{Idle, Download, Verify, Geo, Interrupted, Installed, Awake, About} {
			for _, pet := range []int{0, 4} {
				o := Options{Width: size[0], Height: size[1], Phase: phase, Pet: pet, Frame: 4}
				g := o.geometry()
				p := canvas(o.Width, o.Height*2)
				o.cat(p, g, o.palette())
				// Open eyes have vertical highlights, closed eyelids are two shallow arcs.
				open := 0
				for y := g.y; y < g.y+g.size/2-g.zoom; y += g.zoom {
					for x := g.x; x < g.x+g.size; x += g.zoom {
						if p[y][x] == eye && p[y+g.zoom][x] == eye {
							open++
						}
					}
				}
				if (open >= 2) != (phase == Awake) {
					t.Fatalf("unexpected open eye highlights %d for %+v", open, o)
				}
			}
		}
	}
}

func TestStarsPulseIndependentlyAndFadeAtDawn(t *testing.T) {
	o := Options{Width: 80, Height: 16, Phase: About}
	// These two stars in the compact sky used to blink in discrete steps.
	var a, b []int
	for o.Frame = 0; o.Frame < 64; o.Frame++ {
		a = append(a, o.starlight(7, 9))
		b = append(b, o.starlight(19, 17))
	}
	if slices.Equal(a, b) {
		t.Fatal("stars pulsed in lockstep")
	}
	for _, levels := range [][]int{a, b} {
		if slices.Min(levels) <= 0 || slices.Max(levels)-slices.Min(levels) < 4 {
			t.Fatalf("expected visible variation without blinking out: %v", levels)
		}
		for i := 1; i < len(levels); i++ {
			if abs(levels[i]-levels[i-1]) > 1 {
				t.Fatalf("abrupt brightness change: %v", levels)
			}
		}
	}
	o.Light = true
	prev := o.starlight(7, 9) // Noon.
	for o.Transition = 5; o.Transition >= 3; o.Transition-- {
		now := o.starlight(7, 9)
		if now <= prev {
			t.Fatalf("star failed to brighten at dusk step %d", o.Transition)
		}
		prev = now
	}
}

func TestOrbEasesSymmetricallyBehindTheRidge(t *testing.T) {
	o := Options{Width: 120, Height: 21, Phase: About}
	g := o.geometry()
	prev, speed := g.sunY, 0
	for step := 1; step <= 5; step++ {
		o.Transition, o.Light = step, true
		y := o.orbY(g)
		o.Light = false
		if y != o.orbY(g) || y-prev <= speed {
			t.Fatalf("expected mirrored, accelerating descent at step %d: %d to %d", step, prev, y)
		}
		prev, speed = y, y-prev
	}
	if prev != 2*o.Height {
		t.Fatal("disc did not disappear behind the ridge")
	}
}

func TestDaylightReversesAtTheSameFrame(t *testing.T) {
	o := Options{Width: 96, Height: 17}
	previous := Render(o)
	for i := 1; i <= 9; i++ {
		o.Transition, o.Light = i, true
		frame := Render(o)
		lake := Lake(o, 5)
		o.Transition, o.Light = 10-i, false
		if slices.Equal(frame, previous) || !slices.Equal(frame, Render(o)) || !slices.Equal(lake, Lake(o, 5)) {
			t.Fatalf("transition is not reversible at %d", i)
		}
		previous = frame
	}
}

func TestAboutCabinFitsBesideTheCat(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		visible       bool
	}{
		{60, 15, false}, {80, 17, false}, {95, 18, false}, {96, 18, true},
		{120, 21, true}, {160, 31, true}, {239, 43, true},
	} {
		o := Options{Width: tc.width, Height: tc.height, Phase: About}
		g := o.geometry()
		for _, window := range []string{"#ffcd78", "#457d94"} {
			p := canvas(o.Width, 2*o.Height)
			o.sky(p, g, o.palette())
			visible := false
			for _, row := range p {
				if slices.Contains(row[g.x+g.size:], window) {
					visible = true
					break
				}
			}
			if visible != tc.visible {
				t.Fatalf("cabin visible = %t at %+v", visible, o)
			}
			o.Light = true
		}
	}
}

func TestSleepingFaceAndPetHeart(t *testing.T) {
	for _, size := range [][2]int{{56, 14}, {60, 15}, {64, 13}, {80, 13}, {64, 14}, {80, 18}, {96, 18}, {120, 26}, {128, 28}, {160, 39}, {196, 48}} {
		o := Options{Width: size[0], Height: size[1], Phase: About}
		g, c := o.geometry(), o.palette()
		for _, frame := range []int{0, 14, 36, 57} {
			o.Frame = frame
			art := canvas(o.Width, o.Height*2)
			o.sky(art, g, c)
			o.wordmark(art, g, c)
			o.cat(art, g, c)
			base := canvas(o.Width, o.Height*2)
			resting := o
			resting.Phase, resting.Frame = Idle, 0
			resting.cat(base, g, c)
			for y, row := range base {
				for x, v := range row {
					if (v == eye) != (art[y][x] == eye) || art[y][x] == heartColor {
						t.Fatalf("unexpected face or heart at %d,%d in %+v", x, y, o)
					}
				}
			}
		}
		for _, phase := range []Phase{Idle, About} {
			o.Phase = phase
			g := o.geometry()
			if !g.stack {
				continue
			}
			for o.Pet = 1; o.Pet <= 8; o.Pet++ {
				art := canvas(o.Width, o.Height*2)
				o.sky(art, g, c)
				o.wordmark(art, g, c)
				o.cat(art, g, c)
				hearts := 0
				for _, row := range art {
					for _, v := range row {
						if v == heartColor {
							hearts++
						}
					}
				}
				if hearts != 11*g.zoom*g.zoom {
					t.Fatalf("clipped pet heart at %+v (%d pixels)", o, hearts)
				}
			}
		}
	}
}

func TestCatMotion(t *testing.T) {
	o := Options{Width: 96, Height: 18}
	// Compare the cat in isolation so that sky animation can't hide a
	// frozen or missing gesture.
	draw := func() []string {
		p := canvas(o.Width, o.Height*2)
		o.cat(p, o.geometry(), o.palette())
		return slices.Concat(p...)
	}
	idle := draw()
	o.Phase = Geo
	geo := draw()
	if slices.Equal(idle, geo) {
		t.Fatal("cat should change sleeping position when loading Geo data")
	}
	// The tail can curl, but the sleeping face must stay above the paws.
	g := o.geometry()
	for y := range o.Height * 2 {
		start := y * o.Width
		end := start + g.x + g.size*3/4 - 1 // Allow one pixel for the tail outline.
		if !slices.Equal(idle[start:end], geo[start:end]) {
			t.Fatalf("GeoData moved the cat outside the tail at row %d", y)
		}
	}
	for phase, frame := range map[Phase]int{Idle: 12, Download: 16, Verify: 2, Installed: 4, Awake: 5, Interrupted: 24} {
		o.Phase, o.Frame = phase, 0
		first := draw()
		o.Frame = frame
		if slices.Equal(first, draw()) != (phase == Interrupted) {
			t.Fatalf("unexpected motion for %+v", o)
		}
	}
}

func BenchmarkRender(b *testing.B) {
	for _, o := range []Options{{Width: 96, Height: 17}, {Width: 214, Height: 40}} {
		b.Run(fmt.Sprintf("%dx%d", o.Width, o.Height), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Render(o)
				o.Frame++
			}
		})
	}
}

func TestGTAVIPetHeartClearsWordmarkAndCat(t *testing.T) {
	for _, size := range [][2]int{{56, 14}, {64, 13}, {80, 17}, {120, 21}, {150, 29}, {240, 40}} {
		o := Options{Width: size[0], Height: size[1], Phase: About, ViceCity: true}
		g, c := o.geometry(), o.palette()
		for o.Pet = 1; o.Pet <= 8; o.Pet++ {
			heart, art := canvas(o.Width, 2*o.Height), canvas(o.Width, 2*o.Height)
			o.heart(heart, g)
			o.sky(art, g, c)
			o.wordmark(art, g, c)
			o.cat(art, g, c)
			visible := 0
			for y, row := range heart {
				for x, ink := range row {
					if ink != "" && art[y][x] == ink {
						visible++
					}
				}
			}
			// Eleven pink/gold pixels and twelve in the outline.
			if visible != 23*g.zoom*g.zoom {
				t.Fatalf("clipped pet heart at %+v (%d pixels)", o, visible)
			}
		}
	}
}
