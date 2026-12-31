package mihomo

import (
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
)

// YAMLText is the instance preset alone. Never seed it with a subscription,
// which can contain credentials and fields owned by other settings.
func (d DNSOverride) YAMLText() (string, error) {
	d, fields, err := d.normalizedFields()
	if err != nil || d.YAML != "" {
		return d.YAML, err
	}
	return encodeDNSDocument(fields)
}

// WithYAML replaces the preset without changing whether it is applied.
func (d DNSOverride) WithYAML(text string) (DNSOverride, error) {
	fields, _, err := decodeDNSDocument(text)
	if err != nil {
		return d, err
	}
	next, err := d.projectDNS(fields)
	if err != nil {
		return d, err
	}
	next.YAML = text
	return next, nil
}

func decodeDNSDocument(text string) (map[string]any, *yaml.Node, error) {
	cfg, doc, err := decodeConfigWithNode([]byte(text))
	if err != nil {
		return nil, nil, err
	}
	dns, ok := cfg["dns"].(map[string]any)
	if !ok || len(cfg) != 1 || !standardYAMLTags(doc) {
		return nil, nil, diag.New("diagnostic.settings.dnsYAML", "Enter a single YAML mapping with only a dns section.")
	}
	return dns, doc, nil
}

// Only pass known field names to diagnostics. Mapping keys, scalar values
// and parser errors can contain private resolver URLs.
func invalidDNSValue(field string) error {
	return diag.New("diagnostic.settings.dnsValue", "Invalid value for dns.%s. Check its type and format.", field)
}

func (d DNSOverride) projectDNS(fields map[string]any) (DNSOverride, error) {
	next := DNSOverride{Enabled: d.Enabled}
	for _, key := range []string{dnsEnableKey, ipv6Key, "prefer-h3", "respect-rules", "use-hosts", "use-system-hosts"} {
		value, exists := fields[key]
		if !exists {
			continue
		}
		on, ok := value.(bool)
		if !ok {
			return next, invalidDNSValue(key)
		}
		switch key {
		case dnsEnableKey:
			next.DisableDNS = !on
		case ipv6Key:
			next.IPv6 = "off"
			if on {
				next.IPv6 = "on"
			}
		}
	}
	if v, ok := fields["enhanced-mode"]; ok {
		mode, _ := v.(string)
		if mode != "fake-ip" && mode != "redir-host" {
			return next, invalidDNSValue("enhanced-mode")
		}
		next.EnhancedMode = mode
	}
	for _, field := range []struct {
		key  string
		dest *string
	}{{"nameserver", &next.Nameservers}, {"default-nameserver", &next.Bootstrap}, {"proxy-server-nameserver", &next.ProxyDNS}} {
		if v, ok := fields[field.key]; ok {
			servers, err := dnsServerLines(v, field.key)
			if err != nil {
				return next, err
			}
			*field.dest = servers
		}
	}
	routes, err := d.projectRoutes(fields)
	if err != nil {
		return next, err
	}
	if err := next.SetRoutes(routes); err != nil {
		return next, err
	}
	return next.normalizeForm()
}

func dnsServerLines(value any, field string) (string, error) {
	items, ok := value.([]any)
	if !ok {
		items = []any{value}
	}
	servers := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok || s == "" || strings.TrimSpace(s) != s || !validNameserver(s) {
			return "", invalidDNSValue(field)
		}
		servers = append(servers, s)
	}
	return strings.Join(servers, "\n"), nil
}

func blacklistFilters(fields map[string]any) bool {
	mode := fields["fake-ip-filter-mode"]
	return mode == nil || mode == "blacklist"
}

// Plain domain matches are case-insensitive. Other selectors, such as
// geosite: and rule-set:, must never collapse into the same empty key.
func dnsPatternKey(value any) string {
	if key := dnsRouteKey(value); key != "" {
		return key
	}
	s, _ := value.(string)
	return s
}

