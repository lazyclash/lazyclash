package network

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Model owns one editable network dialog, including its uncommitted plan.
type Model struct {
	Open, Cancelling, Applied bool
	Kind                      string
	StartConflict             *app.StartPortConflict
	StartTerminal             bool
	SaveWarnings              []string
	Core                      *CoreDraft
	Access                    accessDraft
	Terminal                  TerminalDraft
	BypassOriginal            proxy.BypassRules
	SystemBypassChanged       bool
	TUN                       TUNDraft
	Step, Focus, ReturnFocus  string
	PointerFocus              widget.PointerFocus
	Controls                  []string
	Mixed                     textinput.Model
	Current                   app.RuntimeSettings
	Plan                      app.RuntimeSettingsPlan
	Result                    app.RuntimeSettingsResult
	Parent                    *Model // Dialog suspended while a child is open.
	query                     dnsQuery
	CopyTarget                *CopyTarget
	PendingToggle             *bool
	Problem, RefreshError     string
	Viewport                  viewport.Model
	BodyBounds                layout.Region
	editBodyRows              int // Preferred height shared by the form and YAML.
	Reveal                    bool
}

// Opening holds input for a pending read before a dialog is visible.
func (p *Model) Opening() bool { return p.Open && p.Step == "opening" }

func (p *Model) CheckLoadedAreas(locale i18n.Localizer) {
	for _, area := range p.Access.Areas {
		if area.Err != nil {
			p.Step, p.Focus, p.Problem = "load-error", "ports.retry", locale.T("access.listTooLong")
			return
		}
	}
}

func (p *Model) ApplyLabelKey() string {
	if p.Kind == "tun" {
		return "profile_settings.save"
	}
	if p.Core != nil || p.Plan.RestartRequired {
		return "ports.apply_restart"
	}
	return "ports.apply"
}

func New() Model {
	input := textinput.New()
	input.SetVirtualCursor(false)
	input.CharLimit = 16
	widget.StyleInput(&input, theme.InputBackground, false)
	view := viewport.New()
	view.SoftWrap = false
	return Model{Mixed: input, Focus: "ports.mixed", Viewport: view}
}

// The editor uses the current language, terminal dimensions and controls.
// A saved or suspended model does not retain presentation state from an old frame.
type Editor struct {
	DNSInterfaces  func(int) []string
	NewYAML        func(string) YAMLEditor
	Panel          *Model
	Rows           modal.Rows
	Locale         i18n.Localizer
	Height         int
	Shape          widget.Shape
	TUN, Busy      bool
	HideScrollbars bool
}

// Changed compares pending input to the saved values, including invalid text.
func (p *Model) Changed() bool {
	switch p.Kind {
	case IPv6ID, GeoScheduleID, DNSOverrideID:
		c := p.Core
		if c == nil || p.Step == "stale" || p.Applied {
			return false
		}
		switch p.Kind {
		case IPv6ID:
			return c.Enabled != (c.original.IPv6 == "on")
		case GeoScheduleID:
			next, err := c.original.With("geo-update-interval", strings.TrimSpace(p.Access.Inputs[GeoIntervalID].Value()))
			return err != nil || c.Enabled != (c.original.GeoAutoUpdate == "on") || next != c.original
		}
		if c.YAML != nil {
			return c.DNS != c.savedDNS || c.YAML.Value() != c.yamlOriginal
		}
		// The form owns these values again after returning from YAML.
		draft := c.DNS
		draft.DisableDNS = !c.Enabled
		draft.Nameservers = p.Access.Areas[NameserversID].Value()
		draft.Bootstrap = p.Access.Areas[bootstrapID].Value()
		draft.ProxyDNS = p.Access.Areas[proxyDNSID].Value()
		return draft != c.savedDNS || p.dnsRuleChanged()
	case "terminal":
		return p.Terminal.Changed()
	case "bypass":
		values, _, err := p.BypassValues()
		return err != nil || values != p.BypassOriginal
	case "tun":
		if draft := &p.TUN; draft.YAML != nil {
			return draft.YAML.Value() != draft.yamlSource || !draft.Settings.Equal(draft.Original)
		}
		next, _, err := p.tunProposal()
		return err != nil || !next.Equal(p.TUN.Original)
	case "auth":
		// Re-adding an account restores the hidden draft even though Save ignores it.
		prefixes, err := p.authPrefixes(p.Access.Areas[SkipAuthPrefixesID])
		return err != nil || p.AuthChanged(prefixes)
	case "lan":
		address := p.Access.Inputs[BindAddressID]
		return address != nil && (address.Value() != p.Current.ConfiguredBindAddress() || p.Access.AllowLAN != p.Current.AllowLAN)
	case "rules":
		allowed, denied := p.Textarea(AllowedNetworksID), p.Textarea(DeniedNetworksID)
		return allowed != nil && allowed.Value() != p.Current.LANAllowedIPs ||
			denied != nil && denied.Value() != p.Current.LANDisallowedIPs
	case "proxy":
		for id, enabled := range p.Access.portEnabled {
			port, on := p.Current.ProxyPort(portKinds[id])
			if enabled != on || p.portInput(id).Value() != optionalPort(int(port)) {
				return true
			}
		}
		return false
	case "control":
		values := accessValues(p.Current)
		values["ports.secret"] = p.Access.SavedSecret
		for id, field := range p.Access.Inputs {
			if field.Value() != values[id] {
				return true
			}
		}
		origins := p.Textarea("ports.origins")
		return origins != nil && (p.editedOrigins() != p.Current.AllowedOrigins || p.Access.Private != p.Current.AllowPrivateNetwork ||
			p.Access.ControlEnabled != p.Current.ExternalControlEnabled())
	}
	return false
}
