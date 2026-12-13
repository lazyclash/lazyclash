// Package mihomo implements the single supported proxy engine.
package mihomo

import (
	"bytes"
	"context"
	"maps"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

const MaxConfigSize = 8 << 20

// DefaultMode is the routing mode for a new managed instance.
const DefaultMode = "rule"

// DefaultProfile is the built-in routing configuration for a fresh instance.
const DefaultProfile = "mode: " + DefaultMode + "\n"

// Default routes directly in rule mode without a subscription or geodata files.
func Default(controller, secret string, mixedPort int) ([]byte, error) {
	if err := loopbackAddress(controller); err != nil {
		return nil, err
	}
	return Build(BuildOptions{Base: []byte(DefaultProfile), Controller: controller, Secret: secret, MixedPort: mixedPort})
}

// Effective builds the default, loopback-only listener policy.
func Effective(raw []byte, controller, secret string, mixedPort int) ([]byte, error) {
	if err := loopbackAddress(controller); err != nil {
		return nil, err
	}
	return EffectiveListeners(BuildOptions{Base: raw, Controller: controller, Secret: secret, MixedPort: mixedPort})
}

// EffectiveListeners reapplies only listener, access and authorized TUN
// settings to the deployed Base. Routing and general settings stay pinned.
func EffectiveListeners(opts BuildOptions) ([]byte, error) {
	cfg, err := decodeConfig(opts.Base)
	if err != nil {
		return nil, err
	}
	if err := opts.applyListeners(cfg, opts.listenerFields()); err != nil {
		return nil, err
	}
	return cfg.encode()
}

func (opts BuildOptions) listenerFields() map[string]any {
	rules := AccessRules{LANAllowedIPs: DefaultLANAllowedIPs}
	if opts.AccessRules != nil {
		rules = *opts.AccessRules
	}
	return opts.Listeners.fields(opts.Controller, opts.Secret, opts.MixedPort, opts.ProxyUsers, rules)
}

const dnsListenKey = "listen"

func (opts BuildOptions) applyListeners(cfg configDocument, fields map[string]any) error {
	listeners := opts.Listeners
	if err := listeners.Validate(opts.Controller, opts.Secret, opts.MixedPort); err != nil {
		return err
	}
	if entries, ok := cfg["listeners"].([]any); ok {
		for _, listener := range entries {
			var kind any
			switch entry := listener.(type) {
			case map[string]any:
				kind = entry["type"]
			case map[any]any:
				kind = entry["type"]
			}
			if kind == "tun" {
				return diagnostic.New("diagnostic.config.tunListener", "this profile contains a TUN listener; managed TUN must be explicitly authorized in lazyclash settings")
			}
		}
	}
	fields["bind-address"], _ = NormalizeBindAddress(listeners.ConfiguredBindAddress()) // Validated above.
	maps.Copy(cfg, fields)
	listeners.applyTLS(cfg)
	// Resolver settings may be required to reach the subscription's nodes even
	// without a public DNS listener. This boundary also applies to overrides.
	switch value, exists := cfg["dns"]; {
	case !exists:
		cfg["dns"] = map[string]any{"enable": false, dnsListenKey: ""}
	case value != nil:
		dns, ok := value.(map[string]any)
		if !ok {
			return diagnostic.New("diagnostic.config.dnsMapping", "invalid Mihomo DNS configuration: expected a mapping")
		}
		dns[dnsListenKey] = ""
	}

	// Listener fields reset unmanaged TUN settings before any explicit grant.
	if opts.TUN {
		return cfg.enableTUN(opts.ServiceName)
	}
	return nil
}

func ValidMode(mode string) bool {
	return mode == "rule" || mode == "global" || mode == "direct"
}

func ConfigMode(raw []byte) (string, error) {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return "", err
	}
	return configMode(cfg)
}

func configMode(cfg map[string]any) (string, error) {
	if cfg["mode"] == nil {
		return DefaultMode, nil
	}
	mode, ok := cfg["mode"].(string)
	mode = strings.ToLower(mode) // Mihomo accepts case-insensitive mode names in YAML.
	if !ok || !ValidMode(mode) {
		return "", diagnostic.New("diagnostic.api.mode", "Mihomo mode must be rule, global or direct")
	}
	return mode, nil
}

// WithMode changes only the operation mode; listener and routing ownership
// remain with the effective configuration that the application already built.
func WithMode(raw []byte, mode string) ([]byte, error) {
	if !ValidMode(mode) {
		return nil, diagnostic.New("diagnostic.api.mode", "Mihomo mode must be rule, global or direct")
	}
	cfg, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	cfg["mode"] = mode
	return cfg.encode()
}

