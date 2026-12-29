package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

// QueryDNSIPv4 asks Mihomo's own resolver over the managed control socket.
// A Fake-IP returned to a TUN client can differ from this resolver answer.
func (c Client) QueryDNSIPv4(ctx context.Context, name string) ([]netip.Addr, error) {
	if !mihomo.ValidDNSName(name) {
		return nil, errors.New("invalid DNS question")
	}
	raw, err := c.request(ctx, http.MethodGet, "/dns/query?name="+url.QueryEscape(name)+"&type=A", nil)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Status   *int
		TC       bool
		Question []struct {
			Name          string
			Qtype, Qclass int
		}
		Answer []struct {
			Type int
			Data string
		}
	}
	invalid := errors.New("invalid Mihomo DNS reply")
	if json.Unmarshal(raw, &reply) != nil || reply.Status == nil || reply.TC || len(reply.Question) != 1 {
		return nil, invalid
	}
	q := reply.Question[0]
	if !strings.EqualFold(strings.TrimSuffix(q.Name, "."), name) || q.Qtype != 1 || q.Qclass != 1 {
		return nil, invalid
	}
	switch *reply.Status {
	case 3: // NXDOMAIN
		return nil, nil
	case 0:
	default:
		return nil, errors.New("Mihomo DNS query failed")
	}
	var ips []netip.Addr
	for _, rr := range reply.Answer {
		if rr.Type != 1 {
			continue // A CNAME may precede the IPv4 records.
		}
		ip, err := netip.ParseAddr(rr.Data)
		if err != nil || !ip.Is4() {
			return nil, invalid
		}
		ips = append(ips, ip)
	}
	return ips, nil
}
