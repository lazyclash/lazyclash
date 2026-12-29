package app

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/process"
	"github.com/nelvko/lazyclash/internal/service/tun"
)

type DNSProbeResult struct {
	Status, Answer string
	Elapsed        time.Duration
}

// DNSProbeSource only authorizes the core seen in the last confirmed TUN
// snapshot. A newer service heartbeat may already identify another process.
func (s *Snapshot) DNSProbeSource() ConfigSource {
	if !s.Service.Active || s.ServiceError != "" || !s.TUN || s.TUNError != "" ||
		s.TUNActual == nil || !*s.TUNActual || s.Source.Generation != s.Generation ||
		s.Source.PID != s.Service.PID || s.Source.Started != s.Service.StartTimestampMonotonic {
		return ConfigSource{}
	}
	return s.Source
}

// ProbeDNSIPv4 is an explicit read of the system resolver and, if confirmed,
// the running core. The editor never passes draft servers into this path.
func (a *App) ProbeDNSIPv4(ctx context.Context, name string, source ConfigSource) (DNSProbeResult, DNSProbeResult) {
	skipped := DNSProbeResult{Status: "skipped"}
	if !mihomo.ValidDNSName(name) {
		return DNSProbeResult{Status: "failed"}, skipped
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	system := func() DNSProbeResult { return probeIPv4(ctx, name, net.DefaultResolver.LookupNetIP) }
	if source.Installation == "" || source.Generation == "" || source.PID <= 0 || source.Started == 0 {
		return system(), skipped
	}
	result := make(chan DNSProbeResult, 1)
	go func() { result <- system() }()
	core := a.probeCoreIPv4(ctx, name, source)
	return <-result, core
}

func (a *App) probeCoreIPv4(ctx context.Context, name string, source ConfigSource) DNSProbeResult {
	skipped := DNSProbeResult{Status: "skipped"}
	// Check the live native listener and its routes. The private controller
	// verifies the peer PID before sending a request. It also avoids the
	// system hosts file and any guess about the virtual DNS address.
	query := func(c controller.Client, ctx context.Context) (DNSProbeResult, error) {
		cfg, err := c.Configuration(ctx)
		if err != nil || !cfg.TUN || !cfg.TUNConfig.NeedsDNS() {
			return skipped, nil
		}
		network, err := a.networkFor(source.Installation, "", len(cfg.TUNConfig.Inet6Address) == 0)
		if err != nil {
			return skipped, nil
		}
		if active, err := network.Active(ctx, source.PID, cfg.TUNConfig); err != nil || !active || c.ConfirmDNS(ctx) != nil {
			return skipped, nil
		}
		start := time.Now()
		ips, err := c.QueryDNSIPv4(ctx, name)
		return ipv4Answer(ctx, start, ips, err), nil
	}
	start := time.Now()
	runtime, answer, err := readConfigRuntimeFor(a, ctx, &source, query, generationChanged())
	if errors.Is(err, context.DeadlineExceeded) {
		return DNSProbeResult{Status: "timeout", Elapsed: time.Since(start)}
	}
	if err != nil || runtime.State != "ready" {
		return skipped
	}
	return answer
}

func probeIPv4(ctx context.Context, name string, lookup func(context.Context, string, string) ([]netip.Addr, error)) DNSProbeResult {
	// Go's hosts lookup distinguishes single-label names like "localhost"
	// from "localhost.". Keep dotted names absolute to avoid search suffixes.
	if strings.Contains(name, ".") {
		name += "."
	}
	start := time.Now()
	ips, err := lookup(ctx, "ip4", name)
	return ipv4Answer(ctx, start, ips, err)
}

func ipv4Answer(ctx context.Context, start time.Time, ips []netip.Addr, err error) DNSProbeResult {
	result := DNSProbeResult{Elapsed: time.Since(start), Status: "empty"}
	if err != nil {
		var dnsErr *net.DNSError
		switch {
		case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &dnsErr) && dnsErr.Timeout():
			result.Status = "timeout"
		case dnsErr != nil && dnsErr.IsNotFound:
		default:
			result.Status = "failed"
		}
		return result
	}
	var out []string
	for _, ip := range ips {
		ip = ip.Unmap()
		if ip.Is4() {
			out = append(out, ip.String())
		}
	}
	if len(out) > 0 {
		result.Status = "ok"
		result.Answer = strings.Join(out, ", ")
	}
	return result
}

// DNSInterfaces only suggests links visible to the running process. If the
// namespace cannot be verified the editor still allows manual input.
func DNSInterfaces(pid int) []string {
	if pid <= 0 || !process.SharesNetworkNamespace(pid) {
		return nil
	}
	links, err := net.Interfaces()
	if err != nil {
		return nil
	}
	// A native TUN can use any configured interface name. Exclude the
	// current managed device, including one owned by a different instance.
	owner, _ := tun.Current()
	return dnsInterfaceNames(links, owner.Device)
}

func dnsInterfaceNames(links []net.Interface, device string) []string {
	var names []string
	for _, link := range links {
		if link.Flags&(net.FlagUp|net.FlagLoopback) != net.FlagUp || !mihomo.ValidDNSInterface(link.Name) || link.Name == device {
			continue
		}
		names = append(names, link.Name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}
