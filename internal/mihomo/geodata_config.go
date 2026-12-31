package mihomo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

// GeoSources identifies sources without retaining URL credentials in a journal.
// Omitted fields have the same defaults as the managed runtime configuration.
func GeoSources(raw []byte) (map[string]string, error) {
	var cfg struct {
		URLs map[string]string `yaml:"geox-url"`
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, diag.New("diagnostic.geo.sources", "invalid GEO data sources")
	}
	return GeoSourceHashes(cfg.URLs), nil
}

// GeoSourceHashes lets callers compare the controller's effective addresses
// without putting a private URL or a temporary capability into diagnostics.
func GeoSourceHashes(urls map[string]string) map[string]string {
	defaults := geodata.DefaultURLs()
	for kind, url := range defaults {
		if selected, ok := urls[kind]; ok {
			url = selected
		}
		sum := sha256.Sum256([]byte(kind + "\x00" + url))
		defaults[kind] = hex.EncodeToString(sum[:])
	}
	return defaults
}

// GeoReloadGuard is an in-memory configuration, never a generation. Changing
// databases can invalidate the current rules before the next rules are ready.
// Keep managed listeners and their access policy, allow only the core's own
// loopback transfer, and do not start providers or resolve names upstream.
func GeoReloadGuard(deployed []byte, source *geodata.LocalSource, changed map[string]bool, useDAT bool) ([]byte, error) {
	old, err := decodeConfig(deployed)
	if err != nil {
		return nil, err
	}
	guard := configDocument{}
	for _, key := range []string{
		"mixed-port", "port", "socks-port", "redir-port", "tproxy-port", "bind-address", "allow-lan",
		"lan-allowed-ips", "lan-disallowed-ips", "skip-auth-prefixes", "authentication",
		"inbound-tfo", "inbound-mptcp", "disable-keep-alive", "keep-alive-idle", "keep-alive-interval",
		"ipv6", "tun", "geodata-loader", "geosite-matcher",
	} {
		if v, ok := old[key]; ok {
			guard[key] = v
		}
	}
	if dns, ok := old["dns"].(map[string]any); ok && dns["enable"] == true {
		// Mihomo derives the TUN IPv4 address from the fake-IP range. Keep
		// the existing pools, but neither issue new mappings nor load old
		// GEO filters while replacing their data.
		refuse := map[string]any{
			"enable": true, "nameserver": []string{"rcode://refused"},
			"use-hosts": false, "use-system-hosts": false,
			"fake-ip-filter-mode": "rule", "fake-ip-filter": []string{"MATCH,real-ip"},
		}
		for _, key := range []string{"listen", "enhanced-mode", "fake-ip-range", "fake-ip-range6", "fake-ip-disable-mapping"} {
			if v, ok := dns[key]; ok {
				refuse[key] = v
			}
		}
		guard["dns"] = refuse
		if profile, ok := old["profile"].(map[string]any); ok {
			guard["profile"] = map[string]any{"store-fake-ip": profile["store-fake-ip"] == true}
		}
	}
	guard["mode"] = "rule"
	guard["log-level"] = "silent"
	guard["geo-auto-update"] = false
	guard["etag-support"] = false
	guard["geox-url"] = source.URLs()
	guard["geodata-mode"] = useDAT
	rules := []string{
		fmt.Sprintf("AND,((IN-TYPE,INNER),(DST-PORT,%d),(IP-CIDR,127.0.0.1/32)),DIRECT", source.Port()),
		"MATCH,REJECT",
	}
	// The updater visits only initialized families. These unreachable rules
	// initialize them against the old files without evaluating user traffic.
	if changed["geosite"] {
		rules = append(rules, "GEOSITE,cn,REJECT")
	}
	if changed["geoip"] {
		rules = append(rules, "GEOIP,cn,REJECT,no-resolve")
	}
	guard["rules"] = rules
	return guard.encode()
}
