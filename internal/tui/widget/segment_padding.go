package widget

import (
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Wait for the whole rail to reach its final position. The adjacent spaces
// can belong to a card, a toolbar or a dialog, and can be clipped separately.
type segmentRail struct {
	x, y, width int
	surface     string
	graphics    bool
	segments    []segmentFill
}

type segmentFill struct {
	fill, rail, left, right string
	cols                    int
}

func (r *segmentRail) add(fill, rail, left, right string, cols int) {
	r.segments = append(r.segments, segmentFill{fill, rail, left, right, cols})
}

func (r segmentRail) place(p *Painted, x, y int) {
	r.x, r.y = x, y
	p.rails = append(p.rails, r)
}

// Blank text on another surface (a toast, the footer or a different card)
// is not padding. Require the same space for all segments on both sides.
func (r segmentRail) blank(row string) bool {
	width := r.width * len(r.segments)
	span := ansi.Cut(row, r.x, r.x+width)
	if text := ansi.Strip(span); len(text) != width || strings.Trim(text, " ") != "" {
		return false
	}
	bg := rgba64(lipgloss.Color(r.surface))
	line := uv.NewScreenBuffer(width, 1)
	uv.NewStyledString(span).Draw(line, line.Bounds())
	for x := range width {
		c := line.CellAt(x, 0).Style.Bg
		if c == nil && r.surface == theme.Background {
			continue
		}
		if c == nil || rgba64(c) != bg {
			return false
		}
	}
	return true
}

func (r segmentRail) hasRoom(rows []string, rails []segmentRail) bool {
	if r.y == 0 || r.y+1 >= len(rows) {
		return false
	}
	for _, seg := range r.segments {
		if seg.cols < 2 || seg.rail != r.segments[0].rail {
			return false
		}
	}
	// Controls sharing a spacer would compete for the same image cells.
	for _, other := range rails {
		if (other.y == r.y-2 || other.y == r.y+2) &&
			other.x < r.x+r.width*len(r.segments) && r.x < other.x+other.width*len(other.segments) {
			return false
		}
	}
	return r.blank(rows[r.y-1]) && r.blank(rows[r.y+1])
}

func (r segmentRail) resolve(rows []string, p *Painted) {
	padded := r.hasRoom(rows, p.rails)
	if !r.graphics {
		if padded {
			r.insetText(rows)
		}
		return
	}
	for i, seg := range r.segments {
		f := capsuleFace(seg.fill, seg.left, seg.right)
		f.X, f.Y, f.Width = r.x+i*r.width, r.y, r.width
		if padded {
			f.Padding = &segmentPadding{surface: r.surface, rail: seg.rail, first: i == 0, last: i == len(r.segments)-1, cols: seg.cols}
		} else if f.Left == nil && f.Right == nil {
			continue
		}
		p.Faces = append(p.Faces, f)
	}
}

// The smallest horizontal blocks leave a fine rim. The two semicircles
// nest in the existing padding, keeping the text and focus centered.
func (r segmentRail) insetText(rows []string) {
	// Ambiguous-width block glyphs must not run into a neighboring control.
	if ansi.StringWidth("▁") != 1 || ansi.StringWidth("▔") != 1 {
		return
	}
	rail := r.segments[0].rail
	put := func(x, y int, text string) {
		layout.PutRows(rows, x, y, text, ansi.StringWidth(rows[y]))
	}
	// The end glyphs stop at the cell boundary. Ease the one-eighth blocks
	// into that boundary at both ends, leaving a solid strip across seams.
	span := r.width*len(r.segments) - 2
	shades := theme.SegmentRimColors(r.surface, rail)
	n := min(len(shades), (span-1)/2)
	rim := func(glyph string) string {
		line := theme.Render(strings.Repeat(glyph, span-2*n), rail, r.surface, false)
		for i := n - 1; i >= 0; i-- {
			end := theme.Render(glyph, shades[i], r.surface, false)
			line = end + line + end
		}
		return line
	}
	put(r.x+1, r.y-1, rim("▁"))
	put(r.x+1, r.y+1, rim("▔"))
	for i, seg := range r.segments {
		if seg.fill == rail {
			continue
		}
		left := theme.Render(" ", theme.Foreground, rail, false)
		right := left
		if i == 0 {
			left = capsuleLeft(rail, r.surface)
		}
		if i == len(r.segments)-1 {
			right = capsuleRight(rail, r.surface)
		}
		x := r.x + i*r.width
		put(x, r.y, left+capsuleLeft(seg.fill, rail))
		put(x+r.width-2, r.y, capsuleRight(seg.fill, rail)+right)
	}
}
