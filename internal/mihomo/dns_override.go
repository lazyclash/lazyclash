package mihomo

import (
	"maps"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/nelvko/lazyclash/internal/diag"
)

// DNSOverride is an instance preference, not a copy of a profile's DNS block.
// Empty fields inherit the merged YAML. Nameservers are one per line so options
// such as #proxy&h3=true and the order of the entries survive a round trip.
type DNSOverride struct {
	Enabled      bool   `json:"enabled"`
	DisableDNS   bool   `json:"disable_dns,omitempty"` // dns.enable defaults to true when the override applies.
	EnhancedMode string `json:"enhanced_mode,omitempty"`
	IPv6         string `json:"ipv6,omitempty"`
	Nameservers  string `json:"nameservers,omitempty"`
	Bootstrap    string `json:"bootstrap,omitempty"`
	ProxyDNS     string `json:"proxy_dns,omitempty"`
	Routes       string `json:"routes,omitempty"` // Canonical JSON; keep preferences comparable.
	YAML         string `json:"yaml,omitempty"`   // Private authored DNS document, including fields outside the form.
}

// Normalize validates the editable fields without disclosing upstream URLs
// in diagnostics. The installed core checks protocol-specific options.
func (d DNSOverride) Normalize() (DNSOverride, error) {
	d, _, err := d.normalizedFields()
	return d, err
}

func (d DNSOverride) normalizeForm() (DNSOverride, error) {
	if d.EnhancedMode != "" && d.EnhancedMode != "fake-ip" && d.EnhancedMode != "redir-host" {
		return d, &DNSFieldError{Field: "enhanced-mode", Reason: "mode", cause: invalidGeneralSetting()}
	}
	if d.IPv6 != "" && d.IPv6 != "on" && d.IPv6 != "off" {
		return d, &DNSFieldError{Field: "ipv6", Reason: "ipv6", cause: invalidGeneralSetting()}
	}
	for _, field := range []struct {
		key  string
		dest *string
	}{{"nameserver", &d.Nameservers}, {"default-nameserver", &d.Bootstrap}, {"proxy-server-nameserver", &d.ProxyDNS}} {
		value, err := normalizeServers(*field.dest, field.key, 0, false)
		if err != nil {
			return d, err
		}
		*field.dest = value
	}
	rules, err := d.RouteList()
	if err != nil {
		return d, err
	}
	err = d.SetRoutes(rules)
	return d, err
}

func NormalizeServers(value string) (string, error) {
	return normalizeServers(value, "nameserver", 0, false)
}

func normalizeServers(value, field string, rule int, bound bool) (string, error) {
	var servers []string
	line := 0
	for raw := range strings.SplitSeq(value, "\n") {
		line++
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if !validNameserver(s) {
			return "", &DNSFieldError{field, "server", line, rule, diag.New("diagnostic.settings.nameserver", "Check the DNS server on line %d. Enter one address per line.", line)}
		}
		if bound && strings.Contains(s, "#") {
			return "", &DNSFieldError{"interface", "interfaceConflict", line, rule, diag.New("diagnostic.settings.dnsInterfaceConflict", "Rule %d: remove the interface or the # option on line %d.", rule, line)}
		}
		servers = append(servers, s)
	}
	return strings.Join(servers, "\n"), nil
}

func validNameserver(s string) bool {
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return false
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	if !strings.Contains(s, "://") {
		s = "udp://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" && u.Scheme != "system" && u.Scheme != "dhcp" {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return false
		}
	}
	return !strings.Contains(u.Host, ",") && !strings.HasSuffix(u.Host, ":")
}

func (d DNSOverride) fields() (map[string]any, error) {
	d, fields, err := d.normalizedFields()
	if err != nil || !d.Enabled {
		return nil, err
	}
	// The instance always keeps the DNS resolver private.
	delete(fields, dnsListenKey)
	return fields, nil
}

