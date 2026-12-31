package network

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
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
	if available(p.Focus) {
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
}

func (t TerminalDraft) Changed() bool {
	return t.OriginalDefault != t.DefaultEnabled
}
