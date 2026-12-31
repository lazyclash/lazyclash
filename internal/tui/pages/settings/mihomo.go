package settings

import (
	"strconv"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

var (
	coreLogLevelItems = coreValueItems("debug", "info", "warning", "error", "silent")
)

func coreValueItems(values ...string) []widget.MenuItem {
	items := make([]widget.MenuItem, len(values))
	for i, value := range values {
		items[i] = widget.MenuItem{ID: value, Label: value}
	}
	return items
}

const (
	AllowLANToggleID    = "settings.allowLAN.toggle"
	DNSOverrideToggleID = "settings.dnsOverride.toggle"
	GlobalOverrideID    = "settings.globalOverride"
)

func Mihomo(o Options, width int) Card {
	if !o.Snapshot.Installed {
		return Card{}
	}
	return settingsSection(o, width, "settings.mihomo", coreSettingsRows(o))
}

func proxyPortSummary(runtime app.RuntimeSettings, locale i18n.Localizer) string {
	listeners := runtime.SupportedListeners()
	for _, port := range []int{runtime.MixedPort, listeners.HTTPPort, listeners.SOCKSPort} {
		if port > 0 && port <= 65535 {
			return strconv.Itoa(port)
		}
	}
	// Transparent listeners aren't interchangeable with a regular proxy.
	if port := listeners.RedirPort; port > 0 && port <= 65535 {
		return "Redirect " + strconv.Itoa(port)
	}
	if port := listeners.TProxyPort; port > 0 && port <= 65535 {
		return "TProxy " + strconv.Itoa(port)
	}
	return locale.T("settings.portsDisabled")
}

func coreSettingsRows(o Options) []settingsRow {
	tr, s := o.Locale.T, o.Snapshot
	enabled := s.Installed && !o.Busy && !o.StateUnavailable
	link := func(id, label, value string) settingsRow {
		if value != "" {
			value += " "
		}
		return settingsRow{label: tr(label), control: settingsLink, actions: []action{
			{id: id, label: value + o.Icons.Glyph(settingsDetailChevron), enabled: enabled},
		}}
	}
	withTip := func(row settingsRow, hint string) settingsRow {
		row.tip = layout.Tooltip{Owner: row.actions[0].id, Text: tr(hint), HasConfigKey: true}
		return row
	}
	configSwitch := func(id, toggleID string) settingsRow {
		row := o.switchRow(toggleID, tr(id))
		row.configAction = id
		gear := action{id: id, label: o.Icons.Glyph(widget.IconAdjust), enabled: enabled}
		row.actions = append([]action{gear}, row.actions...)
		row = withTip(row, id+".tooltip")
		if o.Focus == toggleID {
			row.tip.Owner = toggleID
		}
		return row
	}
	external := tr("dashboard.control.off")
	if s.RuntimeSettings.ExternalControlEnabled() {
		external = tr("dashboard.control.on")
	}
	rows := []settingsRow{
		link("runtime-settings", "settings.proxyPorts", proxyPortSummary(s.RuntimeSettings, o.Locale)),
		configSwitch("settings.allowLAN", AllowLANToggleID),
		configSwitch("settings.dnsOverride", DNSOverrideToggleID),
		withTip(o.switchRow("settings.ipv6", tr("settings.ipv6")), "settings.ipv6.tooltip"),
		withTip(o.switchRow("settings.unifiedDelay", tr("settings.unifiedDelay")), "settings.unifiedDelay.tooltip"),
		settingsSelectRow(o, "settings.logLevel", tr("settings.logLevel")),
		withTip(link("settings.externalControl", "settings.externalControl", external), "settings.externalControl.tooltip"),
		link(GeoManagerID, "settings.geoGroup", ""),
		link(GlobalOverrideID, "customization.global_menu", ""),
	}
	for i, row := range rows {
		if o.StateUnavailable {
			rows[i] = settingsRow{label: row.label, tip: row.tip, value: "—", control: settingsReadOnly}
		}
		rows[i].rightAlign = true
	}
	return rows
}
