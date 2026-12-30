package shellproxy

import (
	"errors"
	"os"

	"github.com/nelvko/lazyclash/internal/diag"
)

var ErrUninstallPending = diag.New("diagnostic.shell.activationPending", "Another terminal is waiting to load this integration. Activate or cancel it there before removing the integration.")
var errIntegrationChanged = diag.New("diagnostic.shell.integrationChanged", "The shell or its integration changed. Reopen Terminal Proxy settings and try again.")

type IntegrationAction string

const (
	InstallIntegration IntegrationAction = "install"
	UpdateIntegration  IntegrationAction = "update"
	RepairIntegration  IntegrationAction = "repair"
	RemoveIntegration  IntegrationAction = "remove"
)

// CanManage uses the startup files, independently of the live proxy state.
func (s Status) CanManage(action IntegrationAction) bool {
	if !installerShell(s.Shell) || s.State == "unsupported" {
		return false
	}
	switch action {
	case InstallIntegration:
		return s.Integration == "uninstalled"
	case UpdateIntegration:
		return s.Integration == "outdated"
	case RepairIntegration:
		return s.Integration == "incomplete"
	case RemoveIntegration:
		// A new login file or ZDOTDIR can shadow an intact reference.
		// The receipt still identifies the original file for removal.
		if s.Integration == "conflict" {
			d, ok := errors.AsType[*diag.Error](s.Diagnostic)
			return ok && d.Code == "diagnostic.shell.startupMoved"
		}
		return s.Integration == "installed" || s.Integration == "outdated" || s.Integration == "incomplete" || s.Integration == "removing"
	}
	return false
}

// ManageCurrent binds a manual action to the verified caller, never to the
// shell format selected for copying commands. Only removal may need a worker.
func (m *Manager) ManageCurrent(shell string, action IntegrationAction) (string, error) {
	owner, err := m.currentOwner()
	if err != nil {
		return "", err
	}
	if shell != owner.Shell || !installerShell(shell) {
		return "", errIntegrationChanged
	}
	switch action {
	case RemoveIntegration:
		return m.requestUninstall(owner)
	case InstallIntegration, UpdateIntegration, RepairIntegration:
	default:
		return "", errIntegrationChanged
	}
	if record, loaded, err := m.checkedLoadedSession(owner); err != nil {
		return "", err
	} else if loaded && record.Temporary {
		return "", errIntegrationChanged
	}
	if _, err := m.findUninstallTicket(owner); err == nil {
		return "", errIntegrationChanged
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return "", m.install(shell, action)
}
