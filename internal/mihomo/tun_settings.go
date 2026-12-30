package mihomo

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/nelvko/lazyclash/internal/diag"
)

// TUNSettings belongs to the instance. Zero values select lazyclash defaults,
// including automatic device, MTU and DNS mode. The switch is independent.
type TUNSettings struct {
	Device              string    `json:"device,omitempty"`
	Stack               string    `json:"stack,omitempty"`
	MTU                 int       `json:"mtu,omitempty"`
	AutoRoute           *bool     `json:"auto-route,omitempty"`
	AutoRedirect        *bool     `json:"auto-redirect,omitempty"`
	AutoDetectInterface *bool     `json:"auto-detect-interface,omitempty"`
	StrictRoute         *bool     `json:"strict-route,omitempty"`
	DNSMode             string    `json:"dns-mode,omitempty"`
	DNSHijack           *[]string `json:"dns-hijack,omitempty"`
	RouteExcludeAddress *[]string `json:"route-exclude-address,omitempty"`
}

func TUNSettingKeys() []string {
	return []string{
		"device", "stack", "mtu",
		"auto-route", "auto-redirect", "auto-detect-interface", "strict-route",
		"dns-mode", "dns-hijack", "route-exclude-address",
	}
}

func ValidDevice(name string) bool {
	return name != "" && len(name) <= 15 && name != "." && name != ".." &&
		!strings.ContainsAny(name, "/:") && !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) })
}

func (s TUNSettings) Validate() error {
	if s.Device != "" && !ValidDevice(s.Device) {
		return diag.New("diagnostic.tun.device", "Enter a Linux interface name of at most 15 bytes without whitespace, slash or colon.")
	}
	if !slices.Contains([]string{"", "mips", "mixed", "system", "gvisor"}, s.Stack) ||
		!slices.Contains([]string{"", "disabled", "native", "hijack"}, s.DNSMode) {
		return invalidGeneralSetting()
	}
	if s.MTU != 0 && (s.MTU < 68 || s.MTU > 65535) {
		return diag.New("diagnostic.tun.mtu", "Enter an MTU from 68 to 65535.")
	}
	if s.AutoRoute != nil && !*s.AutoRoute && s.AutoRedirect != nil && *s.AutoRedirect {
		return diag.New("diagnostic.tun.redirect", "Automatic redirection requires automatic routing.")
	}
	if s.DNSHijack != nil {
		for i, v := range *s.DNSHijack {
			transport, address, ok := strings.Cut(v, "://")
			if !ok {
				address = v
			} else if transport != "udp" && transport != "tcp" {
				return invalidHijack(i)
			}
			address = strings.Replace(address, "any:", "0.0.0.0:", 1)
			if a, err := netip.ParseAddrPort(address); err != nil || a.Port() == 0 || a.Addr().Zone() != "" {
				return invalidHijack(i)
			}
		}
	}
	if s.RouteExcludeAddress != nil {
		for i, v := range *s.RouteExcludeAddress {
			if _, err := netip.ParsePrefix(v); err != nil {
				return diag.New("diagnostic.tun.exclude", "Enter an IPv4 or IPv6 network in CIDR notation at entry %d.", i+1)
			}
		}
	}
	return nil
}

func invalidHijack(i int) error {
	return diag.New("diagnostic.tun.hijack", "Check DNS hijack entry %d. Use an IP and port or any:53, optionally with tcp:// or udp://.", i+1)
}

// Value resolves instance defaults for the form and generated YAML. A nil
// value lets Mihomo choose the device, MTU or DNS mode at activation.
func (s TUNSettings) Value(key string) any {
	switch key {
	case "device":
		if s.Device != "" {
			return s.Device
		}
	case "stack":
		return cmp.Or(s.Stack, "mips")
	case "mtu":
		if s.MTU != 0 {
			return s.MTU
		}
	case "auto-route":
		return s.AutoRoute == nil || *s.AutoRoute
	case "auto-redirect":
		return s.AutoRedirect != nil && *s.AutoRedirect
	case "auto-detect-interface":
		return s.AutoDetectInterface == nil || *s.AutoDetectInterface
	case "strict-route":
		return s.StrictRoute != nil && *s.StrictRoute
	case "dns-mode":
		if s.DNSMode != "" {
			return s.DNSMode
		}
	case "dns-hijack":
		if s.DNSHijack == nil {
			return []string{"any:53"}
		}
		return append([]string{}, (*s.DNSHijack)...)
	case "route-exclude-address":
		if s.RouteExcludeAddress == nil {
			return []string{}
		}
		return append([]string{}, (*s.RouteExcludeAddress)...)
	}
	return nil
}

func (s TUNSettings) Equal(other TUNSettings) bool {
	if s == other {
		return true
	}
	for _, key := range TUNSettingKeys() {
		if !reflect.DeepEqual(s.Value(key), other.Value(key)) {
			return false
		}
	}
	return true
}

// Mihomo appends these deprecated spellings to route-exclude-address.
var tunExcludeAliases = [...]string{"inet4-route-exclude-address", "inet6-route-exclude-address"}

// Replace all managed keys after merging YAML, even those set to automatic.
// Independent advanced options remain in the same mapping.
func (s TUNSettings) apply(t map[string]any, enabled bool) {
	for _, key := range TUNSettingKeys() {
		if value := s.Value(key); value != nil {
			t[key] = value
		} else {
			delete(t, key)
		}
	}
	for _, key := range tunExcludeAliases {
		delete(t, key)
	}
	t["enable"] = enabled
}

// With parses a form value. Empty lists explicitly disable their entries.
func (s TUNSettings) With(key, value string) (TUNSettings, error) {
	v := strings.TrimSpace(value)
	switch key {
	case "device":
		s.Device = v
	case "stack":
		s.Stack = strings.ToLower(v)
	case "dns-mode":
		s.DNSMode = strings.ToLower(v)
	case "mtu":
		s.MTU = 0
		if v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n == 0 {
				return s, diag.New("diagnostic.tun.mtu", "Enter an MTU from 68 to 65535.")
			}
			s.MTU = n
		}
	case "auto-route", "auto-redirect", "auto-detect-interface", "strict-route":
		if v != "true" && v != "false" {
			return s, invalidGeneralSetting()
		}
		toggle := new(v == "true")
		switch key {
		case "auto-route":
			s.AutoRoute = toggle
		case "auto-redirect":
			s.AutoRedirect = toggle
		case "auto-detect-interface":
			s.AutoDetectInterface = toggle
		case "strict-route":
			s.StrictRoute = toggle
		}
	case "dns-hijack", "route-exclude-address":
		items := []string{}
		for _, item := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' }) {
			if item = strings.TrimSpace(item); item != "" {
				items = append(items, item)
			}
		}
		if key == "dns-hijack" {
			s.DNSHijack = &items
		} else {
			s.RouteExcludeAddress = &items
		}
	default:
		return s, errors.New("unknown TUN setting")
	}
	return s, s.Validate()
}

// TUNFieldText is shared by the form and the override diagnostics.
func TUNFieldText(field any) string {
	switch v := field.(type) {
	case nil:
		return ""
	case []string:
		return strings.Join(v, ", ")
	case []any:
		var out []string
		for _, s := range v {
			out = append(out, fmt.Sprint(s))
		}
		return strings.Join(out, ", ")
	default:
		return fmt.Sprint(v)
	}
}
