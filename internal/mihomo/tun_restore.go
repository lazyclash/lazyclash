package mihomo

// TUNRestore records only the fields temporarily changed for interception.
// It never copies an address, resolver, provider or other authored content.
// The ordinary build still uses the immutable profile and override layers.
type TUNRestore struct {
	DNS  string `json:"dns,omitempty"`
	IPv6 string `json:"ipv6,omitempty"`
}

const (
	restoreAbsent      = "absent"
	restoreNull        = "null"
	restoreFalse       = "false"
	restoreNullMapping = "null-mapping"
)

func priorField(fields map[string]any, key string) string {
	v, found := fields[key]
	switch {
	case !found:
		return restoreAbsent
	case v == nil:
		return restoreNull
	case v == false:
		return restoreFalse
	}
	return ""
}

func restoreField(fields map[string]any, key, prior string) {
	switch prior {
	case restoreAbsent:
		delete(fields, key)
	case restoreNull:
		fields[key] = nil
	case restoreFalse:
		fields[key] = false
	}
}

// Undo only our own substitutions. An empty IPv6 list can also be authored.
func (r TUNRestore) revert(cfg configDocument) {
	t := stringMapping(cfg["tun"])
	if t["enable"] != true {
		return
	}
	if r.IPv6 == restoreAbsent || r.IPv6 == restoreNull {
		if addresses, ok := stringReferences(t, "inet6-address"); ok && addresses != nil && len(addresses) == 0 {
			restoreField(t, "inet6-address", r.IPv6)
			cfg["tun"] = t
		}
	}
	dns, _ := cfg["dns"].(map[string]any)
	if dns[dnsEnableKey] != true {
		return
	}
	if r.DNS == restoreNullMapping && len(dns) == 2 && dns[dnsListenKey] == "" {
		cfg["dns"] = nil
	} else {
		restoreField(dns, dnsEnableKey, r.DNS)
	}
}

// Reapply handles emergency switches when the generation lacks its recipe.
// Start from the deployed ordinary policy before evaluating a new family.
func (r *TUNRestore) Reapply(opts BuildOptions) ([]byte, error) {
	cfg, err := decodeConfig(opts.Base)
	if err != nil {
		return nil, err
	}
	r.revert(cfg)
	var next TUNRestore
	if opts.TUN {
		err = opts.applyListeners(cfg, opts.listenerFields(), &next)
	} else {
		// Disabling must remain possible without rebuilding other settings.
		err = (BuildOptions{}).applyTUN(cfg, nil)
	}
	if err != nil {
		return nil, err
	}
	raw, err := cfg.encode()
	if err == nil {
		*r = next
	}
	return raw, err
}

// DisableTUNForUpgrade keeps the verified deployment intact outside the
// sections affected by TUN. The pre-v0.4 recipe can lack restore metadata
// and can describe settings different from those used by the running core.
func DisableTUNForUpgrade(deployed, ordinary []byte) ([]byte, error) {
	cfg, err := decodeConfig(deployed)
	if err != nil {
		return nil, err
	}
	restored, err := decodeConfig(ordinary)
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"tun", "dns"} {
		if value, ok := restored[key]; ok {
			cfg[key] = value
		} else {
			delete(cfg, key)
		}
	}
	return cfg.encode()
}