func ConfigTUN(raw []byte) (bool, error) {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return false, err
	}
	return configTUN(cfg)
}

func configTUN(cfg configDocument) (bool, error) {
	tun, ok := cfg["tun"].(map[string]any)
	if !ok && cfg["tun"] != nil {
		return false, diagnostic.New("diagnostic.config.tun", "invalid Mihomo TUN configuration")
	}
	enabled, ok := tun["enable"].(bool)
	if !ok && tun["enable"] != nil {
		return false, diagnostic.New("diagnostic.config.tunEnable", "invalid Mihomo TUN enable setting")
	}
	return enabled, nil
}

func loopbackAddress(address string) error {
	if address == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return diagnostic.New("diagnostic.config.controllerLoopback", "controller must be a loopback IP address with a port")
	}
	ip := net.ParseIP(host)
	p, err := strconv.Atoi(port)
	if ip == nil || !ip.IsLoopback() || err != nil || p < 1024 || p > 65535 {
		return diagnostic.New("diagnostic.config.controllerPort", "controller must use a loopback IP and a port between 1024 and 65535")
	}
	return nil
}

type limitedOutput struct {
	bytes.Buffer
	limit int
}

func (w *limitedOutput) Write(p []byte) (int, error) {
	n := len(p)
	if remaining := w.limit - w.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = w.Buffer.Write(p)
	}
	return n, nil
}

func BinaryVersion(ctx context.Context, bin string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := SafeExecutable(bin); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd, err := executableCommand(ctx, bin, "-v")
	if err != nil {
		return "", err
	}
	out := &limitedOutput{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, out
	err = cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", diagnostic.New("diagnostic.executable.version", "cannot execute Mihomo binary with -v; check the OS, architecture and executable permission")
	}
	for _, line := range strings.Split(out.String(), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "Mihomo" {
			continue
		}
		index := 1
		if fields[index] == "Meta" {
			index++
		}
		if index < len(fields) && ValidVersionToken(fields[index]) {
			return fields[index], nil
		}
	}
	return "", diagnostic.New("diagnostic.executable.identity", "binary did not identify itself as Mihomo with a version")
}

// Validate intentionally keeps engine output private: parser errors may include
// full subscription URLs, passwords or control API credentials.
func Validate(ctx context.Context, bin, config, data string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := SafeExecutable(bin); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd, err := executableCommand(ctx, bin, "-t", "-d", data, "-f", config)
	if err != nil {
		return err
	}
	// A configuration string takes precedence over the explicit -f path.
	// Probes may only access assets in the managed -d directory, even if the
	// calling shell configures a wider allowlist for its own Mihomo processes.
	cmd.Env = append(cmd.Environ(), "CLASH_CONFIG_STRING=", "SKIP_SAFE_PATH_CHECK=", "SAFE_PATHS=")
	out := &limitedOutput{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, out
	err = cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return engineValidationError(out.String())
	}
	return nil
}

var validationEntry = regexp.MustCompile(`level=(?:error|fatal) msg="(?:proxy ([0-9]{1,7}):|rules\[([0-9]{1,7})\])`)

// Only recognized categories and numeric positions may leave the validator.
// A single Mihomo parser error can quote an entire rule or a private URL.
func engineValidationError(output string) error {
	for line := range strings.SplitSeq(strings.ToLower(output), "\n") {
		if !strings.Contains(line, "level=error ") && !strings.Contains(line, "level=fatal ") {
			continue
		}
		switch {
		case strings.Contains(line, "can't download geosite.dat"), strings.Contains(line, "can't initial geosite"), strings.Contains(line, "load geosite data error"):
			return diagnostic.New("diagnostic.config.validationGeoSite", "Mihomo could not load the GeoSite database")
		case strings.Contains(line, "can't download geoip.dat"), strings.Contains(line, "can't initial geoip"), strings.Contains(line, "can't download mmdb"), strings.Contains(line, "load geoip data error"):
			return diagnostic.New("diagnostic.config.validationGeoIP", "Mihomo could not load the GeoIP database")
		}
		match := validationEntry.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		if match[1] != "" {
			index, _ := strconv.Atoi(match[1])
			return diagnostic.New("diagnostic.config.validationProxy", "proxy %d has invalid or unsupported settings", index+1)
		}
		index, _ := strconv.Atoi(match[2])
		return diagnostic.New("diagnostic.config.validationRule", "Mihomo could not parse rule %d", index+1)
	}
	return diagnostic.New("diagnostic.config.validation", "Mihomo configuration validation failed (engine output withheld to protect credentials)")
}
