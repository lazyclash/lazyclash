package settings

import (
	"cmp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const settingsDetailChevron = "❯"

type settingsControl uint8

const (
	settingsInline settingsControl = iota
	settingsTrailing
	settingsSelect
	settingsSwitch
	settingsLink
	settingsReadOnly
	settingsAddress
	settingsGroup
	settingsTabStrip
)

type settingsRow struct {
	label, value, note string
	inlineNote         string
	color, noteColor   string
	actions            []action
	control            settingsControl
	switchValue        components.Switch
	selector           components.Select
	selectWidth        int
	tip                layout.Tooltip
	rightAlign         bool // Keep the current value at the trailing edge when the label wraps.
}

func ThemeItems(locale i18n.Localizer) []components.MenuItem {
	return []components.MenuItem{
		{ID: preferences.ThemeAuto, Label: locale.T("settings.theme.auto")},
		{ID: preferences.ThemeLight, Label: locale.T("settings.theme.light")},
		{ID: preferences.ThemeDark, Label: locale.T("settings.theme.dark")},
	}
}

func (o Options) Select(id string) components.Select {
	switch id {
	case "settings.language":
		return components.Select{Layout: components.SelectColumn, Value: cmp.Or(o.LanguagePreference, i18n.Auto), Items: []components.MenuItem{
			{ID: i18n.Auto, Label: o.Locale.T("language.auto")},
			{ID: i18n.English, Label: i18n.EnglishName},
			{ID: i18n.Chinese, Label: i18n.ChineseName},
		}}
	case "settings.startPage":
		pages := preferences.StartPages()
		items := make([]components.MenuItem, len(pages))
		for i, page := range pages {
			items[i] = components.MenuItem{ID: page, Label: o.Locale.T("dashboard.page." + page)}
		}
		return components.Select{Layout: components.SelectColumn, Items: items, Value: cmp.Or(o.StartPage, preferences.StartPageOverview)}
	case "settings.theme":
		return components.Select{Layout: components.SelectColumn, Items: ThemeItems(o.Locale), Value: cmp.Or(o.Theme, preferences.ThemeDark)}
	case "settings.logLevel":
		return components.Select{Layout: components.SelectColumn, Items: coreLogLevelItems, Value: o.Snapshot.CoreSettings.LogLevel}
	case "settings.geodataLoader":
		return components.Select{Layout: components.SelectColumn, Value: o.Snapshot.CoreSettings.GeodataLoader, Items: []components.MenuItem{
			{ID: "memconservative", Label: o.Locale.T("settings.loaderMemory")},
			{ID: "standard", Label: o.Locale.T("settings.loaderStandard")},
		}}
	case "settings.findProcessMode":
		return components.Select{Layout: components.SelectColumn, Value: o.Snapshot.CoreSettings.FindProcessMode, Items: []components.MenuItem{
			{ID: "strict", Label: o.Locale.T("settings.processAsNeeded")},
			{ID: "always", Label: o.Locale.T("settings.processAlways")},
			{ID: "off", Label: o.Locale.T("settings.processOff")},
		}}
	}
	return components.Select{}
}

func settingsSelectRow(o Options, id, label string) settingsRow {
	return settingsRow{label: label, control: settingsSelect, selector: o.Select(id), rightAlign: true, actions: []action{
		{id: id, enabled: !o.Busy},
	}}
}

// Measure every option, so changing a value cannot move its neighbours.
func selectColumnWidth(rows []settingsRow) int {
	width := 0
	for _, row := range rows {
		switch row.control {
		case settingsGroup, settingsTabStrip:
			return width
		case settingsSelect:
			width = max(width, row.selector.CompactWidth())
		}
	}
	return width
}

func (o Options) switchRow(id, label string) settingsRow {
	control, _ := o.Switch(id)
	return settingsRow{label: label, control: settingsSwitch, switchValue: control,
		actions: []action{{id: id, enabled: control.Enabled()}}}
}

func (o Options) group(id string) settingsRow {
	return settingsRow{label: o.Locale.T(id), control: settingsGroup}
}

// Keep keyboard focus distinct from both the card and the inactive rail in ANSI 256.
func (o Options) markSettingsRow() bool {
	return o.Monochrome || o.EffectiveTheme == preferences.ThemeLight
}

// Navigation, hints and tooltips use the logical focus even when the settings
// control itself has no visible focus indicator.
func (o Options) settingsControlAppearance() Options {
	if o.PlainButtons || o.Monochrome || o.Dim || o.OpenSelect != "" || o.Number != nil {
		o.Hover = ""
	}
	if o.PointerFocus || o.OpenSelect == o.Focus {
		o.Focus = ""
	}
	return o
}

func settingsSection(o Options, width int, id string, rows []settingsRow) Card {
	o = o.settingsControlAppearance()
	inset := min(2, max(0, (width-1)/2))
	inner := max(1, width-2*inset)
	padding := strings.Repeat(" ", inset)
	blank := theme.Render(strings.Repeat(" ", width), theme.Foreground, theme.Panel, o.Dim)
	b := Card{id: id, Block: layout.Block{Lines: []string{blank}}}
	header := lipgloss.NewStyle().Bold(true).Render(o.Locale.T(id))
	for _, line := range strings.Split(layout.Wrap(header, inner), "\n") {
		b.Lines = append(b.Lines, theme.Render(padding+layout.Pad(line, inner)+padding, theme.Foreground, theme.Panel, o.Dim))
	}

	labelColumn := 0
	for _, row := range rows {
		labelColumn = max(labelColumn, ansi.StringWidth(row.label))
	}
	grouped := len(rows) > 0 && (rows[0].control == settingsGroup || rows[0].control == settingsTabStrip)
	rowIndent := 0
	if grouped && width >= 44 {
		rowIndent = 2
	}
	selectWidth := 0
	for i, row := range rows {
		heading := row.control == settingsGroup || row.control == settingsTabStrip
		if heading {
			selectWidth = 0
		} else if row.control == settingsSelect {
			if selectWidth == 0 {
				selectWidth = min(inner-rowIndent, selectColumnWidth(rows[i:]))
			}
			row.selectWidth = selectWidth
		}
		if i == 0 && !grouped {
			b.Lines = append(b.Lines, blank)
		} else if i == 0 || rows[i-1].control != settingsTabStrip {
			// The tab strip already ends with a full row for its divider.
			priority := beforeHeading
			if !heading {
				priority = gapBetween(rows[i-1].control, row.control)
			}
			b.gaps = append(b.gaps, cardGap{len(b.Lines), priority})
		}
		if row.control == settingsTabStrip {
			b.Append(settingsTabs(o, width, inset))
			continue
		}
		if row.control == settingsGroup {
			for _, line := range strings.Split(layout.Wrap(row.label, inner), "\n") {
				b.Lines = append(b.Lines, theme.Render(padding+layout.Pad(line, inner)+padding, theme.Accent, theme.Panel, o.Dim))
			}
			continue
		}
		focused, hovered := false, false
		for _, action := range row.actions {
			// Only links have a full-row hit area. Other controls paint their own hover.
			if row.control == settingsLink && action.enabled && o.Hover == action.id {
				hovered = true
			}
			if o.Focus == action.id && (action.enabled || row.switchValue.Pending) {
				focused = true
			}
		}
		surface := theme.Panel
		switch {
		case focused && !o.markSettingsRow():
			surface = theme.SettingsRowHighlight
		case hovered && !focused:
			surface = theme.SettingsRowHover
		}
		item := renderSettingsRow(o, row, inner-rowIndent, min(28, labelColumn), surface)
		for y, line := range item.Lines {
			prefix := padding
			if y == 0 && focused && (o.markSettingsRow() || row.control == settingsLink) && inset > 0 {
				marker := components.IconFocus
				if o.EffectiveTheme == preferences.ThemeLight {
					marker = theme.Render(marker, theme.Focus, surface, o.Dim)
				}
				prefix = marker + padding[1:]
			}
			item.Lines[y] = theme.Render(prefix+layout.Pad(strings.Repeat(" ", rowIndent)+line, inner)+padding, theme.Foreground, surface, o.Dim)
		}
		for j := range item.Targets {
			hit := &item.Targets[j]
			// Keep the help icon ahead of the full-row link for pointer events.
			if row.control == settingsLink && !hit.TooltipOnly() && hit.InputWidth == 0 {
				*hit = layout.Region{ID: hit.ID, W: width, H: len(item.Lines)}
			} else {
				hit.X += inset + rowIndent
			}
		}
		if !o.PlainButtons && !o.Monochrome && !o.Dim && surface != theme.Panel {
			b.rows = append(b.rows, layout.RowArea{
				Region:  layout.Region{Y: len(b.Lines), W: width, H: len(item.Lines)},
				Surface: surface,
			})
		}
		b.Append(item)
	}
	b.Lines = append(b.Lines, blank)
	b.measureSpacing()
	return b
}

func renderSettingsRow(o Options, row settingsRow, inner, labelColumn int, surface string) layout.Block {
	if o.Number != nil && len(row.actions) == 1 && row.actions[0].id == o.Number.ID {
		return o.Number.row(row.label, inner, surface, o.Dim)
	}
	var b layout.Block
	style := func(s, color string) string { return theme.Render(s, color, surface, o.Dim) }
	addText := func(s, color string) {
		for _, line := range strings.Split(layout.Wrap(s, inner), "\n") {
			b.Lines = append(b.Lines, style(line, color))
		}
	}
	addTrailingLine := func(line, ink string) {
		line = layout.Crop(line, inner)
		b.Lines = append(b.Lines, style(strings.Repeat(" ", max(0, inner-ansi.StringWidth(line)))+line, ink))
	}
	addTrailingValue := func(value, ink string) {
		for line := range strings.SplitSeq(ansi.Hardwrap(value, inner, true), "\n") {
			addTrailingLine(line, ink)
		}
	}
	color := row.color
	if color == "" {
		color = theme.Muted
	}
	if row.tip.Text != "" {
		hover := o.Hover
		if row.control == settingsReadOnly {
			hover = ""
		}
		b = components.TooltipLabel(row.tip, row.label, surface, inner, hover, o.Dim, o.Tooltips)
	} else if row.label != "" {
		addText(row.label, theme.Foreground)
	}
	if row.control == settingsLink && len(row.actions) == 1 && ansi.StringWidth(row.actions[0].label) > inner {
		action := row.actions[0]
		ink := cmp.Or(row.color, theme.Foreground)
		if action.enabled {
			b.Targets = append(b.Targets, layout.Region{ID: action.id, W: inner, H: 1})
		} else {
			ink = theme.Disabled
		}
		addTrailingValue(action.label, ink)
		return b
	}
	// A shared label column keeps values close to their names on wide cards.
	// Long labels, values and action groups flow below instead of truncating.
	valueWithAction := (row.control == settingsTrailing || row.control == settingsAddress) && row.rightAlign && row.value != ""
	if row.value != "" && row.control != settingsLink && !valueWithAction {
		valueWidth := ansi.StringWidth(row.value)
		column := labelColumn + 2
		if row.control == settingsReadOnly {
			column = inner - valueWidth
		}
		if len(b.Lines) == 1 && ansi.StringWidth(b.Lines[0])+2 <= column && column+valueWidth <= inner {
			gap := column - ansi.StringWidth(b.Lines[0])
			b.Lines[0] += style(strings.Repeat(" ", gap), theme.Foreground) + style(row.value, color)
		} else if row.rightAlign {
			addTrailingValue(row.value, color)
		} else {
			addText(row.value, color)
		}
	}
	if len(row.actions) > 0 {
		var values []string
		var selectHit layout.Region
		total := 0
		var buttons []components.ButtonSpec
		if row.control == settingsTrailing {
			room := inner - ansi.StringWidth(row.label) - 2
			if valueWithAction {
				room -= ansi.StringWidth(row.value) + 1
			}
			for _, action := range row.actions {
				buttons = append(buttons, components.ButtonSpec{Label: action.label, Options: o.button(action.id, action.primary, surface)})
			}
			buttons = components.FitButtons(room, buttons...)
		}
		for i, action := range row.actions {
			var options components.ButtonOptions
			if len(buttons) > 0 {
				options = buttons[i].Options
			} else {
				options = o.button(action.id, action.primary, surface)
			}
			options.Disabled = !action.enabled
			// One row marker suffices for a single control. When actions share
			// a row, mark the focused action as well.
			if o.markSettingsRow() && len(row.actions) == 1 {
				options.Focused = false
			}
			var face string
			switch row.control {
			case settingsSelect:
				face, selectHit = row.selector.Render(action.id, options, o.OpenSelect == action.id, row.selectWidth)
			case settingsLink:
				ink := cmp.Or(row.color, theme.Foreground)
				if !action.enabled {
					ink = theme.Disabled
				}
				caption := action.label
				if row.value != "" {
					// Keep the arrow visible when a command is too long for the row.
					suffixWidth := 1 + ansi.StringWidth(caption)
					room := inner - ansi.StringWidth(row.label) - 2
					if room <= suffixWidth {
						room = inner
					}
					if preview := layout.Crop(row.value, room-suffixWidth); preview != "" {
						caption = preview + " " + caption
					}
				}
				face = style(caption, ink)
			case settingsAddress:
				options.Kind, options.Compact = components.ButtonIcon, true
				face = components.Button(action.label, options)
			case settingsSwitch:
				switchStyle := o.switchOptions(action.id, surface)
				switchStyle.Focused = options.Focused
				face = row.switchValue.View(switchStyle)
			default:
				face = components.Button(action.label, options)
			}
			value := layout.Crop(face, inner)
			values = append(values, value)
			total += ansi.StringWidth(value)
		}
		// Keep the value and its actions together at the trailing edge when they fit.
		prefix := ""
		if valueWithAction {
			value, gap := row.value, 1
			if row.control == settingsAddress {
				lines := termtext.WrapProxyAddress(value, inner)
				for _, line := range lines[:len(lines)-1] {
					addTrailingLine(line, color)
				}
				value, gap = lines[len(lines)-1], 0
			}
			if w := ansi.StringWidth(value) + gap; w+total <= inner {
				prefix = style(value+strings.Repeat(" ", gap), color)
				total += w
			} else {
				addTrailingValue(value, color)
			}
		}
		x := 0
		inlineNoteShown := false
		if len(b.Lines) == 1 {
			used := ansi.StringWidth(b.Lines[0])
			available := inner - used - total
			if row.inlineNote != "" {
				note := " · " + row.inlineNote
				width := ansi.StringWidth(note)
				if width+2 <= available {
					b.Lines[0] += style(note, color)
					used, available = used+width, available-width
					inlineNoteShown = true
				}
			}
			gap := labelColumn + 2 - used
			switch {
			case row.control != settingsInline:
				gap = max(2, available)
			case row.value != "":
				gap = 1
			}
			if gap > 0 && gap <= available {
				b.Lines[0] += style(strings.Repeat(" ", gap), theme.Foreground)
				x = used + gap
			}
		}
		if x == 0 {
			b.Blank()
			if row.rightAlign {
				if total > inner {
					total = ansi.StringWidth(values[0])
				}
				x = inner - total
				b.Lines[len(b.Lines)-1] = style(strings.Repeat(" ", x), theme.Foreground)
			}
		}
		b.Lines[len(b.Lines)-1] += prefix
		x += ansi.StringWidth(prefix)
		for i, action := range row.actions {
			w := ansi.StringWidth(values[i])
			if x+w > inner {
				b.Blank()
				x = 0
				if row.rightAlign {
					x = inner - w
					b.Lines[len(b.Lines)-1] = style(strings.Repeat(" ", x), theme.Foreground)
				}
			}
			if action.enabled {
				hit := layout.Region{ID: action.id, X: x, Y: len(b.Lines) - 1, W: w, H: 1, SelectRight: row.control == settingsSelect && x > 0}
				switch row.control {
				case settingsSelect:
					hit.HoverInset = selectHit.HoverInset
				case settingsSwitch:
					hit.Switch, hit.HoverInset = true, 2 // Skip the keyboard focus marker and its gap.
				case settingsTrailing, settingsInline:
					hit.HoverInset = 2
				}
				// Keep the credential warning available across the entire copy target.
				if o.Tooltips {
					if row.tip.Text == "" && row.inlineNote != "" && !inlineNoteShown {
						hit.Tooltip = layout.Tooltip{Owner: action.id, Text: row.inlineNote, OnFocus: true}
					} else if action.id == "settings.copyProxyAddress" {
						hit.Tooltip = layout.Tooltip{Owner: action.id, Text: o.Locale.T(CopyAddressHint(o.Snapshot.RuntimeSettings.ProxyUserCount, "tooltip.copy")), OnFocus: true}
					}
				}
				b.Targets = append(b.Targets, hit)
			}
			b.Lines[len(b.Lines)-1] += values[i]
			x += w
		}
	}
	if row.note != "" {
		addText(row.note, cmp.Or(row.noteColor, color))
	}
	return b
}
