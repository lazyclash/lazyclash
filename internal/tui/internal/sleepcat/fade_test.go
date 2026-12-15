package sleepcat

import (
	"slices"
	"testing"
)

func TestFirstStartExitFadesSceneryBeforeCat(t *testing.T) {
	for _, day := range []bool{false, true} {
		for _, indexed := range []bool{false, true} {
			o := Options{Width: 120, Height: 21, Phase: Awake, Light: day, Indexed: indexed, ExitTo: "#26303d"}
			g, c := o.geometry(), o.palette()
			full := Render(o)
			o.Fade = FadeSteps / 2
			half := Render(o)
			p := canvas(o.Width, 2*o.Height)
			o.sky(p, g, c)
			o.wordmark(p, g, c)
			o.cat(p, g, c)
			if slices.Equal(full, half) || !slices.Equal(half, p.lines()) {
				t.Fatal("only the scenery should fade during the first half of the exit")
			}
			o.Fade = FadeSteps
			o.sky(p, g, c)
			for _, row := range p {
				for _, ink := range row {
					if ink != o.ExitTo {
						t.Fatalf("scenery still visible at exit: %+v", o)
					}
				}
			}
			if !slices.Equal(Render(o), p.lines()) {
				t.Fatalf("foreground still visible at exit: %+v", o)
			}
		}
	}
}

func TestStaggeredZs(t *testing.T) {
	o := Options{Width: 96, Height: 18, Phase: About}
	// The cyan top rows identify all three Zs independently of the lettering.
	tops := func(frame int) []int {
		o.Frame = frame
		p := canvas(o.Width, o.Height*2)
		o.wordmark(p, o.geometry(), o.palette())
		var ys []int
		for y, row := range p {
			if slices.Contains(row, "#43e0ff") {
				ys = append(ys, y)
			}
		}
		return ys
	}
	a, b, c := tops(0), tops(4), tops(8)
	if len(a) != 3 || len(b) != 3 || len(c) != 3 || !slices.Equal(a[:2], b[:2]) ||
		b[2] >= a[2] || c[1] >= b[1] || c[0] != a[0] || !slices.Equal(tops(32), a) {
		t.Fatalf("expected two staggered, rising Zs under a fixed letter: %v %v %v", a, b, c)
	}
	o.Pet = 1
	if !slices.Equal(tops(8), a[:1]) {
		t.Fatal("petting the cat should leave only the large Z")
	}
}
