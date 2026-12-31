package networkview

import (
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// The label "auto" represents an omitted dns-mode. It is never written to YAML.
const UnsetDNSMode = "auto"

// TUNValue formats managed values for both the save review and YAML preview.
func TUNValue(locale i18n.Localizer, key string, value any) string {
	if value == nil {
		if key == "dns-mode" {
			return UnsetDNSMode
		}
		label := locale.T("tun.settings.coreDefault")
		if fallback := (mihomo.TUNSettings{}).Value(key); fallback != nil {
			return label + " (" + tunFieldText(fallback) + ")"
		}
		return label
	}
	return tunFieldText(value)
}

func tunFieldText(value any) string {
	if text := layout.Clean(mihomo.TUNFieldText(value)); text != "" {
		return text
	}
	return "[]"
}
