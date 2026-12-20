package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) modalRowSurface(id, focus string) string {
	switch {
	case m.buttonPlain() || m.busy || m.quitting || m.ports.access.bindMenu.open:
		return modalBackground
	case focus == id:
		return theme.ModalRowHighlight
	case m.hover == id:
		return theme.ModalRowHover
	default:
		return modalBackground
	}
}

func isModalControlRow(hit layout.Region) bool {
	return hit.Switch || isDisclosure(hit.ID) || hit.ID == "terminal.ports" || hit.ID == "reinstall" || strings.HasPrefix(hit.ID, proxyCopyAccountPrefix)
}

func (d *wizardDocument) preferGap() {
	if y := len(d.lines); y > 0 && d.lines[y-1] != "" {
		d.optionalGaps = append(d.optionalGaps, y)
	}
}

// Leave space around controls and above the footer only when the complete
// document fits. Focus and hover never change the amount of space used.
func (d *wizardDocument) spaceControlRows(spare int, leadingGap bool) {
	if spare <= 0 {
		return
	}
	var gaps []int
	for _, hit := range d.targets {
		if !isModalControlRow(hit) {
			continue
		}
		if (hit.Y == 0 && leadingGap) || (hit.Y > 0 && hit.Y <= len(d.lines) && d.lines[hit.Y-1] != "") {
			gaps = append(gaps, hit.Y)
		}
		end := hit.Y + hit.H
		if end == len(d.lines) || end >= 0 && end < len(d.lines) && d.lines[end] != "" {
			gaps = append(gaps, end)
		}
	}
	slices.Sort(gaps)
	gaps = slices.Compact(gaps)
	// Space related readouts as a group, after controls and the footer.
	if len(d.optionalGaps) > 0 && len(gaps)+len(d.optionalGaps) < spare {
		gaps = append(gaps, d.optionalGaps...)
		slices.Sort(gaps)
		gaps = slices.Compact(gaps)
	}
	if len(gaps) == 0 || len(gaps) > spare {
		return
	}
	d.lines, d.targets = slices.Clone(d.lines), slices.Clone(d.targets)
	for _, y := range slices.Backward(gaps) {
		d.lines = slices.Insert(d.lines, y, "")
		for i := range d.targets {
			if d.targets[i].Y >= y {
				d.targets[i].Y++
			}
		}
		if d.focusedRowEnd > y {
			d.focusedRowEnd++
		}
		if d.optionList.Y >= y {
			d.optionList.Y++
		}
	}
}

// Paint after scrolling so the half rows stay inside the viewport. The
// extra inset is decorative and never widens a switch or a tooltip target.
func (m *Model) putModalBody(s components.Surface, bounds layout.Region, lines []string, targets []layout.Region, focus string, offset int) {
	inset := min(1, max(0, bounds.X-1))
	pad := strings.Repeat(" ", inset)
	for i, line := range lines {
		lines[i] = pad + layout.Pad(line, bounds.W) + pad
	}
	var rows []layout.RowArea
	for _, hit := range targets {
		if !isModalControlRow(hit) {
			continue
		}
		if surface := m.modalRowSurface(hit.ID, focus); surface != modalBackground {
			hit.Y -= offset
			hit.W = bounds.W + 2*inset
			for y := max(0, hit.Y); y < min(len(lines), hit.Y+hit.H); y++ {
				lines[y] = theme.Render(lines[y], theme.Foreground, surface, false)
			}
			rows = append(rows, layout.RowArea{Region: hit, Surface: surface})
		}
	}
	layout.ExtendHighlights(lines, rows, modalBackground)
	// Tall access editors have a free line below the header divider.
	if bounds.Y == 4 && offset == 0 && len(rows) > 0 && rows[0].Y == 0 {
		s.Put(bounds.X-inset, bounds.Y-1, layout.HalfRow(rows[0].W, modalBackground, rows[0].Surface, modalBackground))
	}
	for i, line := range lines {
		s.Put(bounds.X-inset, bounds.Y+i, line)
	}
}

