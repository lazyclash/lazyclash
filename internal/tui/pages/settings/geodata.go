package settings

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
