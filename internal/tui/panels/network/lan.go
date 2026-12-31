package network

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	AccessRulesID     = "settings.accessRules"
	ProxyAuthID       = "settings.proxyAuth"
	AllowLANID        = "ports.allowLAN"
	BindAddressID     = "ports.bindAddress"
	AllowedNetworksID = "ports.allowedNetworks"
	DeniedNetworksID  = "ports.deniedNetworks"
)

func (p *Model) initNetworkAccess() {
	p.Focus = p.FirstField()
	if p.Kind == "lan" {
		p.Access.AllowLAN = p.Current.AllowLAN
		v := textinput.New()
		v.SetVirtualCursor(false)
		v.SetValue(p.Current.ConfiguredBindAddress())
		p.Access.Inputs[BindAddressID] = &v
		return
	}
	p.Access.Areas = map[string]*textarea.Model{
		AllowedNetworksID: widget.NewTextarea(p.Current.LANAllowedIPs, "192.168.1.0/24", 3),
		DeniedNetworksID:  widget.NewTextarea(p.Current.LANDisallowedIPs, "192.168.1.50/32", 2),
	}
}

func (p *Model) resetRules() {
	p.Textarea(AllowedNetworksID).SetValue(mihomo.DefaultLANAllowedIPs)
	p.Textarea(DeniedNetworksID).Reset()
	p.Focus, p.Reveal, p.Problem = AllowedNetworksID, true, ""
}

// Start with the loaded settings. Equivalent formatting in a field must not
// turn an inherited value into an instance override.
func (p *Model) AccessRules() (app.RuntimeSettings, map[string]error) {
	s := p.Current
	issues := make(map[string]error)
	if p.Kind == "lan" {
		s.AllowLAN = p.Access.AllowLAN
		if !s.AllowLAN {
			return s, issues
		}
		address, err := mihomo.NormalizeBindAddress(p.Field(BindAddressID).Value())
		if err != nil {
			issues[BindAddressID] = err
		} else if address != s.ConfiguredBindAddress() {
			s.BindAddress = address
		}
		return s, issues
	}
	for _, field := range []struct {
		id    string
		value *string
	}{{AllowedNetworksID, &s.LANAllowedIPs}, {DeniedNetworksID, &s.LANDisallowedIPs}} {
		normalized, err := mihomo.NormalizePrefixes(p.Textarea(field.id).Value())
		if err != nil {
			issues[field.id] = err
		} else {
			current, err := mihomo.NormalizePrefixes(*field.value)
			if err != nil || current != normalized {
				*field.value = normalized
			}
		}
	}
	return s, issues
}

func (m Editor) drawNetworkAccess(d *modal.Document) {
	p := m.Panel
	next, issues := m.Panel.AccessRules()
	d.Disabled = func(id string) bool { return id == "ports.save" && (len(issues) > 0 || next == p.Current) }
	if p.Kind == "lan" {
		m.ControlSwitch(d, AllowLANID, m.Locale.T("settings.allowLAN"), p.Access.AllowLAN)
		d.Blank()
		label := m.Locale.T("settings.bindAddress")
		if !p.Access.AllowLAN {
			d.Label(label)
			d.Line(theme.Render(p.Current.ConfiguredBindAddress(), theme.Muted, theme.ModalBackground, false))
			d.Blank()
			d.Line(theme.Render(m.Locale.T("access.bindReadOnly"), theme.Muted, theme.ModalBackground, false))
			return
		}
		input := p.Field(BindAddressID)
		input.Err = issues[BindAddressID]
		columns := widget.NewFieldLayout(d.Width, widget.TextFieldWidth, m.Rows.Icons, widget.InputLabel{Text: label})
		AppendAccessFields(d, 0, m.accessFieldBlock(BindAddressID, label, columns))
		m.drawBindChoices(d, columns)
		if input.Err != nil {
			d.Line(theme.Render(layout.Clean(m.Locale.Error(input.Err)), theme.Error, theme.ModalBackground, false))
		}
		d.Blank()
		hint := "access.bindHint"
		if len(p.Access.BindMenu.items) == 0 {
			hint = "access.bindManualHint"
		}
		if address := next.ConfiguredBindAddress(); len(issues) == 0 && address != p.Current.ConfiguredBindAddress() {
			d.Line(theme.Render(m.Locale.T("ports.bindChange", address), theme.Muted, theme.ModalBackground, false))
		} else {
			d.Line(theme.Render(m.Locale.T(hint), theme.Muted, theme.ModalBackground, false))
		}
		return
	}
	d.Line(theme.Render(m.Locale.T("access.rulesHint"), theme.Muted, theme.ModalBackground, false))
	compact := d.Width < 40 && m.Height <= 24
	allowHeight := 3
	if compact {
		allowHeight = 2
	}
	if area := p.Textarea(AllowedNetworksID); area.Height() != allowHeight {
		area.SetHeight(allowHeight)
	}
	for _, field := range []struct{ id, key string }{
		{AllowedNetworksID, "lan-allowed-ips"}, {DeniedNetworksID, "lan-disallowed-ips"},
	} {
		if !compact || field.id == DeniedNetworksID {
			d.Blank()
		}
		d.Label(m.Locale.T(AccessKey(field.id)) + "  " + theme.Render(field.key, theme.Muted, theme.ModalBackground, false))
		err := issues[field.id]
		m.Textarea(d, field.id, err != nil)
		if err != nil {
			d.Line(theme.Render(layout.Clean(m.Locale.Error(err)), theme.Error, theme.ModalBackground, false))
		} else if field.id == AllowedNetworksID {
			if strings.TrimSpace(p.Textarea(field.id).Value()) == "" {
				d.Line(theme.Render(m.Locale.T("access.emptyAllowWarning"), theme.Warning, theme.ModalBackground, false))
			} else {
				d.Line(theme.Render(m.Locale.T("access.defaultAllowHint"), theme.Muted, theme.ModalBackground, false))
			}
		}
		if p.Focus == field.id {
			d.FocusedRowEnd = len(d.Lines)
		}
	}
}

