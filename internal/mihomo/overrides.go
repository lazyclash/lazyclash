package mihomo

import (
	"bytes"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
)

// CheckOverride validates the document independently of its subscription.
func CheckOverride(raw []byte) error {
	_, err := decodeOverride(raw)
	return err
}

func decodeOverride(raw []byte) (map[string]any, error) {
	if len(raw) > MaxConfigSize {
		return nil, diag.New("diagnostic.config.overrideSize", "YAML override exceeds 8 MiB")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	err := decoder.Decode(&doc)
	if err == io.EOF {
		return nil, nil
	}
	invalid := func() error {
		return diag.New("diagnostic.config.overridesMapping", "override must be one YAML mapping with unique keys")
	}
	if err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, invalid()
	}
	if err := decoder.Decode(&yaml.Node{}); err != io.EOF {
		return nil, invalid()
	}
	if !standardYAMLTags(&doc) {
		return nil, diag.New("diagnostic.config.overrideTag", "YAML overrides only accept standard YAML tags")
	}
	fields, err := configFields(&doc)
	if err != nil || fields == nil {
		return nil, invalid()
	}
	for _, key := range []string{"set", "prepend-rules", "append-rules"} {
		if _, exists := fields[key]; exists {
			return nil, diag.New("diagnostic.config.overrideLegacy", "override contains retired field %s. Use native Mihomo fields and the configuration editors", key)
		}
	}
	return fields, nil
}

func standardYAMLTags(node *yaml.Node) bool {
	switch node.ShortTag() {
	case "", "!!map", "!!seq", "!!str", "!!null", "!!bool", "!!int", "!!float",
		"!!timestamp", "!!binary", "!!merge", "!!set", "!!omap", "!!pairs":
	default:
		return false
	}
	for _, child := range node.Content {
		if !standardYAMLTags(child) {
			return false
		}
	}
	return true
}

func applyOverrideLayers(cfg map[string]any, global, profile []byte, policy instancePolicy, report *ConfigEditView) error {
	instance, err := decodeOverride(global)
	if err != nil {
		return diag.New("diagnostic.config.globalOverrideLayer", "global YAML override: %w", err)
	}
	local, err := decodeOverride(profile)
	if err != nil {
		return diag.New("diagnostic.config.profileOverrideLayer", "profile YAML override: %w", err)
	}
	if report != nil {
		report.DNSOrigins.record(cfg, "subscription")
		report.DNSOrigins.record(instance, "global")
		report.DNSOrigins.record(local, "profile")
	}
	mergeMapping(cfg, instance)
	mergeMapping(cfg, local)
	if report != nil {
		policy.describe(cfg, instance, local, report)
	}
	return nil
}

// These are the same assignments applied by the builder, not a second list of
// managed YAML keys. Compute ownership before validation so drafts retain it.
type instancePolicy struct {
	general, listeners, dns map[string]any
	tun, ipv4Only           bool
	tunSettings             TUNSettings
}

// Compare the values Mihomo will use. An explicit empty list suppresses
// native defaults, and must remain distinct from an absent or null field.
func sameTUNOverride(input map[string]any, key string, effective any) bool {
	switch key {
	case "device", "dns-mode":
		// Omission and an explicit zero value both request automatic selection.
		if effective == nil && input[key] == "" {
			return true
		}
	case "mtu":
		if effective == nil && input[key] == 0 {
			return true
		}
	case "stack":
		raw, ok := input[key].(string)
		stack, valid := effective.(string)
		return ok && valid && strings.EqualFold(raw, stack)
	case "dns-hijack", "route-exclude-address":
		if list, ok := effective.([]string); ok {
			raw, ok := stringReferences(input, key)
			if !ok || input[key] == nil {
				return false
			}
			if key == "route-exclude-address" {
				return sameTUNPrefixes(raw, list)
			}
			return sameTUNDNSHijack(raw, list)
		}
	}
	return reflect.DeepEqual(input[key], effective)
}

func (p instancePolicy) describe(cfg, global, local map[string]any, report *ConfigEditView) {
	report.Ownership = make(map[string]FieldOwnership)
	record := func(path string, owner EditSource, conflict bool) {
		var source EditSource
		switch {
		case !definesField(cfg, path):
			// A later layer can replace an entire mapping with null.
		case definesField(local, path):
			source = EditSourceOverlay
		case definesField(global, path):
			source = EditSourceGlobalOverlay
		default:
			source = EditSourceBase
		}
		if owner == "" {
			owner = source
		} else if conflict && (source == EditSourceOverlay || source == EditSourceGlobalOverlay) {
			report.Managed = append(report.Managed, path)
		}
		report.Ownership[path] = FieldOwnership{Input: source, Effective: owner}
	}
	for _, path := range []string{"rules", "proxies", "proxy-groups"} {
		record(path, "", false)
	}
	for key := range p.general {
		record(key, EditSourceSettings, true)
	}
	for key := range p.listeners {
		record(key, EditSourceSettings, true)
	}
	// These mappings are edited by key, not replaced wholesale.
	record("dns."+dnsListenKey, EditSourceSettings, true)
	for _, name := range controllerTLSFields {
		record("tls."+name, EditSourceSettings, true)
	}
	// Record each TUN field separately. List equality must compare native
	// values (the document represents sequences as []any).
	input := stringMapping(cfg["tun"])
	effective := make(map[string]any)
	maps.Copy(effective, input)
	p.tunSettings.apply(effective, p.tun)
	if p.tun && p.ipv4Only && input["inet6-address"] == nil {
		effective["inet6-address"] = []string{}
	}
	report.TUNFields = effective
	report.DNSOrigins.apply(p, effective)
	managed := TUNSettingKeys()
	for _, key := range managed {
		// Preview the actual keys, but do not warn about an override that
		// already agrees with the core's default.
		record("tun."+key, EditSourceSettings, !sameTUNOverride(input, key, p.tunSettings.Value(key)))
	}
	for _, key := range tunExcludeAliases {
		if _, ok := input[key]; ok {
			addresses, valid := stringReferences(input, key)
			record("tun."+key, EditSourceSettings, !valid || len(addresses) != 0)
		}
	}
	for key, v := range effective {
		if slices.Contains(managed, key) {
			continue
		}
		path := "tun." + key
		var owner EditSource
		switch {
		case key == "enable":
			owner = EditSourceTUN
		case key == "inet6-address" && p.tun && p.ipv4Only && input[key] == nil:
			owner = EditSourceAutomatic
		}
		record(path, owner, !sameTUNOverride(input, key, v))
	}
	dns, _ := cfg["dns"].(map[string]any)
	dnsKeys := map[string]bool{dnsEnableKey: true, "enhanced-mode": true, ipv6Key: true, "nameserver": true, "default-nameserver": true,
		"nameserver-policy": true, "fake-ip-filter": true, "proxy-server-nameserver": true}
	for key := range p.dns {
		dnsKeys[key] = true
	}
	for key := range dnsKeys {
		var owner EditSource
		if key == dnsEnableKey && p.tun && tunNeedsDNS(effective) {
			owner = EditSourceTUN
		} else if _, ok := p.dns[key]; ok {
			owner = EditSourceSettings
		}
		record("dns."+key, owner, owner != EditSourceTUN || dns[key] != true)
	}
	slices.Sort(report.Managed)
}

func definesField(layer map[string]any, path string) bool {
	parent, child, nested := strings.Cut(path, ".")
	value, exists := layer[parent]
	if nested {
		fields, _ := value.(map[string]any)
		_, exists = fields[child]
	}
	return exists
}
