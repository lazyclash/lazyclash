package mihomo

import (
	"net/netip"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
)

// TUNConfig is the non-secret subset needed to verify native activation.
// GET /configs can include defaults (including the derived IPv4 address)
// which were deliberately omitted from the generated YAML.
type TUNConfig struct {
	Device                 string   `yaml:"device" json:"device"`
	Stack                  string   `yaml:"stack" json:"stack"`
	MTU                    int      `yaml:"mtu" json:"mtu"`
	AutoRoute              bool     `yaml:"auto-route" json:"auto-route"`
	AutoRedirect           bool     `yaml:"auto-redirect" json:"auto-redirect"`
	AutoDetectInterface    bool     `yaml:"auto-detect-interface" json:"auto-detect-interface"`
	StrictRoute            bool     `yaml:"strict-route" json:"strict-route"`
	DNSMode                string   `yaml:"dns-mode" json:"dns-mode"`
	DNSHijack              []string `yaml:"dns-hijack" json:"dns-hijack"`
	Inet4Address           []string `yaml:"inet4-address" json:"inet4-address"`
	Inet6Address           []string `yaml:"inet6-address" json:"inet6-address"`
	Table                  int      `yaml:"iproute2-table-index" json:"iproute2-table-index"`
	Rule                   int      `yaml:"iproute2-rule-index" json:"iproute2-rule-index"`
	Fallback               int      `yaml:"auto-redirect-iproute2-fallback-rule-index" json:"auto-redirect-iproute2-fallback-rule-index"`
	RouteAddressSet        []string `yaml:"route-address-set" json:"route-address-set"`
	RouteExcludeAddressSet []string `yaml:"route-exclude-address-set" json:"route-exclude-address-set"`
	RouteAddress           []string `yaml:"route-address" json:"route-address"`
	RouteExcludeAddress    []string `yaml:"route-exclude-address" json:"route-exclude-address"`
}

func ReadTUNConfig(raw []byte) (TUNConfig, error) {
	var cfg struct {
		TUN TUNConfig `yaml:"tun"`
	}
	// Mirror Mihomo's RawTun defaults only for runtime checks. In particular,
	// an omitted dns-hijack still needs a resolver even with dns-mode disabled.
	cfg.TUN = TUNConfig{
		Stack: "mips", AutoRoute: true, AutoDetectInterface: true,
		DNSHijack: []string{"0.0.0.0:53"}, RouteExcludeAddress: []string{},
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return TUNConfig{}, diag.New("diagnostic.config.tun", "invalid Mihomo TUN configuration")
	}
	return cfg.TUN, nil
}

func sameTUNList(expected, actual []string) bool {
	if expected == nil {
		return true
	}
	return equalTUNEntries(slices.Clone(expected), slices.Clone(actual))
}

func sameTUNDNSHijack(expected, actual []string) bool {
	if expected == nil {
		return true
	}
	canonical := func(entries []string) []string {
		out := slices.Clone(entries)
		for i, entry := range out {
			out[i] = strings.Replace(entry, "any:", "0.0.0.0:", 1)
		}
		return out
	}
	return equalTUNEntries(canonical(expected), canonical(actual))
}

// GET /configs serializes netip.Prefix values in canonical form. Do not
// mask away the address bits of an interface or normalize rule-set names.
func sameTUNPrefixes(expected, actual []string) bool {
	if expected == nil {
		return true
	}
	canonical := func(values []string) []string {
		out := slices.Clone(values)
		for i, value := range out {
			if prefix, err := netip.ParsePrefix(value); err == nil {
				out[i] = prefix.String()
			}
		}
		return out
	}
	return equalTUNEntries(canonical(expected), canonical(actual))
}

func equalTUNEntries(a, b []string) bool {
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// Matches compares authored values against Mihomo's normalized readback.
func (t TUNConfig) Matches(actual TUNConfig) bool {
	return (t.Device == "" || t.Device == actual.Device) &&
		(t.Stack == "" || strings.EqualFold(t.Stack, actual.Stack)) &&
		(t.MTU == 0 || t.MTU == actual.MTU) &&
		t.AutoRoute == actual.AutoRoute && t.AutoRedirect == actual.AutoRedirect &&
		t.AutoDetectInterface == actual.AutoDetectInterface && t.StrictRoute == actual.StrictRoute &&
		(t.DNSMode == "" || t.DNSMode == actual.DNSMode) &&
		(t.Table == 0 || t.Table == actual.Table) && (t.Rule == 0 || t.Rule == actual.Rule) &&
		(t.Fallback == 0 || t.Fallback == actual.Fallback) &&
		sameTUNList(t.RouteAddressSet, actual.RouteAddressSet) && sameTUNList(t.RouteExcludeAddressSet, actual.RouteExcludeAddressSet) &&
		sameTUNDNSHijack(t.DNSHijack, actual.DNSHijack) && sameTUNPrefixes(t.Inet6Address, actual.Inet6Address) &&
		sameTUNPrefixes(t.RouteAddress, actual.RouteAddress) && sameTUNPrefixes(t.RouteExcludeAddress, actual.RouteExcludeAddress)
}

func (t TUNConfig) NeedsDNS() bool {
	return len(t.DNSHijack) > 0 || NativeTUNImpact(t.AutoRoute, t.DNSMode).SystemDNS
}
