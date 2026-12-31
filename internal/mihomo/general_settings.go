package mihomo

import (
	"cmp"
	"maps"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
)

// GeneralSettings contains only the fields owned by this instance. Other
// general settings follow the normal source, global and profile YAML layers.
type GeneralSettings struct {
	IPv6              string `json:"ipv6"`
	UnifiedDelay      string `json:"unified_delay"`
	LogLevel          string `json:"log_level"`
	GeoAutoUpdate     string `json:"geo_auto_update"`
	GeoUpdateInterval string `json:"geo_update_interval"`
}

func DefaultGeneralSettings() GeneralSettings {
	return GeneralSettings{
		IPv6: "on", UnifiedDelay: "off", LogLevel: "info",
		GeoAutoUpdate: "off", GeoUpdateInterval: "24",
	}
}

// resolveApplied fills unset selections from the verified generation that was
// actually deployed. Its profile may since have been edited or refreshed.
func (s GeneralSettings) resolveApplied(decode func(any) error) (GeneralSettings, error) {
	if s.validate() == nil {
		return s, nil
	}
	defaults := DefaultGeneralSettings()
	applied := struct {
		IPv6              bool   `yaml:"ipv6"`
		UnifiedDelay      bool   `yaml:"unified-delay"`
		LogLevel          string `yaml:"log-level"`
		GeoAutoUpdate     bool   `yaml:"geo-auto-update"`
		GeoUpdateInterval int    `yaml:"geo-update-interval"`
	}{
		IPv6: defaults.IPv6 == "on", LogLevel: defaults.LogLevel, GeoUpdateInterval: 24,
	}
	if err := decode(&applied); err != nil {
		return s, invalidGeneralSetting()
	}
	// With a nonpositive interval Mihomo does not register an updater.
	if applied.GeoUpdateInterval <= 0 {
		applied.GeoAutoUpdate = false
		applied.GeoUpdateInterval = 24
	}
	if s.IPv6 == "" || s.IPv6 == "inherit" {
		s.IPv6 = toggleValue(applied.IPv6)
	}
	if s.UnifiedDelay == "" || s.UnifiedDelay == "inherit" {
		s.UnifiedDelay = toggleValue(applied.UnifiedDelay)
	}
	s.LogLevel = cmp.Or(s.LogLevel, strings.ToLower(applied.LogLevel))
	s.GeoAutoUpdate = cmp.Or(s.GeoAutoUpdate, toggleValue(applied.GeoAutoUpdate))
	s.GeoUpdateInterval = cmp.Or(s.GeoUpdateInterval, strconv.Itoa(applied.GeoUpdateInterval))
	return s, s.validate()
}

func toggleValue(enabled bool) string {
	if enabled {
		return "on"
	}
	return "off"
}

// GeoSchedule is edited and published as a unit. Turning updates off keeps
// the last saved interval for the next time they are enabled.
type GeoSchedule struct {
	Enabled  bool
	Interval string
}

func (s GeneralSettings) GeoSchedule() GeoSchedule {
	return GeoSchedule{Enabled: s.GeoAutoUpdate == "on", Interval: s.GeoUpdateInterval}
}

func (s GeneralSettings) WithGeoSchedule(schedule GeoSchedule) (GeneralSettings, error) {
	next := s
	next.GeoAutoUpdate = toggleValue(schedule.Enabled)
	if schedule.Enabled {
		next.GeoUpdateInterval = canonicalInterval(schedule.Interval)
	}
	if err := next.validate(); err != nil {
		return s, err
	}
	return next, nil
}

// With validates a single edit and keeps all unrelated selections.
func (s GeneralSettings) With(key, value string) (GeneralSettings, error) {
	next := s
	switch key {
	case "ipv6":
		next.IPv6 = value
	case "unified-delay":
		next.UnifiedDelay = value
	case "log-level":
		next.LogLevel = value
	case "geo-auto-update":
		next.GeoAutoUpdate = value
	case "geo-update-interval":
		next.GeoUpdateInterval = canonicalInterval(value)
	default:
		return s, invalidGeneralSetting()
	}
	if err := next.validate(); err != nil {
		return s, err
	}
	return next, nil
}

func invalidGeneralSetting() error {
	return diag.New("diagnostic.settings.coreOption", "invalid Mihomo general setting or value")
}

func (s GeneralSettings) validate() error {
	for _, value := range [...]string{s.IPv6, s.UnifiedDelay, s.GeoAutoUpdate} {
		if value != "on" && value != "off" {
			return invalidGeneralSetting()
		}
	}
	n, err := strconv.ParseUint(s.GeoUpdateInterval, 10, 63)
	if err != nil || n == 0 || n > uint64(math.MaxInt64/time.Hour) {
		return invalidGeneralSetting()
	}
	switch s.LogLevel {
	case "silent", "error", "warning", "info", "debug":
		return nil
	default:
		return invalidGeneralSetting()
	}
}

// Go's decimal parser and Mihomo's integer settings treat leading zeros as
// insignificant. Keep one representation so repeating an edit is a no-op.
func canonicalInterval(value string) string {
	if n, err := strconv.ParseUint(value, 10, 63); err == nil {
		return strconv.FormatUint(n, 10)
	}
	return value
}

// WithGeneralSettings updates the deployed YAML even when its original inputs
// are unavailable.
func WithGeneralSettings(raw []byte, s GeneralSettings) ([]byte, error) {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	if err := s.apply(cfg, s.fields()); err != nil {
		return nil, err
	}
	return cfg.encode()
}

func (s GeneralSettings) fields() map[string]any {
	interval, _ := strconv.Atoi(s.GeoUpdateInterval)
	return map[string]any{
		ipv6Key: s.IPv6 == "on", "unified-delay": s.UnifiedDelay == "on",
		"log-level": s.LogLevel, "geo-auto-update": s.GeoAutoUpdate == "on",
		"geo-update-interval": interval,
	}
}

func (s GeneralSettings) apply(cfg, fields map[string]any) error {
	if err := s.validate(); err != nil {
		return err
	}
	maps.Copy(cfg, fields)
	return nil
}