func (d DNSOverride) projectRoutes(fields map[string]any) ([]DNSRoute, error) {
	old, err := d.RouteList()
	if err != nil {
		return nil, err
	}
	bindings := make(map[string]string)
	for _, route := range old {
		if route.Interface != "" {
			bindings[route.Domain] = route.Interface
		}
	}
	var routes []DNSRoute
	indices := make(map[string]int)
	if v, ok := fields["nameserver-policy"]; ok {
		policy, ok := v.(dnsPolicy)
		if !ok {
			return nil, invalidDNSValue("nameserver-policy")
		}
		for _, entry := range policy {
			name, ok := entry.key.(string)
			if !ok || name == "" {
				return nil, invalidDNSValue("nameserver-policy")
			}
			key := dnsRouteKey(name)
			if key == "" {
				continue // The YAML editor owns selectors beyond the form's domain syntax.
			}
			servers, err := dnsServerLines(entry.value, "nameserver-policy")
			if err != nil || servers == "" {
				return nil, invalidDNSValue("nameserver-policy")
			}
			route := DNSRoute{Domain: key, Servers: servers}
			// A #fragment can also name a proxy. Only split a binding that
			// was explicitly selected in this preset's visual editor.
			if iface := bindings[key]; iface != "" {
				lines := strings.Split(servers, "\n")
				bound := true
				for i, line := range lines {
					s, suffix, _ := strings.Cut(line, "#")
					if suffix != iface {
						bound = false
						break
					}
					lines[i] = s
				}
				if bound {
					route.Servers, route.Interface = strings.Join(lines, "\n"), iface
				}
			}
			indices[key] = len(routes)
			routes = append(routes, route)
		}
	}
	if v, ok := fields["fake-ip-filter"]; ok {
		filters, ok := v.([]any)
		if !ok {
			return nil, invalidDNSValue("fake-ip-filter")
		}
		for _, pattern := range filters {
			if _, ok := pattern.(string); !ok {
				return nil, invalidDNSValue("fake-ip-filter")
			}
			key := dnsRouteKey(pattern)
			if key == "" || !blacklistFilters(fields) {
				continue
			}
			if i, ok := indices[key]; ok {
				routes[i].Real = true
			} else {
				indices[key] = len(routes)
				routes = append(routes, DNSRoute{Domain: key, Real: true})
			}
		}
	}
	return routes, nil
}

// Keep untouched YAML verbatim. When the form changes, patch just the fields
// that it owns, including explicit removals back to inherited values.
func (d DNSOverride) normalizedFields() (DNSOverride, map[string]any, error) {
	d, err := d.normalizeForm()
	if err != nil {
		return d, nil, err
	}
	if d.YAML == "" {
		return d, d.formFields(), nil
	}
	fields, doc, err := decodeDNSDocument(d.YAML)
	if err != nil {
		return d, nil, err
	}
	before, err := d.projectDNS(fields)
	if err != nil {
		return d, nil, err
	}
	previous, current := before.formFields(), d.formFields()
	var changed []string
	for _, key := range []string{dnsEnableKey, "enhanced-mode", ipv6Key, "nameserver", "default-nameserver", "proxy-server-nameserver", "nameserver-policy", "fake-ip-filter"} {
		value := current[key]
		if reflect.DeepEqual(previous[key], value) {
			continue
		}
		switch key {
		case "nameserver-policy":
			base, _ := fields[key].(dnsPolicy)
			next, _ := value.(dnsPolicy)
			policy := patchDomainEntries(base, next, func(e dnsPolicyEntry) string { return dnsRouteKey(e.key) })
			if len(policy) > 0 {
				value = policy
			}
		case "fake-ip-filter":
			if !blacklistFilters(fields) {
				return d, nil, diag.New("diagnostic.settings.filterMode", "Real IP exceptions require a blacklist. Check the inherited fake-ip-filter-mode and filter list.")
			}
			base, _ := fields[key].([]any)
			next, _ := value.([]any)
			filters := patchDomainEntries(base, next, dnsRouteKey)
			if len(filters) > 0 {
				value = filters
			}
		}
		if value == nil {
			delete(fields, key)
		} else {
			fields[key] = value
		}
		changed = append(changed, key)
	}
	if len(changed) > 0 {
		d.YAML, err = patchDNSDocument(doc, fields, changed)
	}
	fields[dnsEnableKey] = !d.DisableDNS
	return d, fields, err
}

func patchDomainEntries[S ~[]E, E any](base, next S, key func(E) string) S {
	keep := map[string]bool{"": true}
	for _, entry := range next {
		keep[key(entry)] = true
	}
	base = slices.DeleteFunc(base, func(e E) bool { return !keep[key(e)] })
	return mergeDNSRoutes(base, next, key)
}

func encodeDNSDocument(fields map[string]any) (string, error) {
	raw, err := (configDocument{"dns": fields}).encode()
	return string(raw), err
}

func patchDNSDocument(doc *yaml.Node, fields map[string]any, changed []string) (string, error) {
	root := doc.Content[0]
	if len(root.Content) != 2 || root.Content[0].Value != "dns" || root.Content[1].Kind != yaml.MappingNode {
		return encodeDNSDocument(fields)
	}
	dns := root.Content[1]
	for _, key := range changed {
		i := 0
		for i < len(dns.Content) && dns.Content[i].Value != key {
			i += 2
		}
		v, ok := fields[key]
		if !ok {
			if i < len(dns.Content) {
				dns.Content = slices.Delete(dns.Content, i, i+2)
			}
			continue
		}
		var value yaml.Node
		if err := value.Encode(v); err != nil {
			return "", invalidDNSValue(key)
		}
		if i == len(dns.Content) {
			dns.Content = append(dns.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &value)
		} else {
			old := dns.Content[i+1]
			value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
			dns.Content[i+1] = &value
		}
	}
	raw, err := encodeConfigYAML(doc)
	if err != nil {
		return "", err
	}
	// Merges and anchors can make a local replacement affect other values.
	// In that case materialize the resolved document instead.
	check, _, err := decodeDNSDocument(string(raw))
	if err != nil || !reflect.DeepEqual(check, fields) {
		return encodeDNSDocument(fields)
	}
	return string(raw), nil
}
