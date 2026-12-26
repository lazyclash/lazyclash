package overview

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (r networkRow) labelWidth() int {
	return ansi.StringWidth(r.name)
}

func (r networkRow) actionWidth() int {
	return ansi.StringWidth(r.slider)
}

func availableNetworkNameWidth(rows []networkRow, width int) int {
	remaining, detail := width, 0
	for _, r := range rows {
		remaining = min(remaining, width-ansi.StringWidth(r.state)-r.actionWidth())
		if r.detailWidth > 0 {
			detail = max(detail, r.detailWidth+1)
		}
	}
	return remaining - detail - 1
}

func overviewNetworkBody(o View, rows []networkRow, width, pairedHeight int) (layout.Block, []widget.RowArea) {
	// Reserve space for a normal slider and a pending status to keep the
	// middle column stable when a switch is activated.
	nameWidth, stateWidth, actionWidth, detailWidth := 0, 12, 0, 0
	for _, r := range rows {
		nameWidth = max(nameWidth, r.labelWidth())
		stateWidth = max(stateWidth, ansi.StringWidth(r.state))
		actionWidth = max(actionWidth, r.actionWidth())
		detailWidth = max(detailWidth, r.detailWidth)
	}
	leadingWidth := nameWidth + 1
	if detailWidth > 0 {
		leadingWidth += detailWidth + 1
	}
	stateX := max(leadingWidth, (width+leadingWidth-stateWidth-actionWidth)/2)
	var lines []layout.Block
	height := 0
	for _, r := range rows {
		b := r.render(o, width, stateX, nameWidth, detailWidth)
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
	var areas []widget.RowArea
	top := max(0, (pairedHeight-height-gaps)/2)
	for i, b := range lines {
		if i > 0 && i <= gaps {
			body.Blank()
		}
		if r := rows[i]; r.hoverID != "" || r.surface != theme.Panel {
			areas = append(areas, widget.RowArea{
				Region:  layout.Region{ID: r.hoverID, Y: top + len(body.Lines), H: len(b.Lines)},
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

func (r networkRow) detailFace(o View) string {
	if r.detailWidth == 0 {
		return ""
	}
	color := theme.Muted
	switch {
	case o.PointerFocus.Keyboard(o.Focus) == r.detail:
		color = theme.Focus
	case o.Hover == r.detail:
		color = theme.Accent
	}
	return theme.Render(o.Icons.Slot(widget.IconAdjust), color, r.surface, o.Dim)
}

func (r networkRow) render(o View, width, stateX, nameWidth, detailWidth int) layout.Block {
	label := theme.Render(layout.Crop(r.name, nameWidth), theme.Foreground, r.surface, o.Dim)
	b := overviewTextBlock([]string{label}, width)
	detail := r.detailFace(o)
	detailColumn := 0
	leadingEnd := nameWidth + 1
	if detailWidth > 0 {
		detailColumn = nameWidth + 1
		leadingEnd = detailColumn + detailWidth + 1
		b.Lines[0] = layout.Pad(b.Lines[0], detailColumn)
		if detail != "" {
			b.Lines[0] += detail
			if o.networkDetailAvailable(r.detail) {
				hit := layout.Region{ID: r.detail, X: detailColumn, W: r.detailWidth, H: 1}
				if o.Tooltips && r.stateHint != "" {
					hit = hit.WithTooltip(r.stateHint)
					hit.Tooltip.KeepKeyHints = true
				}
				b.Targets = append(b.Targets, hit)
			}
		} else {
			b.Lines[0] += layout.Pad("", detailWidth)
		}
		b.Lines[0] = layout.Pad(b.Lines[0], leadingEnd)
	}
	// A narrow card can put the state and switch together below the name.
	n := ansi.StringWidth(r.state)
	stateY := 0
	if leadingEnd+n+r.actionWidth() <= width {
		b.Lines[0] = layout.Pad(b.Lines[0], stateX) + r.state
	} else {
		stateX, stateY = 0, len(b.Lines)
		b.Append(overviewTextBlock([]string{r.state}, width))
	}
	if o.Tooltips && r.stateHint != "" && o.networkDetailAvailable(r.detail) {
		tip := layout.Tooltip{Owner: r.detail, MessageKey: r.stateHint, KeepKeyHints: true}
		b.Targets = append(b.Targets, layout.Region{ID: tip.ID(), X: stateX, Y: stateY, W: min(n, width), H: len(b.Lines) - stateY, Tooltip: tip})
	}
	face := layout.Crop(r.slider, width)
	w, gutter := ansi.StringWidth(face), 2
	x := width - w
	if x < ansi.StringWidth(b.Lines[len(b.Lines)-1]) {
		b.Blank()
	}
	y := len(b.Lines) - 1
	b.Lines[y] = layout.Pad(b.Lines[y], x) + face
	if w > 0 && (r.id != "" || o.collectDisabledSwitches) {
		// The two cells before the track are reserved for the keyboard focus marker.
		hit := layout.Region{ID: r.id, X: x, Y: y, W: w, H: 1, Switch: true, HoverInset: uint8(gutter)}
		if o.Tooltips && r.hint != "" {
			hit.Tooltip = layout.Tooltip{Owner: r.id, MessageKey: r.hint, KeepKeyHints: true}
		}
		b.Targets = append(b.Targets, hit)
	}
	return b
}