// Keep the marker and action glyphs on the first line. All wrapped lines
// belong to the same choice, including the space to the right of the text.
func (m *Model) modalChoiceRow(d *wizardDocument, id, label, focus, prefix, suffix string) {
	blocked := d.disabled != nil && d.disabled(id)
	focus = d.pointer.Keyboard(focus)
	bg := m.modalRowSurface(id, focus)
	ink, icon, marker := theme.Foreground, theme.Muted, "  "
	if blocked {
		ink, icon, bg = theme.Disabled, theme.Disabled, modalBackground
		label += d.tr("wizard.busy_suffix")
	} else {
		if focus == id {
			marker = theme.Render(components.IconFocus+" ", theme.Focus, bg, false)
		}
		if focus == id || m.hover == id {
			icon = theme.Accent
		}
	}
	left := marker + theme.Render(prefix, icon, bg, false)
	right := theme.Render(suffix, icon, bg, false)
	inset := ansi.StringWidth(left)
	width := d.width - inset - ansi.StringWidth(right)
	y := len(d.lines)
	for i, line := range strings.Split(layout.Wrap(label, width), "\n") {
		if i == 0 {
			line = left + layout.Pad(line, width) + right
		} else {
			line = strings.Repeat(" ", inset) + line
		}
		d.lines = append(d.lines, theme.Render(layout.Pad(line, d.width), ink, bg, false))
	}
	if !blocked {
		d.targets = append(d.targets, layout.Region{ID: id, Y: y, W: d.width, H: len(d.lines) - y})
	}
}

func (m *Model) modalSwitchRow(id, label string, width int, control components.Switch, focus string, tip layout.Tooltip) layout.Block {
	surface := modalBackground
	if control.Enabled() {
		surface = m.modalRowSurface(id, focus)
	}
	face := control.View(components.SwitchOptions{
		Surface: surface, Focused: focus == id, Position: m.switchMotion.position(id),
		Capsule: m.switchGlyphs.capsule(), Plain: m.plainSwitch(),
	})
	faceWidth := ansi.StringWidth(face)
	var block layout.Block
	if tip.Text != "" {
		block = m.icons().TooltipLabel(tip, label, surface, width, m.hover, false, true)
	} else {
		block.Lines = strings.Split(layout.Wrap(label, width), "\n")
	}
	if len(block.Lines) > 1 || ansi.StringWidth(block.Lines[0])+1+faceWidth > width {
		block.Blank()
	}
	last := len(block.Lines) - 1
	block.Lines[last] = layout.Pad(block.Lines[last], width-faceWidth) + face
	color := theme.Foreground
	if !control.Enabled() {
		color = theme.Muted
	}
	for y, line := range block.Lines {
		block.Lines[y] = theme.Render(layout.Pad(line, width), color, surface, false)
	}
	if control.Enabled() {
		block.Targets = append(block.Targets, layout.Region{ID: id, W: width, H: len(block.Lines), Switch: true})
	}
	return block
}

func isDisclosure(id string) bool {
	switch id {
	case terminalBypassSection, systemBypassSection, proxyAuthBypass, "ports.tlsSection", "ports.corsSection", "ports.advancedSection":
		return true
	}
	return false
}

// The title and summary form one action. Keep the arrow against the right
// edge even if the summary needs its own line.
func (m *Model) disclosureRow(d *wizardDocument, id, title, summary string, expanded bool) {
	focus := d.pointer.Keyboard(m.ports.focus)
	surface := m.modalRowSurface(id, focus)
	arrow, color := m.icons().Slot(components.DisclosureIcon(expanded)), theme.Muted
	if expanded {
		color = theme.Accent
	}
	if focus == id {
		color = theme.Focus
	}
	if m.buttonPlain() {
		marker := " "
		if focus == id {
			marker = components.IconFocus
		}
		title = marker + " " + title
	}
	y := len(d.lines)
	remaining := d.width - 1 - ansi.StringWidth(arrow)
	lines := strings.Split(layout.Wrap(title, remaining), "\n")
	summary = layout.Clean(summary)
	if summary != "" {
		if len(lines) == 1 && ansi.StringWidth(title)+2+ansi.StringWidth(summary) <= remaining {
			lines[0] = layout.Pair(title, theme.Render(summary, theme.Muted, surface, false), remaining)
		} else {
			for line := range strings.SplitSeq(layout.Wrap(summary, d.width), "\n") {
				lines = append(lines, theme.Render(line, theme.Muted, surface, false))
			}
		}
	}
	lines[0] = layout.Pad(lines[0], remaining) + " " + theme.Render(arrow, color, surface, false)
	for _, line := range lines {
		d.lines = append(d.lines, theme.Render(layout.Pad(line, d.width), theme.Foreground, surface, false))
	}
	d.targets = append(d.targets, layout.Region{ID: id, Y: y, W: d.width, H: len(lines)})
}
