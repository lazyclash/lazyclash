package app

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// PausedProxyPorts belongs to the instance, never to Mihomo's live listeners.
// Zero means that the editor should offer the initial value for that protocol.
type PausedProxyPorts struct {
	Mixed  uint16 `json:"mixed,omitempty"`
	HTTP   uint16 `json:"http,omitempty"`
	SOCKS  uint16 `json:"socks,omitempty"`
	Redir  uint16 `json:"redir,omitempty"`
	TProxy uint16 `json:"tproxy,omitempty"`
}

type ProxyPortKind string

const (
	ProxyMixed  ProxyPortKind = "mixed-port"
	ProxyHTTP   ProxyPortKind = "port"
	ProxySOCKS  ProxyPortKind = "socks-port"
	ProxyRedir  ProxyPortKind = "redir-port"
	ProxyTProxy ProxyPortKind = "tproxy-port"
)

func (s *RuntimeSettings) portFields(kind ProxyPortKind) (active *int, paused *uint16, initial uint16) {
	switch kind {
	case ProxyMixed:
		return &s.MixedPort, &s.PausedPorts.Mixed, defaultMixedPort
	case ProxyHTTP:
		return &s.HTTPPort, &s.PausedPorts.HTTP, 7890
	case ProxySOCKS:
		return &s.SOCKSPort, &s.PausedPorts.SOCKS, 7891
	case ProxyRedir:
		return &s.RedirPort, &s.PausedPorts.Redir, 7892
	case ProxyTProxy:
		return &s.TProxyPort, &s.PausedPorts.TProxy, 7893
	default:
		panic("unknown proxy port kind")
	}
}

// ProxyPort returns the number displayed in the editor and its switch state.
func (s RuntimeSettings) ProxyPort(kind ProxyPortKind) (number uint16, enabled bool) {
	active, paused, initial := s.portFields(kind)
	if *active != 0 {
		return uint16(*active), true
	}
	if *paused != 0 {
		return *paused, false
	}
	return initial, false
}

// SetProxyPort updates one draft listener. Merely opening and closing a
// never-used switch must not turn the suggested value into a settings edit.
func (s *RuntimeSettings) SetProxyPort(kind ProxyPortKind, number uint16, enabled bool) {
	active, paused, initial := s.portFields(kind)
	if enabled {
		*active, *paused = int(number), 0
	} else if *active != 0 || *paused != 0 || number != initial {
		*active, *paused = 0, number
	}
}

// RandomProxyPort checks the draft's bind address and relevant transports.
// Probes are short-lived. The normal save transaction rechecks availability.
func (s RuntimeSettings) RandomProxyPort(ctx context.Context, kind ProxyPortKind) (uint16, error) {
	// Avoid suggesting another row's displayed number, even if that row is
	// switched off. Only this local copy treats inactive numbers as reserved.
	for _, other := range []ProxyPortKind{ProxyMixed, ProxyHTTP, ProxySOCKS, ProxyRedir, ProxyTProxy} {
		if number, enabled := s.ProxyPort(other); !enabled {
			s.SetProxyPort(other, number, true)
		}
	}
	reserved := s.ListenerEndpoints()
	for range 64 {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		port := 1024 + rand.IntN(65536-1024)
		ok, err := proxyPortAvailable(s.ListenerOptions, kind, port, reserved)
		if err != nil {
			return 0, err
		}
		if ok {
			return uint16(port), nil
		}
	}
	return 0, diag.New("diagnostic.settings.noFreePort", "No available proxy port found. Try again or enter a port manually.")
}

func proxyPortAvailable(options mihomo.ListenerOptions, kind ProxyPortKind, port int, reserved []mihomo.ListenerEndpoint) (bool, error) {
	// Delegate the TCP/UDP requirements to the same endpoint list as save.
	var candidate RuntimeSettings
	candidate.AllowLAN, candidate.BindAddress = options.AllowLAN, options.BindAddress
	candidate.SetProxyPort(kind, uint16(port), true)
	for _, endpoint := range candidate.ListenerEndpoints() {
		if slices.ContainsFunc(reserved, endpoint.Conflicts) {
			return false, nil
		}
		if err := probeListener(endpoint); err != nil {
			var busy *occupiedListener
			if errors.As(err, &busy) {
				return false, nil
			}
			return false, err
		}
	}
	return true, nil
}
