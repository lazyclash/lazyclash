package settings

import "github.com/charmbracelet/x/ansi"

const GeoID = "settings.geoMaintenance"
const GeoManagerID = "settings.geoManager"

// GeoAction identifies the same operation on the button and in the footer.
func GeoAction(active, pending bool) string {
	switch {
	case active && pending:
		return "geo.action.stopWaiting"
	case pending:
		return "geo.action.cancelPreparation"
	case active:
		return "geo.action.update"
	default:
		return "geo.action.prepare"
	}
}

func geoMaintenanceRow(o Options, width int) settingsRow {
	s := o.Snapshot.Service
	pending := o.PendingOperation == GeoID
	available := s.State == "active" && s.Active || !s.Active && s.PID == 0 && (s.State == "inactive" || s.State == "failed")
	label := o.Locale.T(GeoAction(s.Active, pending))
	enabled := o.Snapshot.Installed && (pending || !o.Busy && available)
	manage := action{id: GeoManagerID, label: o.Locale.T("geo.manage"), enabled: o.Snapshot.Installed && !o.Busy}
	if !pending && ansi.StringWidth(label)+ansi.StringWidth(manage.label)+9 > width {
		manage.label += " " + o.Icons.Glyph(settingsDetailChevron)
		return settingsRow{label: o.Locale.T("settings.geoGroup"), control: settingsLink, actions: []action{manage}}
	}
	actions := []action{{id: GeoID, label: label, enabled: enabled}}
	if !pending {
		actions = append([]action{manage}, actions...)
	}
	return settingsRow{label: o.Locale.T("settings.geoGroup"), control: settingsTrailing,
		actions: actions}
}
