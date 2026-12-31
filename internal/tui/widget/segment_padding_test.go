package widget

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func paddingSegments(d *Decorations, graphics bool) Segmented {
	s := Segmented{
		Shape: Shape{Capsule: true}, Surface: theme.Panel,
		Items:    []Segment{{ID: "a", Label: "规则"}, {ID: "b", Label: "全局"}, {ID: "c", Label: "直连"}},
		Selected: "b", Hovered: "c", Focused: "a",
	}
	if graphics {
		s.Shape.Decorations = d
	} else {
		s.Shape.SegmentPadding = d
	}
	return s
}

func TestSegmentPaddingTextUsesSpareCells(t *testing.T) {
	d := new(Decorations)
	s := paddingSegments(d, false)
	s.Items[0].Count = "19"
	s.Selected, s.Focused = "a", "a"
	block, counted := s.LayoutWithCount(42)
	s.Shape.SegmentPadding = nil
	compact := s.Layout(42)
	if !counted || len(block.Lines) != 1 || !slices.Equal(block.Targets, compact.Targets) {
		t.Fatal("padding changed count, height or hit regions")
	}
	w := ansi.StringWidth(block.Lines[0])
	blank := theme.Render("前 "+strings.Repeat(" ", w)+" 后", theme.Foreground, s.Surface, false)
	face := "前 " + block.Lines[0] + " 后"
	clean, painted := d.Resolve(blank + "\n" + face + "\n" + blank)
	if strings.ContainsAny(clean, "▄▀") || strings.Contains(clean, drawMark) || len(painted.Faces) != 0 {
		t.Fatal("text padding leaked a half block, layout mark or image")
	}
	lines := strings.Split(ansi.Strip(clean), "\n")
	for _, line := range lines {
		if ansi.StringWidth(line) != w+6 || !strings.HasPrefix(line, "前 ") || !strings.HasSuffix(line, " 后") {
			t.Fatalf("overwrote adjacent cells: %q", line)
		}
	}
	if !strings.Contains(lines[1], "\ue0b6\ue0b6规则 19\ue0b4 ") || !strings.HasSuffix(lines[1], "\ue0b4\ue0b4 后") {
		t.Fatalf("expected centered selection and hover inside the outer rail: %q", lines[1])
	}
	cells := uv.NewScreenBuffer(w+6, 3)
	uv.NewStyledString(clean).Draw(cells, cells.Bounds())
	track := rgba64(lipgloss.Color(theme.Raised))
	for y, glyph := range map[int]string{0: "▁", 2: "▔"} {
		for x := 4; x < 3+w-1; x++ {
			c := cells.CellAt(x, y)
			if c.Content != glyph || rgba64(c.Style.Bg) != rgba64(lipgloss.Color(s.Surface)) {
				t.Fatalf("broken track at (%d,%d): %+v", x, y, c)
			}
		}
	}
	for _, x := range []int{4, 3 + block.Targets[0].W - 2} {
		c := cells.CellAt(x, 1)
		if rgba64(c.Style.Bg) != track || rgba64(c.Style.Fg) != rgba64(lipgloss.Color(theme.PrimaryButtonBackground)) {
			t.Fatalf("selected cap at x=%d does not sit on the track: %+v", x, c)
		}
	}
}

func TestSegmentTextRimBlendsOnlyAtOuterEnds(t *testing.T) {
	for _, surface := range []string{theme.Panel, theme.Background, theme.ModalBackground} {
		for _, disabled := range []bool{false, true} {
			d := new(Decorations)
			s := paddingSegments(d, false)
			s.Size, s.Surface, s.Disabled = SegmentedComfortable, surface, disabled
			s.Selected = "a"
			gap := theme.Render(strings.Repeat(" ", 36), theme.Foreground, surface, false)
			clean, _ := d.Resolve(gap + "\n" + s.Layout(36).Lines[0] + "\n" + gap)
			for _, light := range []bool{false, true} {
				for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
					checkSegmentRim(t, s, clean, profile, light)
				}
			}
		}
	}
}

func checkSegmentRim(t *testing.T, s Segmented, screen string, profile colorprofile.Profile, light bool) {
	t.Helper()
	cells := uv.NewScreenBuffer(36, 3)
	uv.NewStyledString(theme.Adapt(screen, profile, light)).Draw(cells, cells.Bounds())
	bg := func(token string) color.RGBA64 {
		return rgba64(theme.BackgroundForProfile(lipgloss.Color(token), profile, light))
	}
	parent, track := bg(s.Surface), bg(theme.FilledFieldSurface(false, s.Disabled))
	between := func(a, b, c uint16) bool {
		return min(a, c) <= b && b <= max(a, c)
	}
	prev := parent
	for x := 1; x < 18; x++ {
		ink := rgba64(cells.CellAt(x, 0).Style.Fg)
		for _, col := range []int{x, 35 - x} {
			for _, y := range []int{0, 2} {
				cell := cells.CellAt(col, y)
				if rgba64(cell.Style.Fg) != ink || rgba64(cell.Style.Bg) != parent {
					t.Fatalf("asymmetric rim at (%d,%d): %+v", col, y, cell)
				}
			}
		}
		if x >= 4 && ink != track {
			t.Fatalf("rim interrupted at %d: %v, want %v", x, ink, track)
		}
		if !between(prev.R, ink.R, track.R) || !between(prev.G, ink.G, track.G) || !between(prev.B, ink.B, track.B) ||
			x < 4 && profile == colorprofile.TrueColor && parent != track && (ink == prev || ink == track) {
			t.Fatalf("surface=%s disabled=%v light=%v %v x=%d: uneven transition %v -> %v -> %v",
				s.Surface, s.Disabled, light, profile, x, prev, ink, track)
		}
		prev = ink
	}
}

