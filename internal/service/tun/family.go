package tun

import (
	"context"
	"net"
	"net/netip"
)

// IPv6Available asks the kernel to select a source for an off-link IPv6
// destination before the managed interface exists. Connecting a datagram
// socket to a literal address neither resolves a name nor sends a packet.
// An address alone (e.g. a LAN ULA) doesn't imply the host has a route.
func IPv6Available(ctx context.Context) bool {
	var d net.Dialer
	source, err := ipv6Source(ctx, &d)
	return err == nil && usableIPv6Source(source)
}

func ipv6Source(ctx context.Context, d *net.Dialer) (netip.Addr, error) {
	conn, err := d.DialContext(ctx, "udp6", "[2606:4700:4700::1111]:443")
	if err != nil {
		return netip.Addr{}, err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr(), nil
}

func usableIPv6Source(addr netip.Addr) bool {
	return addr.Is6() && !addr.Is4In6() && addr.IsGlobalUnicast() && !netip.MustParsePrefix("fdfe:dcba:9876::/126").Contains(addr)
}

// DeviceIPv4Only observes an already verified interface by its actual name.
// Never use an address or a name by itself as evidence of ownership.
func DeviceIPv4Only(device string) (only, found bool) {
	link, err := net.InterfaceByName(device)
	if err != nil {
		return false, false
	}
	addrs, err := link.Addrs()
	if err != nil {
		return false, false
	}
	var v4, v6 bool
	for _, addr := range addrs {
		p, err := netip.ParsePrefix(addr.String())
		if err == nil {
			v4 = v4 || p.Addr().Is4() && p.Addr().IsGlobalUnicast()
			v6 = v6 || p.Addr().Is6() && p.Addr().IsGlobalUnicast()
		}
	}
	return !v6, v4
}
