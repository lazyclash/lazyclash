package mihomo

import (
	"net/netip"
	"strconv"
	"strings"
)

// DNSOrigins is generation metadata. Only source labels and plain domain
// keys can cross this boundary; never retain a server, URL or fragment.
type DNSOrigins struct {
	Fields  map[string]string `json:"fields,omitempty"`
	Servers map[string]string `json:"servers,omitempty"`
	Real    map[string]string `json:"real,omitempty"`
}

type DNSPolicySummary struct {
	Domain, ServerSource, RealSource string
	ServerSummary                    string `json:"-"`
	ServerCount                      int
	Real                             bool
}

// DNSServerSummary only exposes literal IPs, known transport labels or counts.
// In particular, a zone on an IPv6 literal can contain arbitrary text.
func DNSServerSummary(servers string) string {
	if servers == "" {
		return ""
	}
	if n := strings.Count(servers, "\n"); n > 0 {
		return "×" + strconv.Itoa(n+1)
	}
	if ip, err := netip.ParseAddr(servers); err == nil && ip.Zone() == "" {
		return ip.String()
	}
	if scheme, _, ok := strings.Cut(servers, "://"); ok {
		switch strings.ToLower(scheme) {
		case "https":
			return "DoH"
		case "tls":
			return "DoT"
		case "quic":
			return "DoQ"
		case "tcp":
			return "TCP"
		case "udp":
			return "UDP"
		}
	}
	return "×1"
}

func plainDomain(key any) string {
	s, _ := key.(string)
	if !ValidDNSName(strings.TrimPrefix(s, "+.")) {
		return ""
	}
	return s
}

func (o *DNSOrigins) record(layer map[string]any, source string) {
	value, has := layer["dns"]
	if !has {
		return
	}
	dns, ok := value.(map[string]any)
	if !ok {
		*o = DNSOrigins{}
		return
	}
	if o.Fields == nil {
		o.Fields = make(map[string]string)
	}
	for _, key := range []string{dnsEnableKey, "enhanced-mode", ipv6Key, "nameserver", "default-nameserver", "proxy-server-nameserver", "fake-ip-filter-mode"} {
		if v, has := dns[key]; has {
			if v == nil {
				delete(o.Fields, key)
			} else {
				o.Fields[key] = source
			}
		}
	}
	if v, has := dns["nameserver-policy"]; has {
		policy, ok := v.(dnsPolicy)
		if !ok || o.Servers == nil {
			o.Servers = make(map[string]string)
		}
		for _, e := range policy {
			if key := plainDomain(e.key); key != "" {
				o.Servers[key] = source
			}
		}
	}
	if v, has := dns["fake-ip-filter"]; has {
		// YAML replaces a list. Instance exceptions only append missing items.
		if source != "instance" || o.Real == nil {
			o.Real = make(map[string]string)
		}
		filters, _ := v.([]any)
		for _, item := range filters {
			if key := plainDomain(item); key != "" && o.Real[key] == "" {
				o.Real[key] = source
			}
		}
	}
}

func (o *DNSOrigins) apply(p instancePolicy, tun map[string]any) {
	if p.dns != nil {
		o.record(map[string]any{"dns": p.dns}, "instance")
	}
	if p.tun && tunNeedsDNS(tun) {
		if o.Fields == nil {
			o.Fields = make(map[string]string)
		}
		o.Fields[dnsEnableKey] = "instance"
	}
}

func appliedDNSPolicies(cfg configDocument) []DNSPolicySummary {
	dns, _ := cfg["dns"].(map[string]any)
	policy, _ := dns["nameserver-policy"].(dnsPolicy)
	var rows []DNSPolicySummary
	index := make(map[string]int)
	for _, entry := range policy {
		name := plainDomain(entry.key)
		if name == "" {
			continue
		}
		row := DNSPolicySummary{Domain: name, ServerSource: "unknown"}
		switch v := entry.value.(type) {
		case string:
			if v != "" {
				row.ServerCount = 1
				row.ServerSummary = DNSServerSummary(v)
			}
		case []any:
			row.ServerCount = len(v)
			if len(v) == 1 {
				server, _ := v[0].(string)
				row.ServerSummary = DNSServerSummary(server)
			}
		}
		index[name] = len(rows)
		rows = append(rows, row)
	}
	if mode := dns["fake-ip-filter-mode"]; mode != nil && mode != "blacklist" {
		return rows
	}
	filters, _ := dns["fake-ip-filter"].([]any)
	for _, item := range filters {
		name := plainDomain(item)
		if name == "" {
			continue
		}
		i, ok := index[name]
		if !ok {
			i = len(rows)
			index[name] = i
			rows = append(rows, DNSPolicySummary{Domain: name})
		}
		rows[i].Real = true
		rows[i].RealSource = "unknown"
	}
	return rows
}

// Describe joins verified YAML rows with metadata from that same generation.
// Missing provenance (e.g. an older generation) stays unknown.
func (o DNSOrigins) Describe(rows []DNSPolicySummary, builtin bool) map[string]string {
	source := func(label string) string {
		switch label {
		case "subscription":
			if builtin {
				return "default"
			}
			return label
		case "global", "profile", "instance", "default":
			return label
		default:
			return "unknown"
		}
	}
	for i := range rows {
		r := &rows[i]
		if r.ServerSource != "" {
			r.ServerSource = source(o.Servers[r.Domain])
		}
		if r.Real {
			r.RealSource = source(o.Real[r.Domain])
		}
	}
	fields := make(map[string]string, len(o.Fields))
	for k, v := range o.Fields {
		fields[k] = source(v)
	}
	return fields
}
