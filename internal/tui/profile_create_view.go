package tui

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) renderProfileFieldsForm(base string) (string, []layout.Region) {
	if m.profileDialogs.fields.opening {
		return base, nil
	}
	columns := m.profileFieldLayout(m.width - 2*widget.DialogPadding)
	columns.Width = min(columns.Width, profiles.InputMaxWidth)
	inner := columns.Offset + columns.Width
	width, height := inner+2*widget.DialogPadding, m.height-2
	if width < 24 || height < 12 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	title := m.tr("profiles.create_title")
	if m.form == "profile-settings" {
		title = m.tr("profile_settings.title")
	}
	header := theme.Render(lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, inner)), theme.Foreground, modalBackground, false)
	bodyY := 2
	if height >= 26 {
		bodyY++
	}
	footer := m.profileFormFooter(inner)
	bodyH := height - bodyY - len(footer.Lines) - 2
	body, overflow := m.profileFormBody(columns, bodyH)
	m.profileDialogs.fields.scrollable = overflow
	if !overflow {
		bodyH = len(body.Lines)
	}
	height = bodyY + bodyH + len(footer.Lines) + 2
	surface := m.newModalSurface(width, height)
	put := func(row int, line string) { surface.Put(widget.DialogPadding, row, layout.Crop(line, inner)) }
	put(1, header)
	if bodyY == 3 {
		surface.Divider(2)
	}
	bounds := layout.Region{X: widget.DialogPadding, Y: bodyY, W: inner, H: bodyH}
	m.modalRows().PutBody(surface, bounds, body.Lines, body.Targets, m.dialogPointer.Keyboard(m.focus), 0)
	surface.Divider(bodyY + bodyH)
	if overflow {
		surface.Put(width-widget.DialogPadding-1, bodyY+bodyH, theme.Render(m.icons().Glyph(widget.IconScrollBoth), theme.Muted, modalBackground, false))
	}
	var targets []layout.Region
	for _, hit := range body.Targets {
		hit.X += widget.DialogPadding
		hit.Y += bodyY
		targets = append(targets, surface.Screen(hit))
	}
	footerY := bodyY + bodyH + 1
	targets = append(targets, surface.PutBlock(widget.DialogPadding, footerY, footer)...)
	return surface.Render(base), targets
}

func (m *Model) profileFieldLabel(field int) widget.InputLabel {
	var label, help string
	switch field {
	case profileCreateSource:
		label = "profile_settings.address"
		help = m.tr("profiles.source_help")
	case profileCreateUserAgent:
		label = "profile_settings.user_agent"
		help = m.tr("profile_settings.agentHelp")
	case profileCreateTimeout:
		label = "profile_settings.timeout"
		help = m.tr("profile_settings.timeoutHelp", prefs.MaxSubscriptionSeconds)
	case profileCreateName:
		label = "profile_settings.name"
	case profileCreateDescription:
		label = "profiles.description"
	}
	heading := widget.InputLabel{
		Text: m.tr(label), Required: field == profileCreateSource && !m.profileFieldDisabled(field),
		Tooltip: layout.Tooltip{Owner: profileCreateFieldID(field), Text: help}, Hover: m.hover,
	}
	if field == profileCreateTimeout {
		heading.Unit = m.tr("profile_settings.seconds")
	}
	return heading
}

func (m *Model) profileFieldLayout(width int) widget.FieldLayout {
	// Typing a path can replace the URL caption and hide download settings.
	// Measure both states so this never moves the source editor horizontally.
	return widget.NewFieldLayout(width, widget.TextFieldWidth, m.icons(),
		m.profileFieldLabel(profileCreateName), m.profileFieldLabel(profileCreateDescription),
		m.profileFieldLabel(profileCreateSource), widget.InputLabel{Text: m.tr("profile_settings.local_path")},
		m.profileFieldLabel(profileCreateUserAgent), m.profileFieldLabel(profileCreateTimeout))
}

func (m *Model) profileFormField(field int, columns widget.FieldLayout, height int) layout.Block {
	if field == profileCreateProxyUpdates {
		return m.renderProfileProxyUpdates(columns.Offset + columns.Width)
	}
	id := profileCreateFieldID(field)
	invalid := m.profileFieldError(id)
	options := widget.InputOptions{Decorations: m.decorations,
		ID: id, ClearID: id + ".clear", Surface: modalBackground,
		Focused: m.focus == id, Hovered: m.hover == id, Invalid: invalid,
		Disabled: m.busy || m.quitting, ClearHovered: m.hover == id+".clear", ClearFocused: m.focus == id+".clear",
	}
	readOnly := m.profileFieldDisabled(field)
	if readOnly {
		options.ID, options.ClearID, options.Disabled = "", "", true
	}
	fields := &m.profileDialogs.fields
	input := *fields.input(field)
	if field == profileCreateTimeout && input.Value() == "" {
		input.Placeholder = strconv.Itoa(m.snapshot.ClientSettings.TimeoutSeconds())
	}
	if field == profileCreateUserAgent && input.Value() == "" {
		input.Placeholder = layout.Clean(strings.ReplaceAll(m.snapshot.ClientSettings.UserAgent(), "\t", " "))
	}
	heading := m.profileFieldLabel(field)
	if field == profileCreateSource && !fields.privateDraft && !fields.remoteSource() && strings.TrimSpace(fields.source.Value()) != "" {
		heading.Text, heading.Tooltip = m.tr("profile_settings.local_path"), layout.Tooltip{}
	}
	room := height
	if invalid {
		room--
	}
	// A stacked caption and frame occupy four rows. In a short viewport
	// prefer the compact editors so more than a couple of fields stay visible.
	options.Compact = height < 8 || columns.Offset == 0 && height < 4*4
	block := columns.Input(&input, options, heading)
	if !options.Compact && len(block.Lines) > room {
		options.Compact = true
		block = columns.Input(&input, options, heading)
	}
	if invalid {
		if lipgloss.Width(m.failure) > columns.Width {
			block.Lines = append(block.Lines, modal.Feedback(m.failure, theme.Error, columns.Width+columns.Offset, height-len(block.Lines))...)
		} else {
			feedback := modal.Feedback(m.failure, theme.Error, columns.Width, height-len(block.Lines))
			block.Lines = append(block.Lines, columns.Below(feedback)...)
		}
	}
	return block
}

