package settings

import (
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
)

type coreBoolSetting struct {
	key, current string
}

func coreBool(s mihomo.GeneralSettings, id string) coreBoolSetting {
	switch id {
	case "settings.geoAutoUpdate":
		return coreBoolSetting{"geo-auto-update", s.GeoAutoUpdate}
	case "settings.storeFakeIP":
		return coreBoolSetting{"profile.store-fake-ip", s.StoreFakeIP}
	case "settings.ipv6":
		return coreBoolSetting{"ipv6", s.IPv6}
	case "settings.unifiedDelay":
		return coreBoolSetting{"unified-delay", s.UnifiedDelay}
	case "settings.tcpConcurrent":
		return coreBoolSetting{"tcp-concurrent", s.TCPConcurrent}
	case "settings.etagSupport":
		return coreBoolSetting{"etag-support", s.ETagSupport}
	}
	return coreBoolSetting{}
}

// IsSwitchSave identifies switches that hold the foreground job while saving.
// The key hints preference has its own independent pending state.
func IsSwitchSave(id string) bool {
	return id == AutostartID || coreBool(mihomo.GeneralSettings{}, id).key != ""
}

func (o Options) Switch(id string) (components.Switch, bool) {
	if id == "key-hints.toggle" {
		return components.Switch{On: !o.HideKeyHints, Pending: o.KeyHintsPending}, true
	}
	s := o.Snapshot
	control := components.Switch{Disabled: o.Busy || o.StateUnavailable || !s.Installed, Pending: o.PendingOperation == id}
	switch id {
	case AutostartID:
		control.On = s.Service.Enabled
		control.Disabled = control.Disabled || corestatus.StopIssue(s, o.Locale) != "" || !AutostartKnown(s)
		// A user unit can still be disabled after linger is revoked.
		if userSystemd(s) && !control.On && !s.Service.LingerKnown {
			control.Disabled = true
		}
	default:
		setting := coreBool(s.CoreSettings, id)
		if setting.key == "" {
			return components.Switch{}, false
		}
		control.On = setting.current == "on"
		control.Disabled = control.Disabled || (setting.current != "on" && setting.current != "off") || (id == "settings.ipv6" && s.TUN)
	}
	return control, true
}

// ToggleEdit translates a switch's displayed value into a Mihomo setting.
func ToggleEdit(settings mihomo.GeneralSettings, id string, on bool) (key, current, value string) {
	option := coreBool(settings, id)
	value = "off"
	if on {
		value = "on"
	}
	return option.key, option.current, value
}
