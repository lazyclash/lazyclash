package tun

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/process"
	"github.com/nelvko/lazyclash/internal/store"
)

func (c *Client) Check(ctx context.Context) error {
	if err := c.VerifyAuthorization(); err != nil {
		return err
	}
	owner, err := Current()
	if err != nil {
		return err
	}
	if owner.PID != 0 && !c.Owns(owner) {
		return &OccupiedError{owner}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return CheckDevice()
}

func (c *Client) acquire(ctx context.Context) error {
	if c.lock != nil || !c.Identity.valid() {
		return errors.New("invalid or nested TUN operation")
	}
	r, err := localRegistry()
	if err != nil {
		return err
	}
	if err := trustedDir(r.directory, false); err != nil {
		return err
	}
	f, err := lockNamespace(ctx)
	if err != nil {
		return err
	}
	c.registry = r
	c.lock = f
	if !ValidOperation(c.Operation) {
		c.Operation = NewOperation()
	}
	return nil
}

func (c *Client) Lock(ctx context.Context, pid int, invocation string, cfg mihomo.TUNConfig) error {
	if err := c.acquire(ctx); err != nil {
		return err
	}
	owner, err := c.registry.find()
	if err != nil {
		c.Unlock()
		return err
	}
	c.expected, c.current, c.pid = cfg, owner, pid
	c.invocationHash = invocationHash(invocation)
	return nil
}

func (c *Client) Prepare(ctx context.Context) error {
	if c.lock == nil {
		return errors.New("TUN lock required for activation")
	}
	if err := c.VerifyAuthorization(); err != nil {
		return err
	}
	if err := VerifyProcess(c.pid, c.CoreUID, true); err != nil {
		return err
	}
	st, err := process.ReadStat(c.pid)
	if err != nil {
		return err
	}
	old := c.current
	p := resources(c.expected)
	if !c.expected.AutoRoute && c.expected.Inet6Address == nil {
		// Omitted addresses mean native defaults, unlike an explicit [].
		p.Table = c.expected.Table
		if p.Table == 0 {
			p.Table = 2022
		}
		p.IPv6 = true
	}
	o := Owner{Identity: c.Identity, UID: os.Geteuid(), PID: c.pid, StartTicks: st.StartTicks,
		Namespace: c.registry.namespace, PIDNamespace: c.registry.pidNamespace, Boot: c.registry.boot,
		Operation: c.Operation, Phase: Preparing, Resources: p, InvocationHash: c.invocationHash}
	if old.PID != 0 {
		if !c.Owns(old) || old.PID != c.pid || old.StartTicks != st.StartTicks {
			return &OccupiedError{old}
		}
		if o.InvocationHash != "" && old.InvocationHash != "" && o.InvocationHash != old.InvocationHash {
			return errors.New("service launch changed during TUN activation")
		}
		if o.InvocationHash == "" {
			o.InvocationHash = old.InvocationHash
		}
		o.Previous, err = old.previousFor(p)
		if err != nil {
			return err
		}
		if err := old.checkRuleOwnership(); err != nil {
			return err
		}
	}
	c.existingLinks, err = old.checkDevice(p.Device)
	if err != nil {
		return err
	}
	if p.Table != 0 && (old.Table != p.Table || old.Rule != p.Rule || old.Fallback != p.Fallback) {
		state, err := p.inspectRoutes()
		if err != nil {
			return err
		}
		if err := state.checkConflicts(old, p); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.publish(o)
}

func (c *Client) Commit(ctx context.Context, pid int, cfg mihomo.TUNConfig) error {
	o := c.current
	if c.lock == nil || !c.Owns(o) || o.Phase != Preparing || o.Operation != c.Operation || pid != o.PID {
		return errors.New("lost TUN operation ownership")
	}
	if !c.expected.Matches(cfg) {
		return errors.New("Mihomo did not apply the requested TUN settings")
	}
	if err := VerifyProcess(pid, c.CoreUID, true); err != nil {
		return err
	}
	alive, err := c.registry.alive(o)
	if err != nil || !alive {
		return errors.New("Mihomo changed during the TUN operation")
	}
	p := resources(cfg)
	index, err := p.verifyLink(&cfg)
	if err != nil {
		return err
	}
	if name, existed := c.existingLinks[index]; existed {
		return deviceConflict(name)
	}
	p.NativeName = c.expected.Device == ""
	p.Index = index
	state, err := p.inspectRoutes()
	if err != nil {
		return err
	}
	if err := state.verify(p); err != nil {
		return err
	}
	if old := o.Previous; old != nil {
		if old.Device != p.Device && old.Device != "" {
			if err := old.linkGone(); err != nil {
				return err
			}
		}
		if old.Table != 0 && (old.Table != p.Table || old.Rule != p.Rule || old.Fallback != p.Fallback) {
			obsolete, err := old.inspectRoutes()
			if err != nil {
				return err
			}
			if err := obsolete.checkRetired(*old, p); err != nil {
				return err
			}
		}
	}
	// Existing sessions carry the previous resources through reload and
	// rollback, even if Mihomo recreates the link with a different index.
	activate := o.Previous == nil
	o.Resources = p
	o.Previous = nil
	o.Phase = Active
	o.RulesDigest = state.fingerprint()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.publish(o); err != nil {
		return err
	}
	if activate && c.StartWatch != nil {
		release, err := watchRelease(c.registry.path(o.UID))
		if err != nil {
			return err
		}
		defer release.Close()
		return c.StartWatch(o, release)
	}
	return nil
}

func (c *Client) Active(ctx context.Context, pid int, cfg mihomo.TUNConfig) (bool, error) {
	o, err := Current()
	if err != nil {
		return false, err
	}
	if o.PID == 0 {
		return false, nil
	}
	if !c.Owns(o) {
		return false, &OccupiedError{o}
	}
	if o.Phase != Active || o.PID != pid {
		return false, errors.New("TUN ownership is not committed for this core")
	}
	if err := VerifyProcess(pid, c.CoreUID, true); err != nil {
		return false, err
	}
	if err := o.Resources.matchListener(cfg); err != nil {
		return false, err
	}
	if _, err := o.verifyLink(&cfg); err != nil {
		return false, err
	}
	state, err := o.inspectRoutes()
	if err != nil {
		return false, err
	}
	if err := state.verify(o.Resources); err != nil {
		return false, err
	}
	if err := state.verifyFingerprint(o.RulesDigest); err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Client) Withdraw(ctx context.Context) error {
	if c.lock == nil {
		return errors.New("TUN lock required before deactivation")
	}
	o := c.current
	if o.PID == 0 || !c.Owns(o) {
		return nil
	} // saved, dormant policy
	if o.PID != c.pid {
		return errors.New("TUN belongs to another core process")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := o.checkRuleOwnership(); err != nil {
		return err
	}
	o.Operation = c.Operation
	o.Phase = Closing
	return c.publish(o)
}

func (c *Client) Release(ctx context.Context) error {
	if c.lock == nil {
		return errors.New("TUN lock required before release")
	}
	o := c.current
	if o.PID == 0 || !c.Owns(o) {
		return nil
	}
	if o.PID != c.pid {
		return errors.New("cannot release another TUN process")
	}
	timeout, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for {
		err := o.released()
		if err == nil {
			return c.publish(Owner{})
		}
		select {
		case <-timeout.Done():
			return err
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Cleanup is called after the manager has reaped the service. A damaged
// configuration is not needed to identify an orphaned reservation.
func (c *Client) Cleanup(ctx context.Context, completed string) error {
	if !c.Granted {
		return nil
	}
	if err := c.acquire(ctx); err != nil {
		return err
	}
	defer c.Unlock()
	o, raw, err := c.registry.read(os.Geteuid())
	if err != nil || raw == nil {
		return err
	}
	if !c.Owns(o) {
		return nil
	}
	if o.Boot == c.registry.boot {
		live, err := c.registry.alive(o)
		if err != nil {
			return err
		}
		if live {
			return errors.New("Mihomo is still running. TUN ownership retained")
		}
		if err := o.afterExit(completed); err != nil {
			if cleanupErr := o.cleanSystemRules(); cleanupErr != nil {
				return &ResidualError{errors.Join(err, cleanupErr)}
			}
			if err := o.afterExit(completed); err != nil {
				return &ResidualError{err}
			}
		}
	}
	return store.Remove(c.registry.path(o.UID), raw)
}
