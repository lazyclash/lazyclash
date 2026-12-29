package app

import (
	"context"
	"os"
	"runtime"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func (c Capabilities) HostDNS() bool {
	return c.Scope == "system" && c.TUN.Supported && c.TUNScope == "host" && c.TUNAuthorized
}

func (s Snapshot) CanChangeSystemDNS() bool {
	return s.Capabilities.HostDNS() && s.Installed && (s.SystemDNS ||
		s.TUN && s.Service.Active && s.TUNActual != nil && *s.TUNActual && s.TUNError == "")
}

// Active verifies the requested resolved link along with the host routes.
func (s *Snapshot) describeSystemDNS() {
	s.SystemDNSActual, s.SystemDNSError = nil, ""
	switch {
	case !s.SystemDNS:
		s.SystemDNSActual = new(bool)
	case !s.Capabilities.HostDNS() || !s.TUN:
		s.SystemDNSError = "System DNS requires host TUN"
	case s.ServiceError != "":
		s.SystemDNSError = s.ServiceError
	case !s.Service.Active && serviceStopped(s.Service):
		s.SystemDNSActual = new(bool)
	case s.TUNError != "":
		s.SystemDNSError = s.TUNError
	case s.Service.Active && s.TUNActual != nil:
		s.SystemDNSActual = s.TUNActual
	default:
		s.SystemDNSError = "Cannot verify host TUN"
	}
}

func (a *App) systemDNSNetwork(id string, enabled bool) (tunControl, error) {
	return a.policyNetwork(id, "", enabled)
}

func (a *App) policyNetwork(id, operation string, enabled bool) (tunControl, error) {
	if !enabled || a.tunNetwork != nil {
		return a.networkFor(id, operation)
	}
	if runtime.GOOS != "linux" || os.Geteuid() != 0 || !a.serviceCapabilities().HostDNS() {
		return nil, diag.New("diagnostic.runtime.systemDNSUnavailable", "System DNS requires Linux, root and host TUN")
	}
	c, err := a.tunClient(id, operation)
	c.SystemDNS = true
	return c, err
}

func validateSystemDNS(m manifest, raw []byte) error {
	if !m.SystemDNS {
		return nil
	}
	if !m.TUN {
		return diag.New("diagnostic.runtime.systemDNSInactive", "Start and verify host TUN before enabling system DNS")
	}
	return mihomo.ValidateSystemDNS(raw)
}

// SetObservedSystemDNS keeps consent in the installation generation. Changes
// require a fresh TUN session, including on recovery of the previous generation.
func (a *App) SetObservedSystemDNS(ctx context.Context, enabled bool, review TUNReview) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 || !a.serviceCapabilities().HostDNS() {
		return diag.New("diagnostic.runtime.systemDNSUnavailable", "System DNS requires Linux, root and host TUN")
	}
	return a.locked(ctx, func() error { return a.changeSystemDNS(ctx, enabled, review) })
}

func (a *App) changeSystemDNS(ctx context.Context, enabled bool, review TUNReview) error {
	m, base, status, err := a.loadManaged(ctx)
	if err != nil {
		return err
	}
	if err := a.checkTUNReview(review, m, base.target, status); err != nil {
		return err
	}
	if serviceChanging(status) || enabled && (!m.TUN || !status.Active) {
		return diag.New("diagnostic.runtime.systemDNSInactive", "Start and verify host TUN before enabling system DNS")
	}
	if enabled {
		cfg, err := a.client(m, status.PID).Configuration(ctx)
		if err != nil {
			return err
		}
		if !cfg.TUN {
			return diag.New("diagnostic.runtime.systemDNSInactive", "Start and verify host TUN before enabling system DNS")
		}
		n, err := a.systemDNSNetwork(m.ID, m.SystemDNS)
		if err != nil {
			return err
		}
		active, err := n.Active(ctx, status.PID)
		if err != nil {
			return err
		}
		if !active {
			return diag.New("diagnostic.runtime.systemDNSInactive", "Start and verify host TUN before enabling system DNS")
		}
	}
	if enabled == m.SystemDNS {
		return nil
	}
	m.SystemDNS = enabled
	return a.publishProfileGeneration(ctx, base.target, m, base.raw, status, generationUpdate{}, nil)
}