func (m *Model) profileFormBody(columns widget.FieldLayout, height int) (layout.Block, bool) {
	var rows []layout.Block
	switchRow := -1
	for _, field := range m.profileFieldOrder() {
		if m.profileDialogs.fields.input(field) == nil && field != profileCreateProxyUpdates {
			break // The remaining controls live in the fixed footer.
		}
		if field == profileCreateProxyUpdates {
			switchRow = len(rows)
		}
		row := m.profileFormField(field, columns, height)
		if field == profileCreateSource && m.profileDialogs.fields.field == field {
			matches := m.paths.View(columns.Width, min(4, height-len(row.Lines)), m.locale)
			row.Lines = append(row.Lines, columns.Below(matches)...)
		}
		rows = append(rows, row)
	}
	fields := &m.profileDialogs.fields
	if fields.settings != nil && strings.TrimSpace(fields.source.Value()) == fields.settings.Address {
		meta := m.profileSettingsMetadata(fields.settings.ExpiresAt, columns.Width+columns.Offset)
		for lines := range slices.Chunk(meta.Lines, height) {
			rows = append(rows, layout.Block{Lines: lines})
		}
	}

	// Keep each editor with its label and any path candidates while scrolling.
	active, total := len(rows)-1, 0
	for i, row := range rows {
		total += len(row.Lines)
		for _, hit := range row.Targets {
			if hit.ID == m.focus {
				active = i
			}
		}
	}
	allGaps := total+len(rows)-1 <= height
	gapBefore := func(i int) int {
		if i > 0 && (allGaps || (i == switchRow && total < height)) {
			return 1
		}
		return 0
	}
	if m.profileDialogs.fields.manualScroll {
		active = len(rows) - 1
	}
	// Labels, feedback and completions give fields different heights. Page Up
	// must fit the preceding fields, independently of the current page size.
	pageStart := func(last int) int {
		first, used := last, len(rows[last].Lines)
		for first > 0 && used+gapBefore(first)+len(rows[first-1].Lines) <= height {
			used += gapBefore(first) + len(rows[first-1].Lines)
			first--
		}
		return first
	}
	first := pageStart(active)
	if m.profileDialogs.fields.manualScroll {
		// Stop at the first row of the last page, even after a resize.
		first = min(m.profileDialogs.fields.firstRow, first)
	}
	var body layout.Block
	visible := 0
	for i, row := range rows[first:] {
		if visible > 0 {
			gap := gapBefore(first + i)
			if len(body.Lines)+gap+len(row.Lines) > height {
				break
			}
			if gap > 0 {
				body.Blank()
			}
		}
		body.Append(row)
		visible++
	}
	fields.firstRow, fields.pageRows, fields.rowsAbove = first, visible, 0
	if first > 0 {
		fields.rowsAbove = first - pageStart(first-1)
	}
	if visible == len(rows) && switchRow == len(rows)-1 && len(body.Lines) < height {
		body.Blank()
	}
	return body, visible < len(rows)
}

func (m *Model) profileFormFooter(width int) layout.Block {
	var footer layout.Block
	if item := m.profileCreateNotice(); item != nil {
		options := dashboardOptions{Locale: m.locale, Focus: m.focus, Hover: m.hover, PlainButtons: m.lowColor(), NotificationStyle: m.notificationStyle()}
		card := notice.Card(*item, options.noticeView(), min(width, notice.MaxWidth), max(1, min(4, m.height-13)), true)
		footer = layout.Block{Lines: strings.Split(card.Content, "\n"), Targets: card.Targets}
	} else if m.profileDialogs.fields.settingsRemoved {
		footer.Lines = modal.Feedback(m.tr("profile_settings.removed"), theme.Error, width, 2)
	} else if m.failure != "" && m.profileDialogs.fields.invalid == "" {
		footer.Lines = append(footer.Lines, theme.Render(layout.Crop(m.failure, width), theme.Error, modalBackground, false))
	} else if m.busy && !m.importingProfile() {
		spinner := m.decorations.Spinner(m.spinner.View()+" ", theme.Accent)
		footer.Lines = append(footer.Lines, theme.Render(layout.Crop(spinner+m.progressLabel(m.message), width), theme.Accent, modalBackground, false))
	}

	var buttons []widget.ButtonSpec
	for _, action := range m.profileFormActions() {
		id, label := profileCreateFieldID(action.field), m.tr(action.label)
		button := m.dialogAction(id, label, widget.ButtonSecondary)
		if action.field == profileCreateSave {
			button.Options.Kind = widget.ButtonPrimary
			button.Options.Busy = m.busy
			button.Options.Disabled = m.quitting || m.profileFieldDisabled(action.field)
		} else if action.field == profileCreateCancel && m.importingProfile() {
			button.Options.Disabled = m.quitting
		}
		buttons = append(buttons, button)
	}
	footer.Append(widget.FooterButtons(width, buttons...))
	return footer
}
