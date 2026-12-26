package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/selfupdate"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) clientUpdateFooter(inner int) layout.Block {
	s := &m.clientUpdate
	label := m.tr("profiles.close")
	if m.job == "client-install" {
		label = m.tr("notification.cancel")
	}
	buttons := []widget.ButtonSpec{m.modalButton(clientClose, label, widget.ButtonSecondary, s.focus)}
	if s.title != "" {
		return widget.FooterButtons(inner, buttons...)
	}
	switch {
	case s.latest.Command != "":
		buttons = append(buttons, m.modalButton(clientCopyLink, m.tr("client_update.copy"), widget.ButtonPrimary, s.focus))
	case s.latest.CanInstall:
		link := m.modalButton(clientCopyLink, m.tr("client_update.link"), widget.ButtonSecondary, s.focus)
		install := m.modalButton(clientInstall, m.tr("client_update.install"), widget.ButtonPrimary, s.focus)
		if buttons[0].Width()+link.Width()+install.Width() > inner {
			install.Label = m.tr("client_update.install_short")
		}
		buttons = append(buttons, link, install)
	default:
		copy := m.modalButton(clientCopyLink, m.icons().Glyph(widget.IconCopy), widget.ButtonIcon, s.focus)
		copy.Options.Compact = true
		buttons = append(buttons, copy)
	}
	footer := widget.FooterButtons(inner, buttons...)
	for i, hit := range footer.Targets {
		if hit.ID == clientCopyLink && s.latest.Command == "" && !s.latest.CanInstall {
			footer.Targets[i] = hit.WithTooltip("tooltip.copy")
		}
	}
	return footer
}

func clientUpdateText(text, color string, width int) []string {
	lines := notice.Wrap(text, width, width)
	for i, line := range lines {
		lines[i] = theme.Render(line, color, modalBackground, false)
	}
	return lines
}

// Keep the upgrade source and any instructions next to the action they describe.
func (m *Model) clientUpdateAdvice(inner int) []string {
	r := m.clientUpdate.latest
	switch {
	case m.clientUpdate.title != "":
		return nil
	case r.Command != "":
		hint := "client_update.managed"
		if r.Source == selfupdate.System {
			hint = "client_update.admin"
		}
		return append(clientUpdateText(m.tr(hint), theme.Muted, inner), clientUpdateText(r.Command, theme.Accent, inner)...)
	case r.CanInstall && r.Mirror != "":
		source := clientUpdateText(m.tr("client_update.accelerated", r.Mirror), theme.Accent, inner)
		return append(source, clientUpdateText(m.tr("client_update.trust"), theme.Warning, inner)...)
	case r.Mirror != "":
		return clientUpdateText(m.tr("client_update.mirror_https"), theme.Warning, inner)
	case !r.CanInstall && r.Source != "":
		return clientUpdateText(m.tr("client_update.manual"), theme.Muted, inner)
	}
	return nil
}

// Format only list markers. Keep all other release text literal.
func clientReleaseLines(notes string, width int) []string {
	var lines []string
	bullet := theme.Render("• ", theme.Accent, modalBackground, false)
	for line := range strings.SplitSeq(notes, "\n") {
		if !strings.HasPrefix(line, "- ") && !strings.HasPrefix(line, "* ") {
			lines = append(lines, notice.Wrap(line, width, width)...)
			continue
		}
		prefix := bullet
		for _, part := range notice.Wrap(line[2:], width-2, width-2) {
			lines = append(lines, prefix+part)
			prefix = "  "
		}
	}
	return lines
}

func (m *Model) clientUpdateHeading(inner int) []string {
	s := &m.clientUpdate
	title := s.title
	if title == "" {
		title = "client_update.title"
	}
	lines := modal.Title(m.tr(title), inner).Lines
	versions := s.current + " → " + s.latest.Latest
	if ansi.StringWidth(lines[0])+2+ansi.StringWidth(versions) <= inner {
		old := theme.Render(s.current+" → ", theme.Muted, modalBackground, false)
		next := theme.Render(s.latest.Latest, theme.Accent, modalBackground, false)
		lines[0] = layout.Pair(lines[0], old+next, inner)
	} else {
		lines = append(lines, clientUpdateText(versions, theme.Accent, inner)...)
	}
	return lines
}

func (m *Model) renderClientUpdate(base string) (string, []layout.Region) {
	s := &m.clientUpdate
	const pad = widget.DialogPadding
	width := min(72, m.width)
	notes := s.latest.NotesFor(m.locale.Language())
	if s.title == "" {
		for line := range strings.SplitSeq(notes, "\n") {
			width = max(width, min(108, m.width-2*pad, ansi.StringWidth(line)+2*pad+2))
		}
	}
	inner := width - 2*pad
	if width < 20 || m.modalHeight() < 7 {
		s.focus = clientClose
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	heading := m.clientUpdateHeading(inner)
	advice := m.clientUpdateAdvice(inner)
	footer := m.clientUpdateFooter(inner)
	textWidth := inner
	if !m.hideScrollbars {
		textWidth -= 2 // Leave a gap before the scrollbar.
	}
	var lines []string
	if s.title == "" {
		if notes == "" {
			notes = m.tr("client_update.empty_notes")
		}
		lines = clientReleaseLines(notes, textWidth)
	} else {
		lines = notice.Wrap(s.detail, textWidth, textWidth)
	}

	// Reserve the header, dividers and footer before allocating the viewport.
	bodyY := 2 + len(heading)
	if s.title == "" {
		bodyY++ // Release notes label.
	}
	below := 2 + len(advice) + len(footer.Lines)
	visible := min(len(lines), m.modalHeight()-bodyY-below)
	if visible < 1 {
		s.focus = clientClose
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	height := bodyY + visible + below
	if len(advice) > 0 && height < m.modalHeight() {
		height++ // Space above the actions when all notes fit.
	}
	surface := m.newModalSurface(width, height)
	surface.PutBlock(pad, 1, layout.Block{Lines: heading})
	surface.Divider(1 + len(heading))
	s.maxScroll = len(lines) - visible
	s.scroll = min(max(0, s.scroll), s.maxScroll)
	if s.title == "" {
		hint := ""
		if s.copyRequested {
			hint = m.tr("notification.copyRequested")
		} else if s.maxScroll > 0 {
			hint = m.tr("client_update.scroll")
		}
		label := theme.Render(m.tr("client_update.notes"), theme.Accent, modalBackground, false)
		surface.Put(pad, bodyY-1, layout.Pair(label, theme.Render(hint, theme.Muted, modalBackground, false), inner))
	}
	surface.PutBlock(pad, bodyY, layout.Block{Lines: lines[s.scroll : s.scroll+visible]})
	if !m.hideScrollbars {
		for i, cell := range widget.Scrollbar(visible, s.scroll, visible, len(lines), modalBackground) {
			surface.Put(width-pad-1, bodyY+i, cell)
		}
	}
	surface.Divider(bodyY + visible)
	surface.PutBlock(pad, bodyY+visible+1, layout.Block{Lines: advice})
	hits := surface.PutBlock(pad, height-1-len(footer.Lines), footer)
	return surface.Render(base), hits
}
