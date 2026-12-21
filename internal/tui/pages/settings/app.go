package settings

import (
	"cmp"

	"github.com/nelvko/lazyclash/internal/buildinfo"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const (
	SubscriptionsID = "settings.subscriptionsGroup"
	DelayID         = "settings.delayGroup"
	AdvancedID      = "settings.advanced"
	AboutID         = "settings.about"
)

func Interface(o Options, width int) Card {
	tr := o.Locale.T
	link := func(id, label, value string) settingsRow {
		return settingsRow{
			label: tr(label), value: layout.Clean(value), control: settingsLink, rightAlign: true,
			actions: []action{{id: id, label: o.Icons.Glyph(settingsDetailChevron), enabled: !o.Busy}},
		}
	}

	hints := o.switchRow("key-hints.toggle", tr("dashboard.interface.keyHints"))
	hints.tip = layout.Tooltip{Owner: "key-hints.toggle", Text: tr("settings.keyHints.tooltip")}
	theme := settingsSelectRow(o, "settings.theme", tr("settings.theme"))
	if o.Theme == preferences.ThemeAuto {
		effective := components.Select{Items: ThemeItems(o.Locale), Value: o.EffectiveTheme}
		theme.inlineNote = tr("settings.themeAuto", effective.Label())
	}

	icons := settingsSelectRow(o, "settings.iconStyle", tr("settings.iconStyle"))
	icons.tip = layout.Tooltip{Owner: "settings.iconStyle", Text: tr("settings.iconStyle.tooltip")}

	return settingsSection(o, width, "settings.interface", []settingsRow{
		settingsSelectRow(o, "settings.language", tr("dashboard.language.title")),
		settingsSelectRow(o, "settings.startPage", tr("settings.startPage")),
		theme, icons, hints,
		link("editor.configure", "settings.editor", cmp.Or(o.EditorCommand, o.EffectiveEditorCommand, tr("editor.none"))),
		link("network", "settings.downloadSettings", tr("wizard.method."+cmp.Or(o.DownloadMethod, download.MethodDirect))),
		link(AdvancedID, AdvancedID, ""),
		{label: tr("about.title"), control: settingsLink, rightAlign: true,
			actions: []action{{id: AboutID, label: layout.Clean(buildinfo.DisplayVersion()) + " " + o.Icons.Glyph(settingsDetailChevron), enabled: !o.Busy}}},
	})
}
