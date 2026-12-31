package mihomo

import (
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
)

// ParseTUNSettingsYAML replaces the explicit choices. Omitted fields revert to
// core defaults, even if a subscription or an override supplies those fields.
func ParseTUNSettingsYAML(text string) (TUNSettings, error) {
	settings, _, err := decodeTUNSettings(text)
	return settings, err
}

func decodeTUNSettings(text string) (TUNSettings, *yaml.Node, error) {
	cfg, doc, err := decodeConfigWithNode([]byte(text))
	if err != nil {
		return TUNSettings{}, nil, err
	}
	root := doc.Content[0]
	fields, ok := cfg["tun"].(map[string]any)
	if !ok || len(root.Content) != 2 || root.Content[0].Value != "tun" ||
		root.Content[1].Kind != yaml.MappingNode || root.Content[1].ShortTag() != "!!map" || !standardYAMLTags(doc) {
		return TUNSettings{}, nil, diag.New("diagnostic.settings.tunYAML", "Enter one YAML document with only a tun mapping. Use tun: {} for defaults.")
	}

	var next TUNSettings
	section := root.Content[1]
	for i := 0; i < len(section.Content); i += 2 {
		name := section.Content[i]
		key := name.Value
		// Never echo unknown keys, pasted values or raw parser errors.
		switch {
		case key == "enable":
			return TUNSettings{}, nil, diag.New("diagnostic.settings.tunSwitch", "Use the TUN switch to change tun.enable.")
		case slices.Contains(tunExcludeAliases[:], key):
			return TUNSettings{}, nil, diag.New("diagnostic.settings.tunAlias", "Use tun.route-exclude-address for both IPv4 and IPv6 subnets.")
		case name.Kind != yaml.ScalarNode || name.ShortTag() != "!!str" || !slices.Contains(TUNSettingKeys(), key):
			return TUNSettings{}, nil, diag.New("diagnostic.settings.tunAdvanced", "Only form fields are editable here. Check line %d. Use global or profile overrides for advanced options.", name.Line)
		}
		value := fields[key]
		if !validTUNYAMLType(key, value) {
			return TUNSettings{}, nil, diag.New("diagnostic.settings.tunValue", "Check the type and format of tun.%s on line %d.", key, name.Line)
		}
		next, err = next.With(key, TUNFieldText(value))
		if err != nil {
			switch key {
			case "stack":
				return TUNSettings{}, nil, diag.New("diagnostic.settings.tunStack", "Use mips, mixed, system or gvisor for tun.stack on line %d.", name.Line)
			case "dns-mode":
				return TUNSettings{}, nil, diag.New("diagnostic.settings.tunDNSMode", "Use disabled, native or hijack for tun.dns-mode on line %d. Remove the key for auto.", name.Line)
			}
			return TUNSettings{}, nil, diag.New("diagnostic.settings.tunField", "Check tun.%s on line %d. %w", key, name.Line, err)
		}
	}
	return next, doc, nil
}

// The form accepts comma-separated lists and clears empty inputs. YAML must
// use typed values and one string per list item so nothing is silently split.
func validTUNYAMLType(key string, value any) bool {
	switch key {
	case "device", "stack", "dns-mode":
		s, ok := value.(string)
		return ok && s != "" && strings.TrimSpace(s) == s
	case "mtu":
		_, ok := value.(int)
		return ok
	case "dns-hijack", "route-exclude-address":
		items, ok := value.([]any)
		for _, item := range items {
			s, valid := item.(string)
			if !valid || s == "" || strings.TrimSpace(s) != s || strings.ContainsAny(s, ",，\n") {
				return false
			}
		}
		return ok
	default:
		_, ok := value.(bool)
		return ok
	}
}

// YAMLText shows only instance choices, never live values, the switch or
// upstream YAML. The previous source belongs to the open editor only.
func (s TUNSettings) YAMLText(previous string) (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	var before TUNSettings
	section := &yaml.Node{Kind: yaml.MappingNode}
	var document any = configDocument{"tun": section}
	if previous != "" {
		saved, doc, err := decodeTUNSettings(previous)
		if err != nil {
			return "", err
		}
		if s.Equal(saved) {
			return previous, nil
		}
		before, document, section = saved, doc, doc.Content[0].Content[1]
		if len(section.Content) == 0 {
			section.Style = 0
		}
	}
	values := make(map[string]any)
	var changed []string
	for _, key := range TUNSettingKeys() {
		value := s.SavedValue(key)
		if !reflect.DeepEqual(value, before.SavedValue(key)) {
			changed = append(changed, key)
			if value != nil {
				values[key] = value
			}
		}
	}
	if err := patchConfigFields(section, values, changed); err != nil {
		return "", err
	}
	raw, err := encodeConfigYAML(document)
	if err == nil && previous != "" {
		// An alias may have lost its anchor when a field was replaced.
		if check, e := ParseTUNSettingsYAML(string(raw)); e != nil || !s.Equal(check) {
			return s.YAMLText("")
		}
	}
	return string(raw), err
}
