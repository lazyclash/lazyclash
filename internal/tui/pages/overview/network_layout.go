package overview

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (r networkRow) fits(width int) bool {
	// The switch includes its own focus gutter.
	return ansi.StringWidth(r.name)+1+ansi.StringWidth(r.state)+ansi.StringWidth(r.slider) <= width
}

func overviewNetworkBody(o View, rows []networkRow, width, pairedHeight int) (layout.Block, []layout.RowArea) {
	// Reserve space for a normal slider and a pending status to keep the
	// middle column stable when a switch is activated.
	nameWidth, stateWidth, actionWidth := 0, 12, 0
	for _, r := range rows {
		nameWidth = max(nameWidth, ansi.StringWidth(r.name))
		stateWidth = max(stateWidth, ansi.StringWidth(r.state))
		actionWidth = max(actionWidth, ansi.StringWidth(r.slider))
	}
	// Use the same one-cell minimum gap as fits and render. A second
	// mandatory space would displace the column during a narrow write.
	stateX := max(nameWidth+1, (width+nameWidth-stateWidth-actionWidth)/2)
	for _, r := range rows {
		if r.fits(width) {
			stateX = min(stateX, width-ansi.StringWidth(r.slider)-ansi.StringWidth(r.state))
		}
	}
	var lines []layout.Block
	height := 0
	for _, r := range rows {
		b := r.render(o, width, max(stateX, ansi.StringWidth(r.name)+1))
		lines = append(lines, b)
		height += len(b.Lines)
	}
	gaps := len(rows) - 1
	if o.compactSummary {
		gaps = 0
	} else if pairedHeight > 0 {
		gaps = min(gaps, pairedHeight-height)
	}
	var body layout.Block
	var areas []layout.RowArea
	top := max(0, (pairedHeight-height-gaps)/2)
	for i, b := range lines {
		if i > 0 && i <= gaps {
			body.Blank()
		}
		if r := rows[i]; r.surface != theme.Panel {
			areas = append(areas, layout.RowArea{
				Region:  layout.Region{Y: top + len(body.Lines), H: len(b.Lines)},
				Surface: r.surface,
			})
		}
		body.Append(b)
	}
	for i, line := range body.Lines {
		body.Lines[i] = layout.Pad(line, width)
	}
	return layout.Center(body, width, max(pairedHeight, len(body.Lines))), areas
}

func (r networkRow) render(o View, width, stateX int) layout.Block {
	label := theme.Render(r.name, theme.Foreground, r.surface, o.Dim)
	b := overviewTextBlock([]string{label}, width)
	// Preserve long translations by moving the switch to the next line.
	n := ansi.StringWidth(r.state)
	if n+ansi.StringWidth(r.name)+1 <= width {
		x := min(stateX, width-n)
		b.Lines[0] = layout.Pad(b.Lines[0], x) + r.state
	} else {
		b.Append(overviewTextBlock([]string{r.state}, width))
	}
	face := layout.Crop(r.slider, width)
	w := ansi.StringWidth(face)
	x := width - w
	if x < ansi.StringWidth(b.Lines[len(b.Lines)-1]) {
		b.Blank()
	}
	y := len(b.Lines) - 1
	b.Lines[y] = layout.Pad(b.Lines[y], x) + face
	if w > 0 && (r.id != "" || o.collectDisabledSwitches) {
		// The two cells before the track are reserved for the keyboard focus marker.
		hit := layout.Region{ID: r.id, X: x, Y: y, W: w, H: 1, Switch: true, HoverInset: 2}
		if o.Tooltips && r.hint != "" {
			hit.Tooltip = layout.Tooltip{Owner: r.id, MessageKey: r.hint, KeepKeyHints: true}
		}
		b.Targets = append(b.Targets, hit)
	}
	return b
}
