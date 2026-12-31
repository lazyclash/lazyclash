package network

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// A background snapshot can remove the focused action while the modal is
// open. Prefer the manual close action or the default switch if available.
func (p *Model) ReconcileFocus(doc modal.Document, buttons []modal.Action) bool {
	if strings.HasPrefix(p.Focus, "notification.close.") {
		return false
	}
	switch p.Kind {
	case "terminal":
		if p.Step != "edit" || !strings.HasPrefix(p.Focus, "terminal.") {
			return false
		}
	case "system", "tun":
		// A permission or status change may have removed an action.
	default:
		return false
	}
	available := func(id string) bool {
		return slices.ContainsFunc(doc.Targets, func(h layout.Region) bool { return h.ID == id }) ||
			slices.ContainsFunc(buttons, func(b modal.Action) bool { return b.ID == id })
	}
	if available(p.Focus) || p.Focus == TUNModeID && p.yamlLayout(doc).modeID == TUNModeID {
		return false
	}
	switch {
	case available("terminal.copyClose"):
		p.Focus = "terminal.copyClose"
	case available("terminal.default"):
		p.Focus = "terminal.default"
	default:
		p.Focus = "ports.cancel"
	}
	p.Reveal = true
	return true
}

type TerminalDraft struct {
	OriginalDefault, DefaultEnabled bool
	CopyFormat                      string // Local to this dialog. Only the default preference is saved.
	Removal                         TerminalRemoval
	IntegrationNotice               string
}

// Keep the confirmation tied to the shell and request it describes, even
// if a new snapshot arrives while the user is reading the dialog.
type TerminalRemoval struct {
	Shell, Integration, SessionID string
	Revision                      uint64
	Loaded, Pending               bool
}

func RemovalTarget(s shellproxy.Status) TerminalRemoval {
	return TerminalRemoval{
		Shell: s.Shell, Integration: s.Integration, SessionID: s.SessionID,
		Revision: s.Revision, Loaded: s.Loaded, Pending: s.Pending && s.Desired,
	}
}

var integrationActions = [...]shellproxy.IntegrationAction{
	shellproxy.InstallIntegration, shellproxy.UpdateIntegration, shellproxy.RepairIntegration, shellproxy.RemoveIntegration,
}

func IntegrationID(action shellproxy.IntegrationAction) string {
	return "terminal." + string(action) + "Integration"
}

func IntegrationAction(id string) shellproxy.IntegrationAction {
	for _, action := range integrationActions {
		if id == IntegrationID(action) {
			return action
		}
	}
	return ""
}

func IntegrationLabel(action shellproxy.IntegrationAction) string {
	return "dashboard.network." + string(action) + "Integration"
}

// Keep the status and actions together. Narrow terminals wrap the actions
// below the readout, then stack them in the same traversal order.
func (m Editor) TerminalIntegration(d *modal.Document, status shellproxy.Status, enabled bool) {
	if status.Integration == "" {
		return
	}
	label := m.Locale.T("network.terminalConfig.integration")
	state := m.Locale.T("terminal.integration." + status.Integration)
	var buttons []widget.ButtonSpec
	for _, action := range integrationActions {
		if !status.CanManage(action) {
			continue
		}
		id := IntegrationID(action)
		buttons = append(buttons, widget.ModalFooterButton(id, m.Locale.T(IntegrationLabel(action)), widget.ButtonOptions{
			Decorations: d.Decorations, Kind: widget.ButtonSecondary, Plain: d.Plain, Disabled: !enabled,
			Focused: d.Pointer.Keyboard(m.Panel.Focus) == id, Hovered: d.Hover == id,
		}))
	}
	available := d.Width - ansi.StringWidth(label) - 2 - ansi.StringWidth(state)
	width := 0
	for _, button := range buttons {
		width += button.Width()
	}
	if width == 0 || width > available {
		d.Value(label, state)
		if width != 0 {
			AppendAccessFields(d, 0, widget.FooterButtons(d.Width, buttons...))
		}
		return
	}
	d.PreferGap()
	prefix := layout.Pair(theme.Render(label, theme.Muted, theme.ModalBackground, false), state, d.Width-width)
	AppendAccessFields(d, 0, layout.Block{Lines: []string{prefix}}, widget.FooterButtons(width, buttons...))
}

func (t TerminalDraft) Changed() bool {
	return t.OriginalDefault != t.DefaultEnabled
}
