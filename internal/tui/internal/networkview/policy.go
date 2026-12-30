package networkview

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Detail identifies a settings row and the dialog it opens. Being able to
// open a dialog does not imply permission to change the host or desktop.
type Detail struct {
	ID, Kind string
}

const (
	TerminalDetails = "network.terminalDetails"
	SystemDetails   = "network.systemDetails"
	TUNDetails      = "network.tunDetails"
	BypassDetails   = "network.bypassDetails"
)

func (o State) HasDesktop() bool {
	return o.Snapshot.Capabilities.SystemProxy.Supported
}

func (o State) Details() []Detail {
	desktop := Detail{SystemDetails, "system"}
	if o.Snapshot.Installed {
		return []Detail{
			{TerminalDetails, "terminal"},
			desktop,
			{TUNDetails, "tun"},
			{BypassDetails, "bypass"},
		}
	}
	if o.HasDesktop() {
		return []Detail{desktop}
	}
	return nil
}

func (o State) FirstDetail() string {
	if rows := o.Details(); len(rows) > 0 {
		return rows[0].ID
	}
	return ""
}

func (o State) CanOpenSettings() bool { return o.FirstDetail() != "" }

func (o State) CanConfigure() bool {
	return !o.Busy && !o.StateUnavailable && o.CanOpenSettings()
}

// Keep the last observed switch position until a write is confirmed.
func (o State) SliderValue(id string) (bool, bool) {
	o.Busy, o.PendingOperation = false, ""
	var control widget.StatusControl
	switch id {
	case "terminal.toggle":
		control = o.TerminalStatus()
	case "system.toggle":
		control = o.DesktopStatus()
	case "tun.toggle":
		control = o.TUNStatus()
	default:
		return false, false
	}
	return control.Toggle.On, control.Toggle.Enabled()
}

func (o State) desktopPending() bool { return strings.HasPrefix(o.PendingOperation, "system-proxy:") }

// Details can turn off any active desktop proxy, even when the main switch
// is off because the desktop points elsewhere.
func (o State) DesktopAction() string {
	if !o.HasDesktop() || o.StateUnavailable || o.Busy || o.desktopPending() {
		return ""
	}
	s := o.Snapshot.SystemProxy
	if s.CanDisable {
		return "system.disable"
	}
	if s.CanEnable {
		return "system.enable"
	}
	return ""
}

func (o State) HasAutomaticTerminal() bool {
	state := o.Snapshot.TerminalProxy.State
	return state != "" && state != "unsupported"
}

func (o State) CanEditTerminalDefault() bool {
	return o.HasAutomaticTerminal() && o.Snapshot.TerminalProxy.Integration != "removing"
}

// The listener can require authentication even when the saved configuration
// has no accounts. This observation alone cannot tell us which side changed.
func TerminalAuthMismatch(s app.Snapshot) bool {
	return s.TerminalListenerIssue() == app.TerminalAuthMismatch
}

// The terminal switch edits the saved request, not the shell acknowledgment.
// Turning it off must remain possible while waiting for a listener or credentials.
func (o State) terminal() (on bool, action string) {
	s := o.Snapshot
	t := s.TerminalProxy
	on = t.Desired
	if o.StateUnavailable || t.Integration == "removing" {
		return on, ""
	}
	switch t.State {
	case "unsupported":
		if !s.TerminalCanOpenBash() {
			return false, ""
		}
		on = false
	case "off", "disabling", "incomplete":
		// Enabling must still repair a missing startup file, including
		// when an earlier request is waiting for that file to be loaded.
		on = false
	case "on", "enabling":
		on = true
	case "uninstalled", "pending", "waiting", "syncing", "customized":
		// The saved request remains authoritative while the hook catches up.
	case "error":
		if t.Revision == 0 {
			return on, "" // No trusted direction to invert.
		}
		// If off failed, the shell still owns the addresses. Offer another
		// off even when the core has stopped since the failed attempt.
		on = t.Desired || t.Managed
	default:
		return on, ""
	}
	if o.Busy || o.PendingOperation == "terminal-proxy" {
		return on, ""
	}
	if !on {
		if !s.Installed || corestatus.ControlIssue(s, o.Locale) != "" || !s.Service.Active && !s.TerminalCanStart() {
			return on, ""
		}
		switch s.TerminalListenerIssue() {
		case app.TerminalAuthMismatch, app.TerminalPortDisabled, app.TerminalAccessDenied, app.TerminalBindExcluded:
			return on, ""
		}
	}
	return on, "terminal.toggle"
}

func (o State) TerminalAction() string {
	_, action := o.terminal()
	return action
}

func (o State) CanEditTUN() bool {
	switch o.PendingOperation {
	case "tun", "tun.enabling", "tun.disabling":
		return false
	}
	return !o.Busy && o.TUNIssue() == ""
}

// A route check failed after Mihomo reported an open listener. A missing
// snapshot alone has no such diagnostic and retains the usual policy editor.
func (o State) TUNRoutingUnknown() bool {
	s := o.Snapshot
	return s.Service.Active && s.TUNActual == nil && s.TUNError != ""
}

// Review uncertain routes and confirmed policy mismatches in settings.
func (o State) CanReviewTUN() bool {
	s := o.Snapshot
	mismatch := s.Service.Active && s.TUNActual != nil && *s.TUNActual != s.TUN
	return (s.Capabilities.TUNNeedsRepair || s.TUNOccupied || s.TUNNetworkError || o.TUNRoutingUnknown() || mismatch) && o.CanEditTUN()
}

// TUNIssue guards editing and the final host confirmation, not read-only help.
func (o State) TUNIssue() string {
	if o.StateUnavailable {
		return o.Locale.T("dashboard.status.unknown")
	}
	if !o.Snapshot.Capabilities.TUN.Supported {
		return o.Locale.T("dashboard.control.tunHint")
	}
	return corestatus.ControlIssue(o.Snapshot, o.Locale)
}
