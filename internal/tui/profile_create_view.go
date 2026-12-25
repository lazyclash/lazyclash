package tui

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) renderProfileFieldsForm(base string) (string, []layout.Region) {
	width, height := min(profiles.InputMaxWidth+2*widget.DialogPadding, m.width), m.height-2
	if width < 24 || height < 12 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*widget.DialogPadding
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
	body, overflow := m.profileFormBody(inner, bodyH)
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

func (m *Model) profileFormField(field, width, height int) layout.Block {
	if field == profileCreateProxyUpdates {
		return m.renderProfileProxyUpdates(width)
	}
	var label, help string
	switch field {
	case profileCreateSource:
		label = "profile_settings.address"
		fields := &m.profileDialogs.fields
		if !fields.privateDraft && !fields.remoteSource() && strings.TrimSpace(fields.source.Value()) != "" {
			label = "profile_settings.local_path"
		} else {
			help = m.tr("profiles.source_help")
		}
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
	id := profileCreateFieldID(field)
	invalid := m.profileFieldError(id)
	options := widget.InputOptions{
		ID: id, Icons: m.icons(), ClearID: id + ".clear", Width: width, Surface: modalBackground,
		Focused: m.focus == id, Hovered: m.hover == id, Invalid: invalid,
		Disabled: m.busy || m.quitting, ClearHovered: m.hover == id+".clear", ClearFocused: m.focus == id+".clear",
	}
	if field == profileCreateTimeout {
		options.Trailing.Lines = []string{theme.Render(m.tr("profile_settings.seconds"), theme.Muted, modalBackground, false)}
	}
	readOnly := m.profileSourceReadOnly(field)
	if readOnly {
		options.ID, options.ClearID, options.Disabled = "", "", true
	}
	input := *m.profileDialogs.fields.input(field)
	focused := options.Focused || input.Focused() || options.ClearFocused
	marker := ""
	if field == profileCreateSource && !readOnly {
		marker = theme.Render(" *", theme.Error, modalBackground, false)
	}
	if !focused && !invalid && input.Value() == "" {
		// Bubbles styles the entire placeholder as one string. Paint the
		// label in the empty editor so its required marker keeps its color.
		options.Compact = height < 3
		block := widget.Input(input, options)
		available := width - 4 - ansi.StringWidth(marker)
		if field == profileCreateTimeout {
			available -= ansi.StringWidth(options.Trailing.Lines[0]) + 1
		}
		text := layout.Crop(m.tr(label), available)
		layout.PutRows(block.Lines, 2, len(block.Lines)/2, theme.Render(text, theme.Muted, modalBackground, false)+marker, width)
		return block
	}
	if field == profileCreateTimeout && input.Value() == "" {
		input.Placeholder = strconv.Itoa(m.snapshot.ClientSettings.TimeoutSeconds())
	}
	if field == profileCreateUserAgent && input.Value() == "" {
		agent := layout.Clean(strings.ReplaceAll(m.snapshot.ClientSettings.UserAgent(), "\t", " "))
		textWidth := widget.InputTextWidth(width, 0, options.ClearID != "")
		input.Placeholder = layout.Crop(agent, textWidth)
	}
	color := theme.Muted
	if invalid {
		color = theme.Error
	} else if focused {
		color = theme.Accent
	}
	heading := theme.Render(m.tr(label), color, modalBackground, false) + marker
	title, _ := m.modalFieldLabel(id, heading, "", help, width)
	// Keep the corners and a short line on each side of the label.
	const inset = 3
	needed := 3
	if invalid {
		needed++
	}
	embedded := height >= needed && len(title.Lines) == 1 && ansi.StringWidth(title.Lines[0])+2*inset <= width
	if !embedded {
		options.Compact = height < needed+len(title.Lines)
	}
	block := widget.Input(input, options)
	if embedded {
		layout.PutRows(block.Lines, inset-1, 0, theme.Render(" "+title.Lines[0]+" ", color, modalBackground, false), width)
		// Help on the frame takes precedence over the full input hit area.
		for i := range title.Targets {
			title.Targets[i].X += inset
		}
		block.Targets = append(title.Targets, block.Targets...)
	} else {
		title.Append(block)
		block = title
	}
	if invalid {
		block.Lines = append(block.Lines, modal.Feedback(m.failure, theme.Error, width, height-len(block.Lines))...)
	}
	return block
}

func (m *Model) profileFormBody(width, height int) (layout.Block, bool) {
	var rows []layout.Block
	switchRow := -1
	for _, field := range m.profileFieldOrder() {
		if m.profileDialogs.fields.input(field) == nil && field != profileCreateProxyUpdates {
			break // The remaining controls live in the fixed footer.
		}
		if field == profileCreateProxyUpdates {
			switchRow = len(rows)
		}
		row := m.profileFormField(field, width, height)
		if field == profileCreateSource && m.profileDialogs.fields.field == field {
			row.Lines = append(row.Lines, m.paths.View(width, min(4, height-len(row.Lines)), m.locale)...)
		}
		rows = append(rows, row)
	}
	if m.form == "profile-settings" {
		meta := m.profileSettingsMetadata(profileview.Info(&m.snapshot, m.name), width)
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
	fields := &m.profileDialogs.fields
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
		card := notice.Card(*item, options.noticeView(), width, max(1, min(4, m.height-13)), true)
		footer = layout.Block{Lines: strings.Split(card.Content, "\n"), Targets: card.Targets}
	} else if m.failure != "" && m.profileDialogs.fields.invalid == "" {
		footer.Lines = append(footer.Lines, theme.Render(layout.Crop(m.failure, width), theme.Error, modalBackground, false))
	} else if m.busy && !m.importingProfile() {
		footer.Lines = append(footer.Lines, theme.Render(layout.Crop(m.spinner.View()+" "+m.progressLabel(m.message), width), theme.Accent, modalBackground, false))
	}

	var buttons []widget.ButtonSpec
	for _, action := range m.profileFormActions() {
		id, label := profileCreateFieldID(action.field), m.tr(action.label)
		button := m.dialogAction(id, label, widget.ButtonSecondary)
		if action.field == profileCreateSave {
			button.Options.Kind = widget.ButtonPrimary
			button.Options.Busy = m.busy
			button.Options.Disabled = m.quitting
		} else if action.field == profileCreateCancel && m.importingProfile() {
			button.Options.Disabled = m.quitting
		}
		buttons = append(buttons, button)
	}
	footer.Append(widget.FooterButtons(width, buttons...))
	return footer
}
