package layout

import (
	"image"
	"slices"
	"testing"
)

func TestRevealScrollKeepsStackedLabelWithEditor(t *testing.T) {
	field := Region{Y: 8, W: 24, H: 3, InputLabel: image.Rect(0, -1, 12, 0)}
	for _, tc := range []struct{ scroll, height, inset, want int }{
		{8, 4, 0, 7}, // Label just above the viewport.
		{9, 5, 1, 6}, // A pinned heading occupies the first row.
		{8, 3, 0, 8}, // Only the editor fits.
		{1, 4, 0, 7}, // Moving down reveals the entire field.
		{4, 9, 0, 4}, // Already visible.
	} {
		if got := RevealScroll(tc.scroll, tc.height, tc.inset, field); got != tc.want {
			t.Errorf("RevealScroll(%d, %d, %d) = %d, want %d", tc.scroll, tc.height, tc.inset, got, tc.want)
		}
	}
}

func TestClipRowsKeepsVisibleHitsInLogicalOrder(t *testing.T) {
	b := Block{
		Lines: []string{"title", "top", "field", "bottom", "status"},
		Targets: []Region{
			{ID: "before", W: 6, H: 2},
			{ID: "clear", X: 4, Y: 2, W: 3, H: 1},
			{ID: "input", Y: 1, W: 8, H: 3, InputWidth: 4,
				Tooltip: Tooltip{Owner: "input", TextAnchor: image.Rect(2, 1, 7, 2)}},
			{ID: "after", Y: 3, W: 6, H: 2},
		},
	}
	b.ClipRows(6, 2, 3)
	want := []Region{
		{ID: "clear", X: 4, Y: 2, W: 2, H: 1},
		{ID: "input", Y: 2, W: 6, H: 1,
			Tooltip: Tooltip{Owner: "input", TextAnchor: image.Rect(2, 0, 6, 1)}},
	}
	if !slices.Equal(b.Lines, []string{"field"}) || !slices.Equal(b.Targets, want) {
		t.Fatalf("visible field = %+v, want clipped button before input at logical row 2", b)
	}
}

func TestClipKeepsHoverInsetRelativeToVisibleCells(t *testing.T) {
	hit := Region{X: 3, W: 7, H: 1, HoverInset: 2}
	for left, want := range []uint8{2, 1, 0, 0} {
		got, ok := Clip(hit, hit.X+left, 0, 7, 1)
		if !ok || got.HoverInset != want {
			t.Fatalf("clipped %d cells: got %+v, want inset %d", left, got, want)
		}
	}
}

func TestClipCardKeepsOnlyTheTitleActionable(t *testing.T) {
	card := Region{ID: "card", W: 30, Y: 5, H: 4, TitleRow: 2}
	for _, tt := range []struct {
		start, height int
		title         uint8
	}{{5, 4, 2}, {5, 1, 0}, {6, 1, 1}, {7, 2, 0}, {8, 1, 0}} {
		got, ok := Clip(card, 0, tt.start, 30, tt.height)
		if !ok || got.TitleRow != tt.title || got.PointerOnly != (tt.title == 0) {
			t.Errorf("viewport %+v: got %+v", tt, got)
		}
	}
}

func TestClipRowsIntersectsWithActualContent(t *testing.T) {
	for _, tc := range []struct {
		start, end int
		lines      []string
		want       []string
	}{
		{0, 5, nil, nil},
		{0, 0, []string{"action"}, nil},
		{0, -1, []string{"action"}, nil},
		{3, 2, []string{"action"}, nil},
		{2, 6, []string{"action"}, nil},
		{-2, 6, []string{"action"}, []string{"action"}},
	} {
		b := Block{Lines: tc.lines, Targets: []Region{{ID: "action", W: 8, H: 1, InputWidth: 4}, {ID: "phantom", Y: 1, W: 8, H: 1}}}
		b.ClipRows(8, tc.start, tc.end)
		if !slices.Equal(b.Lines, tc.want) || len(b.Targets) != len(tc.want) || len(b.Targets) > 0 && b.Targets[0].InputWidth != 4 {
			t.Errorf("clipping %q to [%d,%d) gave %+v", tc.lines, tc.start, tc.end, b)
		}
	}
}