func TestSegmentPaddingRequiresTwoFreeMargins(t *testing.T) {
	for _, graphics := range []bool{false, true} {
		d := new(Decorations)
		s := paddingSegments(d, graphics)
		face := s.Layout(24).Lines[0]
		space := func(color string) string {
			return theme.Render(strings.Repeat(" ", 24), theme.Foreground, color, false)
		}
		gap := space(s.Surface)
		compact := s
		compact.Size = SegmentedCompact
		for name, screen := range map[string]string{
			"compact":           gap + "\n" + compact.Layout(24).Lines[0] + "\n" + gap,
			"narrow":            gap + "\n" + s.Layout(18).Lines[0] + "\n" + gap,
			"top clipped":       face + "\n" + gap,
			"bottom clipped":    gap + "\n" + face,
			"label clipped":     gap + "\n" + ansi.Truncate(face, 19, "") + "\n" + gap,
			"occupied":          gap + "\n" + face + "\n" + strings.Repeat(" ", 23) + "x",
			"different surface": space(theme.Background) + "\n" + face + "\n" + gap,
			"wrapped":           gap + "\n" + strings.Join(s.Layout(14).Lines, "\n") + "\n" + gap,
			"shared gap":        strings.Join([]string{gap, face, gap, face, gap}, "\n"),
		} {
			clean, painted := d.Resolve(screen)
			if ansi.Strip(clean) != ansi.Strip(screen) || strings.Contains(clean, drawMark) ||
				slices.ContainsFunc(painted.Faces, func(f ButtonFace) bool { return f.Padding != nil }) {
				t.Errorf("graphics=%v: %s: failed to keep the compact rail", graphics, name)
			}
		}
	}
}

func TestSegmentPaddingImagesUseConcentricCapsules(t *testing.T) {
	d := new(Decorations)
	s := paddingSegments(d, true)
	s.Size, s.Selected = SegmentedComfortable, "a"
	gap := theme.Render(strings.Repeat(" ", 36), theme.Foreground, s.Surface, false)
	_, painted := d.Resolve(gap + "\n" + s.Layout(36).Lines[0] + "\n" + gap)
	if len(painted.Faces) != 3 {
		t.Fatalf("missing rail pieces: %+v", painted)
	}
	for _, cell := range []image.Point{{X: 10, Y: 24}, {X: 10, Y: 23}, {X: 16, Y: 36}} {
		for _, light := range []bool{false, true} {
			bg := func(c string) color.RGBA64 {
				return rgba64(theme.BackgroundForProfile(lipgloss.Color(c), colorprofile.TrueColor, light))
			}
			f := painted.Faces[0]
			w, h := f.Width*cell.X, cell.Y
			parts := f.AppendImages(nil, cell, colorprofile.TrueColor, light)
			if len(parts) != 4 {
				t.Fatal("expected two margins and two ends")
			}
			for _, part := range parts {
				if part.Height != 1 || part.Y == f.Y && part.X < f.X+8 && part.X+part.Width > f.X+4 {
					t.Fatal("covered native label cells")
				}
			}
			top, bottom := parts[0].Image, parts[3].Image
			for x := range w {
				for y := range h {
					if top.At(x, y) != bottom.At(x, 3*h-y-1) {
						t.Fatalf("uneven edges at %v (%d,%d)", cell, x, y)
					}
				}
			}
			parent, rail, chosen := bg(s.Surface), bg(theme.Raised), bg(theme.PrimaryButtonBackground)
			first, last := parts[1].Image, parts[2].Image
			if top.At(0, h-1) != parent || top.At(w-1, h-1) != rail || top.At(w/2, h-1) != chosen ||
				first.At(1, 3*h/2) != rail || first.At(cell.X-1, 3*h/2) != chosen || last.At(w-1, 3*h/2) != rail {
				t.Fatalf("expected the rail around the selection at %v, light=%v", cell, light)
			}
			var pad, rim int
			for y := range h {
				switch top.At(w/2, y) {
				case parent:
					pad++
				case rail:
					rim++
				}
			}
			if pad < h/2 || rim < 2 || rim > h/8 || h-pad <= rim {
				t.Fatalf("unexpected proportions at %v: margin %d rim %d", cell, h-pad, rim)
			}
			mid := 3 * h / 2
			if first.At(rim-1, mid) != rail || first.At(rim, mid) == rail ||
				last.At(w-rim, mid) != rail || last.At(w-rim-1, mid) == rail {
				t.Fatalf("side insets differ from the %dpx vertical inset at %v", rim, cell)
			}
			middle := painted.Faces[1].AppendImages(nil, cell, colorprofile.TrueColor, light)
			hover := painted.Faces[2].AppendImages(nil, cell, colorprofile.TrueColor, light)
			if len(middle) != 2 || len(hover) != 4 || hover[0].Image.At(w/2, h-1) != bg(theme.ButtonHoverBackground) {
				t.Fatal("idle and hovered segments lost their distinct fills")
			}
			for y := range h {
				if top.At(w-1, y) != middle[0].Image.At(0, y) || middle[0].Image.At(w-1, y) != hover[0].Image.At(0, y) {
					t.Fatal("broken rail between segments")
				}
			}
		}
	}
}
