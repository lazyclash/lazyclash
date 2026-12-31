package mihomo

import (
	"net/netip"
	"reflect"

	"github.com/nelvko/lazyclash/internal/diag"
)

const (
	ipv6Key      = "ipv6"
	dnsEnableKey = "enable"
)

// TUNImpact is safe to include in a confirmation while a controller is
// offline. With auto-route, an omitted DNS mode defaults to hijack. Both
// hijack and native can change per-link DNS on Linux with systemd-resolved.
type TUNImpact struct {
	ManualRoutes bool
	SystemDNS    bool
}

func NativeTUNImpact(autoRoute bool, dnsMode string) TUNImpact {
	// Mihomo logs an unrecognized DNS mode and falls back to the same
	// default as an omitted mode. Keep the original YAML for the core.
	systemDNS := autoRoute
	switch dnsMode {
	case "native", "hijack":
		systemDNS = true
	case "disabled":
		systemDNS = false
	}
	return TUNImpact{ManualRoutes: !autoRoute, SystemDNS: systemDNS}
}

func tunImpact(t map[string]any) TUNImpact {
	mode, _ := t["dns-mode"].(string)
	return NativeTUNImpact(t["auto-route"] != false, mode)
}

// The native default is to intercept DNS. An authored empty list suppresses
// that default. Native DNS management can also direct queries to the tunnel.
func tunNeedsDNS(t map[string]any) bool {
	if tunImpact(t).SystemDNS {
		return true
	}
	switch addresses := t["dns-hijack"].(type) {
	case []any:
		return len(addresses) > 0
	case []string:
		return len(addresses) > 0
	default:
		return true
	}
}

// applyTUN runs last. YAML can provide advanced listener options but it
// cannot switch it on, attach an inherited descriptor or create another TUN.
func (opts BuildOptions) applyTUN(cfg configDocument, restore *TUNRestore) error {
	t := stringMapping(cfg["tun"])
	if t == nil {
		if cfg["tun"] != nil {
			return diag.New("diagnostic.config.tun", "invalid Mihomo TUN configuration")
		}
		t = make(map[string]any)
	}
	if err := opts.TUNSettings.Validate(); err != nil {
		return err
	}
	opts.TUNSettings.apply(t, opts.TUN)
	cfg["tun"] = t
	if fd := t["file-descriptor"]; fd != nil && fd != 0 {
		return diag.New("diagnostic.tun.descriptor", "A managed TUN must open its own interface. Remove tun.file-descriptor.")
	}
	if !opts.TUN {
		return nil
	}
	ipv4Only := opts.TUNIPv4Only || cfg[ipv6Key] == false
	if restore != nil && ipv4Only && t["inet6-address"] == nil {
		restore.IPv6 = priorField(t, "inet6-address")
	}
	if err := applyTUNFamily(t, ipv4Only); err != nil {
		return err
	}
	if tunNeedsDNS(t) {
		dns, _ := cfg["dns"].(map[string]any)
		if restore != nil {
			restore.DNS = priorField(dns, dnsEnableKey)
			if dns == nil {
				restore.DNS = restoreNullMapping
			}
		}
		if dns == nil {
			dns = make(map[string]any)
			cfg["dns"] = dns
		}
		dns[dnsEnableKey] = true
		dns[dnsListenKey] = ""
	}
	return nil
}

func applyTUNFamily(t map[string]any, ipv4Only bool) error {
	if t["inet6-address"] == nil {
		if ipv4Only {
			t["inet6-address"] = []string{}
		}
		return nil
	}
	addresses, ok := stringReferences(t, "inet6-address")
	if !ok {
		return diag.New("diagnostic.tun.ipv6", "Check tun.inet6-address. Use a list of IPv6 prefixes.")
	}
	for _, v := range addresses {
		p, err := netip.ParsePrefix(v)
		if err != nil || !p.Addr().Is6() || p.Addr().Is4In6() || !p.Addr().IsGlobalUnicast() {
			return diag.New("diagnostic.tun.ipv6", "Check tun.inet6-address. Use a list of IPv6 prefixes.")
		}
	}
	if ipv4Only && len(addresses) > 0 {
		return diag.New("diagnostic.tun.ipv6Unavailable", "The configured TUN IPv6 addresses require IPv6 and a working IPv6 route.")
	}
	return nil
}

// WithTUNFamily applies a fresh route observation to a verified payload. The
// caller only uses this for automatic addressing, never for authored lists.
func WithTUNFamily(raw []byte, ipv4Only bool) ([]byte, error) {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	enabled, only, err := configTUN(cfg)
	ipv4Only = ipv4Only || cfg[ipv6Key] == false
	if err != nil || !enabled || only == ipv4Only {
		return raw, err
	}
	t := cfg["tun"].(map[string]any)
	delete(t, "inet6-address")
	if err := applyTUNFamily(t, ipv4Only); err != nil {
		return nil, err
	}
	return cfg.encode()
}

// TUNSwitchOnly permits the narrow PATCH only when *all* other effective
// values, including DNS and ordered policies, are unchanged.
func TUNSwitchOnly(before, after []byte) bool {
	old, err := decodeConfig(before)
	if err != nil {
		return false
	}
	next, err := decodeConfig(after)
	if err != nil {
		return false
	}
	a, ok := old["tun"].(map[string]any)
	b, valid := next["tun"].(map[string]any)
	if !ok || !valid {
		return false
	}
	from, ok := a["enable"].(bool)
	to, valid := b["enable"].(bool)
	if !ok || !valid || from == to {
		return false
	}
	a["enable"] = to
	return reflect.DeepEqual(old, next)
}

// DormantTUN keeps any transient GEO guard and all other fields intact.
func DormantTUN(payload, ordinary []byte) ([]byte, error) {
	cfg, err := decodeConfig(payload)
	if err != nil {
		return nil, err
	}
	off, err := decodeConfig(ordinary)
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"tun", "dns"} {
		if v, ok := off[key]; ok {
			cfg[key] = v
		} else {
			delete(cfg, key)
		}
	}
	return cfg.encode()
}