func (m Editor) reviewNetworkAccess(d *modal.Document) {
	p := m.Panel
	before, after := p.Plan.Current, p.Plan.Proposed
	if p.Kind == "lan" {
		if before.AllowLAN != after.AllowLAN {
			from, to := m.Locale.T("dashboard.control.off"), m.Locale.T("dashboard.control.on")
			if !after.AllowLAN {
				from, to = to, from
			}
			d.ReviewRow(m.Locale.T("settings.allowLAN"), from+" → "+to)
		}
		old, next := before.ConfiguredBindAddress(), after.ConfiguredBindAddress()
		if old != next {
			d.ReviewRow(m.Locale.T("settings.bindAddress"), old+" → "+next)
		} else if after.AllowLAN && !slices.Contains(p.SaveWarnings, "ports.openLAN") {
			d.ReviewRow(m.Locale.T("settings.bindAddress"), next)
		}
		return
	}
	for _, field := range []struct{ id, old, next string }{
		{AllowedNetworksID, before.LANAllowedIPs, after.LANAllowedIPs},
		{DeniedNetworksID, before.LANDisallowedIPs, after.LANDisallowedIPs},
	} {
		if field.old != field.next {
			show := func(s string) string {
				if s != "" {
					return strings.Join(strings.Fields(s), ", ")
				}
				if field.id == AllowedNetworksID {
					return m.Locale.T("access.denyAll")
				}
				return m.Locale.T("access.unset")
			}
			d.ReviewRow(m.Locale.T(AccessKey(field.id)), show(field.old)+" → "+show(field.next))
		}
	}
}

func AccessRulesSummary(s app.RuntimeSettings, locale i18n.Localizer) string {
	if s.LANAllowedIPs == mihomo.DefaultLANAllowedIPs && s.LANDisallowedIPs == "" {
		return locale.T("access.rulesDefault")
	}
	if s.DeniesAllSources() {
		return locale.T("access.rulesDenyAll")
	}
	return locale.T("access.rulesCounts", len(strings.Fields(s.LANAllowedIPs)), len(strings.Fields(s.LANDisallowedIPs)))
}

// Access policy and accounts also apply to local clients. These links remain
// available when the LAN listener is disabled or its switch is still a draft.
func (m Editor) accessLinks(d *modal.Document) {
	p, tr := m.Panel, m.Locale.T
	users := tr("settings.authNotConfigured")
	switch count := p.Current.ProxyUserCount; {
	case count == 1:
		users = tr("settings.authOneUser")
	case count > 1:
		users = tr("settings.authUserCount", count)
	}
	d.Blank()
	for _, link := range []struct{ id, value string }{
		{AccessRulesID, AccessRulesSummary(p.Current, m.Locale)},
		{ProxyAuthID, users},
	} {
		m.Rows.Choice(d, link.id, tr(link.id)+"  ·  "+link.value, p.Focus, "", " "+m.Rows.Icons.Glyph(widget.IconDetail))
		if i := len(d.Targets) - 1; i >= 0 && d.Targets[i].ID == link.id {
			d.Targets[i].Tooltip = layout.Tooltip{Owner: link.id, Text: tr(link.id + ".tooltip"), HasConfigKey: true}
		}
	}
}