func (d DNSOverride) formFields() map[string]any {
	fields := map[string]any{dnsEnableKey: !d.DisableDNS}
	if d.EnhancedMode != "" {
		fields["enhanced-mode"] = d.EnhancedMode
	}
	if d.IPv6 != "" {
		fields[ipv6Key] = d.IPv6 == "on"
	}
	for key, lines := range map[string]string{
		"nameserver": d.Nameservers, "default-nameserver": d.Bootstrap, "proxy-server-nameserver": d.ProxyDNS,
	} {
		if lines != "" {
			var servers []any
			for server := range strings.SplitSeq(lines, "\n") {
				servers = append(servers, server)
			}
			fields[key] = servers
		}
	}
	routes, _ := d.RouteList()
	var policy dnsPolicy
	var filters []any
	for _, r := range routes {
		if r.Real {
			filters = append(filters, r.Domain)
		}
		if r.Servers == "" {
			continue
		}
		var servers []any
		for s := range strings.SplitSeq(r.Servers, "\n") {
			if r.Interface != "" {
				s += "#" + r.Interface
			}
			servers = append(servers, s)
		}
		policy = append(policy, dnsPolicyEntry{r.Domain, servers})
	}
	if len(filters) > 0 {
		fields["fake-ip-filter"] = filters
	}
	if len(policy) > 0 {
		fields["nameserver-policy"] = policy
	}
	return fields
}

// Only names explicitly set by the instance participate in case-insensitive
// matching. Replace at the first inherited position, skipping later variants
// of that same name so no older resolver can win. Leave other keys untouched.
func mergeDNSRoutes[S ~[]E, E any](base, routes S, key func(E) string) S {
	pending := make(map[string]int, len(routes))
	for i, route := range routes {
		pending[key(route)] = i
	}
	out := base[:0]
	for _, entry := range base {
		name := key(entry)
		if i, ok := pending[name]; ok {
			if i < 0 {
				continue
			}
			entry = routes[i]
			pending[name] = -1
		}
		out = append(out, entry)
	}
	for _, route := range routes {
		if pending[key(route)] >= 0 {
			out = append(out, route)
		}
	}
	return out
}

func (cfg configDocument) applyDNSOverride(fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	dns, ok := cfg["dns"].(map[string]any)
	if !ok {
		if cfg["dns"] != nil {
			return diag.New("diagnostic.config.dnsMapping", "invalid Mihomo DNS configuration: expected a mapping")
		}
		dns = make(map[string]any)
		cfg["dns"] = dns
	}
	fields = maps.Clone(fields)
	if policy, ok := fields["nameserver-policy"].(dnsPolicy); ok && len(policy) > 0 {
		base, valid := dns["nameserver-policy"].(dnsPolicy)
		if !valid && dns["nameserver-policy"] != nil {
			return invalidConfigMapping()
		}
		fields["nameserver-policy"] = mergeDNSRoutes(base, policy, func(e dnsPolicyEntry) string {
			return dnsPatternKey(e.key)
		})
	}
	if extra, ok := fields["fake-ip-filter"].([]any); ok && len(extra) > 0 && blacklistFilters(fields) {
		mode := dns["fake-ip-filter-mode"]
		if explicit, ok := fields["fake-ip-filter-mode"]; ok {
			mode = explicit
		}
		base, valid := dns["fake-ip-filter"].([]any)
		if mode != nil && mode != "blacklist" || !valid && dns["fake-ip-filter"] != nil {
			return diag.New("diagnostic.settings.filterMode", "Real IP exceptions require a blacklist. Check the inherited fake-ip-filter-mode and filter list.")
		}
		fields["fake-ip-filter"] = mergeDNSRoutes(base, extra, dnsPatternKey)
	}
	for key, value := range fields {
		if key == "nameserver-policy" {
			dns[key] = value
		} else {
			dns[key] = mergeValue(dns[key], value)
		}
	}
	return nil
}
