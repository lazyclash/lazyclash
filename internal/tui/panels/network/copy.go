package network

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (p *Model) CopyCredentialField(action string) string {
	if p.Kind == "control" && action == "ports.copyControlSecret" {
		return "ports.secret"
	}
	if p.Kind == "auth" {
		if control, i := p.Access.Auth.target(action); control == "copy" {
			return AuthRowID("password", i)
		}
	}
	return ""
}

func (p *Model) CanCopyAccessValue(action string) bool {
	if !p.Open || p.Step != "edit" {
		return false
	}
	if field := p.CopyCredentialField(action); field != "" {
		return p.CredentialCopyValue(field) != ""
	}
	if p.Kind != "control" || p.Access.Inputs == nil || !p.Current.ExternalControlEnabled() || !p.Access.ControlEnabled {
		return false
	}
	switch action {
	case "ports.copyHTTPControl":
		return p.Field("ports.address").Value() == p.Current.HTTPControllerAddress() && p.Current.ControllerPort != 0
	case "ports.copyHTTPSControl":
		return p.Access.Sections["ports.tlsSection"] && p.Current.HTTPSAddress != "" && p.Field("ports.https").Value() == p.Current.HTTPSAddress
	default:
		return false
	}
}

func (p *Model) CredentialCopyValue(field string) string {
	if input := p.Field(field); input != nil {
		return input.Value()
	}
	if field == "ports.secret" {
		return p.Access.SavedSecret
	}
	return ""
}

func CopyHint(id string) string {
	switch id {
	case "ports.copyControlSecret":
		return "access.copySecret"
	case "ports.copyHTTPControl":
		return "access.copyHTTPControl"
	case "ports.copyHTTPSControl":
		return "access.copyHTTPSControl"
	case "terminal.copyApply":
		return "network.manualConfig.apply"
	case "terminal.copyClose":
		return "network.manualConfig.close"
	case "terminal.copyCredentialHTTP", "terminal.copyCredentialSOCKS", "terminal.copyHTTP", "terminal.copySOCKS":
		return "network.manualConfig." + strings.TrimPrefix(id, "terminal.")
	case "terminal.copyActivation":
		return "terminal.activationCopy"
	}
	if strings.HasPrefix(id, "ports.auth.copy.") {
		return "access.copyPassword"
	}
	return ""
}

// Reject late clipboard results when navigation, the owner, or its port changed.
type CopyTarget struct {
	Action, Page, Dialog, Shell, Format string
	Source                              corestatus.ListSource
	Port                                int
}

const CopyAccountPrefix = "ports.copyUser."

func CopyAccountID(index int) string { return CopyAccountPrefix + strconv.Itoa(index) }

const CopyAddressID = "settings.copyProxyAddress"

func (p *Model) copyAddressHint() string {
	if p.Current.ProxyUserCount > 0 {
		return CopyAddressID
	}
	return "settings.copyPlainProxyAddress"
}

// Copy the published endpoint, never an unsaved port or an account password
// from an editor. Keep the label explicit when a different port is drafted.
func (m Editor) savedProxyAddress(d *modal.Document) {
	p := m.Panel
	user := ""
	if p.Current.ProxyUserCount > 0 {
		user = m.Locale.T("settings.proxyUserinfo")
	}
	address := p.Current.ProxyAddress(user)
	if address == "" {
		return
	}
	label := m.Locale.T("settings.proxyAddress")
	if p.Changed() {
		label = m.Locale.T("access.savedAddress")
	}
	d.Label(label)
	lines := termtext.WrapProxyAddress(m.Locale.ProxyAddress(address), d.Width)
	for _, line := range lines[:len(lines)-1] {
		d.Line(line)
	}
	last := lines[len(lines)-1]
	button := m.copyButton(CopyAddressID, p.copyAddressHint(), true)
	if ansi.StringWidth(last)+ansi.StringWidth(button.Lines[0])+1 > d.Width {
		d.Line(last)
		AppendAccessFields(d, 0, button)
	} else {
		AppendAccessFields(d, 1, layout.Block{Lines: []string{theme.Render(last, theme.Foreground, theme.ModalBackground, false)}}, button)
	}
}
