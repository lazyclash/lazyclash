package app

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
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
	return a.probeDNSIPv4(ctx, name, source, net.DefaultResolver.LookupNetIP)
}

type dnsLookup func(ctx context.Context, network, name string) ([]netip.Addr, error)

// Wait at most until the lookup deadline, even if the system resolver is
// slow to cancel. A result already buffered while Mihomo was busy wins.
func startSystemProbe(ctx context.Context, name string, lookup dnsLookup) func() DNSProbeResult {
	start := time.Now()
	result := make(chan DNSProbeResult, 1)
	go func() { result <- probeIPv4(ctx, name, lookup) }()
	return sync.OnceValue(func() DNSProbeResult {
		select {
		case answer := <-result:
			return answer
		case <-ctx.Done():
		}
		select {
		case answer := <-result:
			return answer
		default:
			return ipv4Answer(ctx, start, nil, ctx.Err())
		}
	})
}

func (a *App) probeDNSIPv4(ctx context.Context, name string, source ConfigSource, lookup dnsLookup) (DNSProbeResult, DNSProbeResult) {
	skipped := DNSProbeResult{Status: "skipped"}
	if !mihomo.ValidDNSName(name) {
		return DNSProbeResult{Status: "failed"}, skipped
	}
	const budget = 3 * time.Second
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	queries := ctx
	canQuery := source.Installation != "" && source.Generation != "" && source.PID > 0 && source.Started != 0
	if canQuery {
		// Leave time for route and source checks even when either resolver times out.
		var stop context.CancelFunc
		queries, stop = context.WithTimeout(ctx, budget-250*time.Millisecond)
		defer stop()
	}
	waitSystem := startSystemProbe(queries, name, lookup)
	if !canQuery {
		return waitSystem(), skipped
	}

	unconfirmed := skipped
	query := func(c controller.Client, verify context.Context) (DNSProbeResult, error) {
		cfg, err := c.Configuration(queries)
		if err != nil || !cfg.TUN || !cfg.TUNConfig.NeedsDNS() {
			return skipped, nil
		}
		network, err := a.networkFor(source.Installation, "", len(cfg.TUNConfig.Inet6Address) == 0)
		if err != nil {
			return skipped, nil
		}
		if active, err := network.Active(queries, source.PID, cfg.TUNConfig); err != nil || !active {
			return skipped, nil
		}
		if c.ConfirmDNS(queries) != nil || queries.Err() != nil {
			return skipped, nil
		}
		// After dispatch, a failed readback must not imply that no query ran.
		unconfirmed = DNSProbeResult{Status: "discarded"}
		start := time.Now()
		ips, err := c.QueryDNSIPv4(queries, name)
		answer := ipv4Answer(queries, start, ips, err)
		// The slower resolver can outlive a route change or a restart. Join
		// outside the instance lock, before both the route and source checks.
		waitSystem()
		if err := verify.Err(); err != nil {
			return unconfirmed, err
		}
		if active, err := network.Active(verify, source.PID, cfg.TUNConfig); err != nil || !active {
			return unconfirmed, nil
		}
		return answer, nil
	}
	runtime, answer, err := readConfigRuntimeFor(a, ctx, &source, query, generationChanged())
	if err != nil || runtime.State != "ready" {
		return waitSystem(), unconfirmed
	}
	return waitSystem(), answer
}

func probeIPv4(ctx context.Context, name string, lookup dnsLookup) DNSProbeResult {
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
