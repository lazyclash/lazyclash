package mihomo

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
)

type DNSRoute struct {
	Domain    string `json:"domain"`
	Real      bool   `json:"real,omitempty"`
	Servers   string `json:"servers,omitempty"`
	Interface string `json:"interface,omitempty"`
}

var dnsLabel = regexp.MustCompile(`^[a-zA-Z0-9_](?:[a-zA-Z0-9_-]{0,61}[a-zA-Z0-9_])?$`)
var dnsInterface = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,14}$`)

func ValidDNSInterface(name string) bool { return dnsInterface.MatchString(name) }

// DNSFieldError uses one-based positions; zero means not applicable. It never
// retains the input, which may include a resolver token.
type DNSFieldError struct {
	Field, Reason string
	Line, Rule    int
	cause         error
}

func (e *DNSFieldError) Error() string     { return e.cause.Error() }
func (e *DNSFieldError) Unwrap() error     { return e.cause }
func (e *DNSFieldError) Diagnostic() error { return e.cause }

// ValidateDNSRoute checks a replacement at index, or an addition at -1.
func ValidateDNSRoute(r DNSRoute, list []DNSRoute, index int) error {
	seen := make(map[string]bool, len(list))
	for i, other := range list {
		if i != index {
			seen[dnsRouteKey(strings.TrimSpace(other.Domain))] = true
		}
	}
	if index < 0 {
		index = len(list)
	}
	_, err := normalizeDNSRoute(r, seen, index+1)
	return err
}

// Validate the original spelling first. Unicode lowercasing can turn a
// non-ASCII label into a different ASCII name (e.g. İ into i).
func dnsRouteKey(domain any) string {
	return strings.ToLower(plainDomain(domain))
}

func normalizeDNSRoute(r DNSRoute, seen map[string]bool, rule int) (DNSRoute, error) {
	r.Domain = dnsRouteKey(strings.TrimSpace(r.Domain))
	r.Interface = strings.TrimSpace(r.Interface)
	switch {
	case r.Domain == "":
		return r, &DNSFieldError{"domain", "domain", 0, rule, diag.New("diagnostic.settings.dnsDomain", "Rule %d: enter a valid domain.", rule)}
	case seen[r.Domain]:
		return r, &DNSFieldError{"domain", "duplicate", 0, rule, diag.New("diagnostic.settings.dnsDuplicate", "Rule %d: this domain already has a rule.", rule)}
	case r.Interface != "" && !ValidDNSInterface(r.Interface):
		return r, &DNSFieldError{"interface", "interface", 0, rule, diag.New("diagnostic.settings.dnsInterface", "Rule %d: enter a valid interface name.", rule)}
	}
	servers, err := normalizeServers(r.Servers, "servers", rule, r.Interface != "")
	if err != nil {
		return r, err
	}
	if servers == "" && r.Interface != "" {
		return r, &DNSFieldError{"servers", "interfaceNeedsServer", 0, rule, diag.New("diagnostic.settings.dnsInterfaceNeedsServer", "Rule %d: enter a DNS server for the interface.", rule)}
	}
	if servers == "" && !r.Real {
		return r, &DNSFieldError{"servers", "emptyAction", 0, rule, diag.New("diagnostic.settings.dnsEmptyAction", "Rule %d: enable real IP or enter a DNS server.", rule)}
	}
	r.Servers = servers
	return r, nil
}

func ValidDNSName(name string) bool {
	if len(name) > 253 {
		return false
	}
	for part := range strings.SplitSeq(name, ".") {
		if !dnsLabel.MatchString(part) {
			return false
		}
	}
	return true
}

func (d DNSOverride) RouteList() ([]DNSRoute, error) {
	var list []DNSRoute
	if d.Routes != "" && json.Unmarshal([]byte(d.Routes), &list) != nil {
		return nil, invalidGeneralSetting()
	}
	return list, nil
}

func (d *DNSOverride) SetRoutes(list []DNSRoute) error {
	if len(list) == 0 {
		d.Routes = ""
		return nil
	}
	seen := map[string]bool{}
	clean := make([]DNSRoute, 0, len(list))
	for i, r := range list {
		r, err := normalizeDNSRoute(r, seen, i+1)
		if err != nil {
			return err
		}
		seen[r.Domain] = true
		clean = append(clean, r)
	}
	raw, err := json.Marshal(clean)
	if err == nil {
		d.Routes = string(raw)
	}
	return err
}
