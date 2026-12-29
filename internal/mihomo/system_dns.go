package mihomo

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"
)

// ValidateSystemDNS checks the final configuration, including subscription
// overrides. Never put upstream URLs (which may contain credentials) in errors.
func ValidateSystemDNS(raw []byte) error {
	var cfg struct{ DNS map[string]any }
	if yaml.Unmarshal(raw, &cfg) != nil || cfg.DNS["enable"] != true {
		return errors.New("system DNS requires a valid enabled DNS configuration")
	}
	for _, key := range []string{"nameserver", "default-nameserver", "fallback", "direct-nameserver", "proxy-server-nameserver", "nameserver-policy", "proxy-server-nameserver-policy"} {
		if value := cfg.DNS[key]; value != nil && !independentResolvers(value) {
			return errors.New("system DNS requires independent upstream resolvers in dns." + key)
		}
	}
	return nil
}

func independentResolvers(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for _, item := range v {
			if !independentResolvers(item) {
				return false
			}
		}
	case []any:
		for _, item := range v {
			if !independentResolvers(item) {
				return false
			}
		}
	case string:
		v = strings.ToLower(strings.TrimSpace(v))
		if !strings.Contains(v, "://") {
			if ip, err := netip.ParseAddr(v); err == nil {
				return independentAddress(ip)
			}
			v = "udp://" + v
		}
		u, err := url.Parse(v)
		if err != nil || u.Scheme == "system" || u.Scheme == "dhcp" {
			return false
		}
		host := strings.TrimSuffix(u.Hostname(), ".")
		if ip, err := netip.ParseAddr(host); err == nil {
			return independentAddress(ip)
		}
		return host != "" && host != "system" && host != "dhcp" && host != "localhost" && !strings.HasSuffix(host, ".localhost")
	default:
		return false
	}
	return true
}

func independentAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return !ip.IsLoopback() && !ip.IsUnspecified() && !netip.MustParsePrefix(TUNIPv4).Contains(ip)
}
