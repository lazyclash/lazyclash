package tun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
)

var dnsEndpoint = subnet4.Addr().Next().String()

type resolvedBackend struct {
	identity func(context.Context) (int, error)
	run      func(context.Context, ...string) ([]byte, error)
	lookup   func(context.Context, string) ([]netip.Addr, error)
}

func resolvedCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	bin, err := syscmd.LookPath(name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/sbin:/usr/bin:/bin", "LC_ALL=C", "SYSTEMD_COLORS=0", "SYSTEMD_PAGER=cat"}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("system DNS: %s %s failed; check systemd-resolved: %w", name, args[0], err)
	}
	return out, nil
}

func (b resolvedBackend) ctl(ctx context.Context, args ...string) ([]byte, error) {
	if b.run != nil {
		return b.run(ctx, args...)
	}
	return resolvedCommand(ctx, "resolvectl", args...)
}

func stubOnly(raw string) bool {
	found := false
	for line := range strings.SplitSeq(raw, "\n") {
		line, _, _ = strings.Cut(line, "#")
		line, _, _ = strings.Cut(line, ";")
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "nameserver" {
			if len(f) != 2 || f[1] != "127.0.0.53" {
				return false
			}
			found = true
		}
	}
	return found
}

func resolvedIdentity(ctx context.Context) (int, error) {
	conf, err := os.ReadFile("/etc/resolv.conf")
	if err != nil || !stubOnly(string(conf)) {
		return 0, errors.New("system DNS requires the 127.0.0.53 systemd-resolved stub as the only nameserver")
	}
	raw, err := resolvedCommand(ctx, "systemctl", "show", "--property=MainPID", "--value", "systemd-resolved.service")
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err == nil && pid > 1 {
		status, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
		if err == nil {
			for line := range strings.SplitSeq(string(status), "\n") {
				f := strings.Fields(line)
				if len(f) == 5 && f[0] == "Uid:" && f[1] == f[2] && f[2] == f[3] && f[3] == f[4] {
					return strconv.Atoi(f[1])
				}
			}
		}
	}
	return 0, errors.New("cannot identify running systemd-resolved service")
}

// Parse only C-locale Global/Link records. An absent or ambiguous record
// must never be interpreted as an empty configuration on our link.
func linkSetting(raw []byte, c tunClaim, checkRoot bool) (string, error) {
	var value string
	found, global := false, false
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		key, values, ok := strings.Cut(line, ":")
		if !ok {
			return "", errors.New("cannot read systemd-resolved settings")
		}
		values = strings.TrimSpace(values)
		if key == "Global" && !global {
			global = true
		} else {
			id, dev, ok := strings.Cut(strings.TrimPrefix(key, "Link "), " (")
			i, err := strconv.Atoi(id)
			if !strings.HasPrefix(key, "Link ") || !ok || err != nil || i <= 0 || !strings.HasSuffix(dev, ")") {
				return "", errors.New("unknown systemd-resolved link")
			}
			if i == c.IfIndex || dev == c.Resources.Device+")" {
				if found || i != c.IfIndex || dev != c.Resources.Device+")" {
					return "", errors.New("systemd-resolved link identity changed")
				}
				found, value = true, values
				continue
			}
		}
		if checkRoot {
			for _, domain := range strings.Fields(values) {
				if domain == "~." || domain == "." {
					return "", errors.New("system DNS conflict: another default DNS routing domain is configured")
				}
			}
		}
	}
	if !global || c.IfIndex != 0 && !found {
		return "", errors.New("incomplete systemd-resolved link information")
	}
	return value, nil
}

func (b resolvedBackend) setting(ctx context.Context, c tunClaim, name string, checkRoot bool) (string, error) {
	out, err := b.ctl(ctx, name)
	if err != nil {
		return "", err
	}
	return linkSetting(out, c, checkRoot)
}

func (t Lifecycle) preflightDNS(ctx context.Context, c tunClaim) (int, error) {
	identity := t.resolver.identity
	if identity == nil {
		identity = resolvedIdentity
	}
	uid, err := identity(ctx)
	if err != nil {
		return 0, err
	}
	if uid <= 0 || uid == t.coreUID || c.ResolvedUID != 0 && c.ResolvedUID != uid {
		return 0, errors.New("systemd-resolved requires a stable, dedicated service UID")
	}
	domain, err := t.resolver.setting(ctx, c, "domain", true)
	if err != nil {
		return 0, err
	}
	if c.IfIndex != 0 {
		dns, err := t.resolver.setting(ctx, c, "dns", false)
		if err != nil {
			return 0, err
		}
		if c.Ready {
			if domain != "~." || dns != dnsEndpoint {
				return 0, errors.New("system DNS settings changed; restart TUN")
			}
		} else if domain != "" || dns != "" {
			return 0, errors.New("system DNS conflict: TUN link already has resolver settings")
		}
	}
	return uid, nil
}

