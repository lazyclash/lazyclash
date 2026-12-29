package mihomo

// AppliedConfig contains just the fields needed to load a managed generation.
type AppliedConfig struct {
	DNSPolicies []DNSPolicySummary `json:"-" yaml:"-"`
	DNSDomains  []string           `json:"-" yaml:"-"`
	GroupOrder  []string
	ProxyUsers  []string `json:"-" yaml:"-"`
	AccessRules AccessRules
	Mode        string
	General     GeneralSettings
	TUN         bool
	TUNIPv4Only bool
	TUNImpact   TUNImpact
}

// ReadAppliedConfig uses the saved mode and general settings where specified.
// Parse once, retaining the YAML node for typed decoding of accounts, access
// rules and unset settings, and the normalized mapping for strict mode and TUN.
func ReadAppliedConfig(raw []byte, mode string, general GeneralSettings) (AppliedConfig, error) {
	cfg, doc, err := decodeConfigWithNode(raw)
	if err != nil {
		return AppliedConfig{}, err
	}
	users, rules, err := configProxyAccess(doc.Decode)
	if err != nil {
		return AppliedConfig{}, err
	}
	if mode == "" {
		mode, err = configMode(cfg)
		if err != nil {
			return AppliedConfig{}, err
		}
	}
	general, err = general.resolveApplied(doc.Decode)
	if err != nil {
		return AppliedConfig{}, err
	}
	tun, ipv4Only, err := configTUN(cfg)
	if err != nil {
		return AppliedConfig{}, err
	}
	applied := AppliedConfig{ProxyUsers: users, AccessRules: rules, Mode: mode, General: general, TUN: tun, TUNIPv4Only: ipv4Only, TUNImpact: tunImpact(stringMapping(cfg["tun"]))}
	applied.DNSPolicies = appliedDNSPolicies(cfg)
	for _, row := range applied.DNSPolicies {
		applied.DNSDomains = append(applied.DNSDomains, row.Domain)
	}
	// Ordering is a display hint. Only the live controller determines membership.
	groups, _ := configEntries(cfg, "proxy-groups")
	for _, item := range groups {
		entry, _ := item.(map[string]any)
		if name, _ := entry["name"].(string); name != "" {
			applied.GroupOrder = append(applied.GroupOrder, name)
		}
	}
	return applied, nil
}
