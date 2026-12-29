package tun

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

type fakeResolved struct {
	dns, domain, foreign, fail string
	writes, queries            []string
}

func resolvedFixture(t *testing.T) (Lifecycle, *tunNetwork, *fakeResolved) {
	t.Helper()
	l, n := tunFixture(t, 0)
	l.systemDNS = true
	n.policy.ResolvedUID = 987
	f := &fakeResolved{foreign: "~corp.example"}
	l.resolver.identity = func(context.Context) (int, error) { return 987, nil }
	l.resolver.run = func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) == 1 && args[0] != "flush-caches" {
			value, other := f.domain, f.foreign
			if args[0] == "dns" {
				value, other = f.dns, "10.0.0.1"
			}
			out := "Global:\nLink 2 (eth0): " + other + "\n"
			if len(n.links) != 0 {
				out += fmt.Sprintf("Link 42 (%s): %s\n", n.policy.Resources.Device, value)
			}
			return []byte(out), nil
		}
		c, _, err := l.claim()
		if err != nil || !c.DNSPending || len(n.rules["-4"]) == 0 {
			t.Fatal("DNS write outside recorded routing lifetime", err)
		}
		f.writes = append(f.writes, strings.Join(args, " "))
		if args[0] == f.fail {
			return nil, errors.New("injected failure")
		}
		if args[0] == "flush-caches" {
			return nil, nil
		}
		if len(args) != 3 || args[1] != "42" {
			t.Fatal(args)
		}
		switch args[0] {
		case "domain":
			f.domain = args[2]
		case "dns":
			f.dns = args[2]
		default:
			t.Fatal(args)
		}
		return nil, nil
	}
	l.resolver.lookup = func(_ context.Context, endpoint string) ([]netip.Addr, error) {
		f.queries = append(f.queries, endpoint)
		if endpoint == f.fail {
			return nil, errors.New("unreachable")
		}
		return []netip.Addr{netip.MustParseAddr("198.18.1.5")}, nil
	}
	l.run = func(ctx context.Context, args ...string) ([]byte, error) {
		if strings.HasPrefix(strings.Join(args, " "), "-j -4 route get ") {
			if f.fail == args[4] {
				return []byte(`[{"dev":"eth0"}]`), nil
			}
			return []byte(fmt.Sprintf(`[{"dev":%q}]`, n.policy.Resources.Device)), nil
		}
		return n.run(ctx, args...)
	}
	return l, n, f
}

func TestSystemDNSLifecycle(t *testing.T) {
	l, n, f := resolvedFixture(t)
	ctx := t.Context()
	testutil.NoError(t, l.CheckConflict(ctx))
	testutil.NoError(t, l.Prepare(ctx))
	if len(f.writes) != 0 {
		t.Fatal(f.writes)
	}
	testutil.NoError(t, l.Commit(ctx))
	testutil.NoError(t, l.Verify(ctx))
	testutil.NoError(t, l.Commit(ctx))
	if !slices.Equal(f.writes, []string{"dns 42 198.18.0.2", "domain 42 ~.", "flush-caches"}) || !slices.Equal(f.queries, []string{dnsEndpoint, "127.0.0.53"}) {
		t.Fatal(f)
	}
	for _, family := range families {
		rules := n.policy.policy(family)
		if !strings.Contains(strings.Join(rules[len(rules)-1].args, " "), "lookup") {
			t.Fatal("missing catch-all")
		}
		i := 2
		if family == "-4" {
			if !strings.Contains(strings.Join(rules[i].args, " "), "to 198.18.0.2 uidrange 987-987 lookup") {
				t.Fatal("missing endpoint")
			}
			i++
		}
		if !strings.Contains(strings.Join(rules[i].args, " "), "uidrange 987-987 goto") {
			t.Fatal("split DNS would be intercepted")
		}
	}
	testutil.NoError(t, l.Withdraw(ctx))
	if f.dns != "" || f.domain != "" || f.writes[len(f.writes)-1] != "flush-caches" {
		t.Fatal(f)
	}
	testutil.NoError(t, l.Commit(ctx))
	l.systemDNS = false // worker restart: the durable claim drives recovery
	testutil.NoError(t, l.Cleanup(ctx))
	testutil.NoError(t, l.Cleanup(ctx))
	if f.dns != "" || f.domain != "" || n.table {
		t.Fatal(f)
	}
}

func TestSystemDNSFailureRecovery(t *testing.T) {
	for _, fail := range []string{"dns", "domain", "flush-caches", "127.0.0.53", "198.18.1.5", dnsEndpoint} {
		t.Run(fail, func(t *testing.T) {
			l, n, f := resolvedFixture(t)
			ctx := t.Context()
			testutil.NoError(t, l.Prepare(ctx))
			f.fail = fail
			if l.Commit(ctx) == nil {
				t.Fatal("failed activation reported ready")
			}
			f.fail = ""
			testutil.NoError(t, l.Cleanup(ctx))
			if f.dns != "" || f.domain != "" || n.table {
				t.Fatal(f)
			}
		})
	}
}

func TestSystemDNSConflictAndDrift(t *testing.T) {
	ctx := t.Context()
	for _, domain := range []string{"~.", ".", "~corp.example ~."} {
		l, n, f := resolvedFixture(t)
		f.foreign = domain
		if l.CheckConflict(ctx) == nil || l.Prepare(ctx) == nil || len(n.mutations) != 0 {
			t.Fatal(domain)
		}
	}
	l, n, f := resolvedFixture(t)
	testutil.NoError(t, l.Prepare(ctx))
	testutil.NoError(t, l.Commit(ctx))
	f.domain = "~other"
	if l.Verify(ctx) == nil || l.Withdraw(ctx) == nil || len(f.writes) != 3 || len(n.rules["-4"]) == 0 {
		t.Fatal("overwrote external domain")
	}
	f.domain, f.dns = "", ""
	if l.Verify(ctx) == nil {
		t.Fatal("lost DNS settings reported ready")
	}
	testutil.NoError(t, l.Cleanup(ctx))
}

func TestSystemDNSAuthorizationAndStub(t *testing.T) {
	l, n := tunFixture(t, 501)
	l.systemDNS = true
	if l.Prepare(t.Context()) == nil || len(n.mutations) > 0 {
		t.Fatal("accepted user request")
	}
	if !stubOnly("# comment\nnameserver 127.0.0.53 # stub\nsearch corp") || stubOnly("nameserver 127.0.0.53\nnameserver 1.1.1.1") || stubOnly("") {
		t.Fatal("stub validation")
	}
	for _, raw := range []string{"", "Global:\ntruncated", "Link 2 (eth0): ~other"} {
		if _, err := linkSetting([]byte(raw), tunClaim{}, true); err == nil {
			t.Fatal(raw)
		}
	}
}