func (t Lifecycle) checkDNS(ctx context.Context, c tunClaim) error {
	if !t.systemDNS {
		return nil
	}
	_, err := t.preflightDNS(ctx, c)
	return err
}

func lookupDNS(ctx context.Context, endpoint string) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var dialed atomic.Bool
	r := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		dialed.Store(true)
		return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(endpoint, "53"))
	}}
	answers, err := r.LookupNetIP(ctx, "ip4", "example.com.")
	if err != nil || !dialed.Load() || len(answers) == 0 {
		return nil, errors.New("system DNS A query failed or bypassed the resolver")
	}
	return answers, nil
}

func (t Lifecycle) probeDNS(ctx context.Context, c tunClaim, endpoint string) error {
	lookup := t.resolver.lookup
	if lookup == nil {
		lookup = lookupDNS
	}
	addresses, err := lookup(ctx, endpoint)
	if err != nil || len(addresses) == 0 {
		return fmt.Errorf("system DNS query via %s failed", endpoint)
	}
	// Check actual answers, including profile-specific Fake-IP ranges.
	for _, addr := range addresses {
		raw, err := t.command(ctx, "-j", "-4", "route", "get", addr.String())
		var routes []struct {
			Device string `json:"dev"`
		}
		if err != nil || json.Unmarshal(raw, &routes) != nil || len(routes) != 1 || routes[0].Device != c.Resources.Device {
			return errors.New("system DNS answer is not routed through the managed TUN")
		}
	}
	return nil
}

func (t Lifecycle) publishDNS(ctx context.Context, c *tunClaim) error {
	if err := t.checkDNS(ctx, *c); err != nil {
		return err
	}
	raw, err := t.command(ctx, "-j", "-4", "route", "get", dnsEndpoint, "uid", strconv.Itoa(c.ResolvedUID))
	var routes []struct {
		Device string `json:"dev"`
	}
	if err != nil || json.Unmarshal(raw, &routes) != nil || len(routes) != 1 || routes[0].Device != c.Resources.Device {
		return errors.New("systemd-resolved cannot reach the managed TUN endpoint")
	}
	if err := t.probeDNS(ctx, *c, dnsEndpoint); err != nil {
		return err
	}
	if err := t.checkDNS(ctx, *c); err != nil {
		return err
	}
	c.DNSPending = true
	if err := t.update(*c); err != nil {
		return err
	}
	id := strconv.Itoa(c.IfIndex)
	for _, args := range [][]string{{"dns", id, dnsEndpoint}, {"domain", id, "~."}, {"flush-caches"}} {
		if args[0] == "domain" {
			value, err := t.resolver.setting(ctx, *c, "domain", true)
			if err != nil {
				return err
			}
			if value != "" {
				return errors.New("system DNS routing domain changed during activation")
			}
		}
		if _, err := t.resolver.ctl(ctx, args...); err != nil {
			return err
		}
	}
	ready := *c
	ready.Ready = true
	if err := t.checkDNS(ctx, ready); err != nil {
		return err
	}
	return t.probeDNS(ctx, ready, "127.0.0.53")
}

func (t Lifecycle) restoreDNS(ctx context.Context, c tunClaim, link *tunLink) error {
	if !c.DNSPending {
		return nil
	}
	if link != nil {
		// Reset only settings we wrote. A whole-link revert would also
		// clobber unrelated settings such as mDNS and DNSSEC.
		for _, field := range []struct{ name, want string }{{"domain", "~."}, {"dns", dnsEndpoint}} {
			value, err := t.resolver.setting(ctx, c, field.name, false)
			if err != nil {
				return err
			}
			if value == "" {
				continue
			}
			if value != field.want {
				return errors.New("system DNS changed externally; refusing to overwrite it")
			}
			if _, err := t.resolver.ctl(ctx, field.name, strconv.Itoa(c.IfIndex), ""); err != nil {
				return err
			}
			value, err = t.resolver.setting(ctx, c, field.name, false)
			if err != nil || value != "" {
				return errors.New("cannot verify system DNS withdrawal")
			}
		}
	}
	_, err := t.resolver.ctl(ctx, "flush-caches")
	return err
}
