package network

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	IPv6ID        = "settings.ipv6"
	DNSOverrideID = "settings.dnsOverride"
	KeepAliveID   = "settings.tcpKeepAlive"
	CoreEnabledID = "ports.coreEnabled"
	IdleID        = "ports.keepAliveIdle"
	IntervalID    = "ports.keepAliveInterval"
	NameserversID = "ports.nameservers"
	ModePrefix    = "ports.dnsMode."
	IPv6Prefix    = "ports.dnsIPv6."
)

// CoreDraft tracks a core settings edit against one installed generation.
type CoreDraft struct {
	dnsEditor
	generation   string
	original     mihomo.GeneralSettings
	DNS          mihomo.DNSOverride
	savedDNS     mihomo.DNSOverride
	Enabled      bool
	Edit         app.CoreSettingsEdit
	Confirmation *app.CoreRestartConfirmation
}

func (m Editor) coreChoices(prefix string) widget.Segmented {
	options := m.Panel.dnsChoices(prefix, m.Locale)
	options.PointerFocus = m.Panel.PointerFocus
	options.Shape, options.Plain, options.Hovered = m.Shape, m.Rows.Plain, m.Rows.Hover
	return options
}

func (p *Model) dnsChoices(prefix string, locale i18n.Localizer) widget.Segmented {
	options := widget.Segmented{Surface: theme.ModalBackground, Focused: p.Focus, Disabled: !p.Core.Enabled}
	if prefix == scopePrefix {
		options.Items = []widget.Segment{{ID: exactID, Label: locale.T("dns.exact")}, {ID: suffixID, Label: locale.T("dns.suffix")}}
		options.Selected = exactID
		if p.Core.suffix {
			options.Selected = suffixID
		}
		return options
	}
	options.Items = []widget.Segment{{ID: prefix, Label: locale.T("dns.inherit")}}
	dns := p.Core.DNS
	if !p.Core.Enabled {
		dns = p.Core.savedDNS
	}
	if prefix == ModePrefix {
		options.Selected = prefix + dns.EnhancedMode
		options.Items = append(options.Items, widget.Segment{ID: prefix + "fake-ip", Label: "Fake-IP"}, widget.Segment{ID: prefix + "redir-host", Label: "Redir-Host"})
	} else {
		options.Selected = prefix + dns.IPv6
		options.Items = append(options.Items, widget.Segment{ID: prefix + "on", Label: locale.T("dashboard.control.on")}, widget.Segment{ID: prefix + "off", Label: locale.T("dashboard.control.off")})
	}
	return options
}

// Tab moves between fields. Arrow keys move within a segmented choice.
// Re-enter each group at its saved choice, even after wrapping on narrow screens.
func (p *Model) dnsTabStop(id string, locale i18n.Localizer) bool {
	if slices.Contains(dnsTabs, id) {
		return id == p.Core.tab
	}
	for _, prefix := range []string{ModePrefix, IPv6Prefix, scopePrefix} {
		if strings.HasPrefix(id, prefix) {
			options := p.dnsChoices(prefix, locale)
			if options.Contains(options.Focused) {
				return id == options.Focused
			}
			return id == options.Selected
		}
	}
	return true
}

func (m Editor) CoreProposal() (app.CoreSettingsEdit, bool) {
	p := m.Panel
	c := p.Core
	edit := app.CoreSettingsEdit{Generation: c.generation}
	if p.Kind == IPv6ID {
		edit.IPv6 = "off"
		if c.Enabled {
			edit.IPv6 = "on"
		}
		return edit, edit.IPv6 != c.original.IPv6
	}
	if p.Kind == DNSOverrideID {
		if c.page != "" {
			return edit, false
		}
		next := c.savedDNS
		if c.Enabled {
			next = c.DNS
			if !m.readDNS(&next) {
				return edit, false
			}
		}
		next.Enabled = c.Enabled
		edit.DNS = &next
		return edit, next != c.savedDNS
	}
	k, id, err := p.keepAliveProposal(false)
	if err != nil {
		p.Problem, p.Focus, p.Reveal, p.Field(id).Err = m.Locale.T("keepalive.invalid"), id, true, err
		return edit, false
	}
	edit.KeepAlive = &k
	return edit, k != c.original.KeepAlive()
}

// Only the exit check includes timers that would reappear on re-enabling.
func (p *Model) keepAliveProposal(includeHidden bool) (mihomo.KeepAliveSettings, string, error) {
	c := p.Core
	k := c.original.KeepAlive()
	k.Enabled = c.Enabled
	if k.Enabled || includeHidden {
		for _, id := range []string{IdleID, IntervalID} {
			input := p.Access.Inputs[id]
			v := strings.TrimSpace(input.Value())
			if v == "" {
				continue // Clearing a timer retains the saved interval.
			}
			key := "keep-alive-idle"
			if id == IntervalID {
				key = "keep-alive-interval"
			}
			next, err := c.original.With(key, v)
			if err != nil {
				return k, id, err
			}
			if id == IdleID {
				k.Idle = next.KeepAliveIdle
			} else {
				k.Interval = next.KeepAliveInterval
			}
		}
	}
	return k, "", nil
}

func (m Editor) CoreFields(d *modal.Document) {
	p := m.Panel
	c := p.Core
	if p.Kind == IPv6ID {
		m.ControlSwitch(d, CoreEnabledID, m.Locale.T(IPv6ID), c.Enabled)
		if m.TUN {
			d.Line(theme.Render(m.Locale.T("settings.ipv6TUN"), theme.Muted, theme.ModalBackground, false))
		}
		return
	}
	if p.Kind == KeepAliveID {
		m.ControlSwitch(d, CoreEnabledID, m.Locale.T("keepalive.enable"), c.Enabled)
		d.Blank()
		idle := widget.InputLabel{Text: m.Locale.T("settings.keepAliveIdle"), Unit: m.Locale.T("keepalive.seconds")}
		interval := widget.InputLabel{Text: m.Locale.T("settings.keepAliveInterval"), Unit: idle.Unit}
		columns := widget.NewFieldLayout(d.Width, 16, m.Rows.Icons, idle, interval)
		m.keepAliveInput(d, columns, IdleID, idle, c.original.KeepAliveIdle)
		if !c.Enabled {
			d.Blank()
		}
		m.keepAliveInput(d, columns, IntervalID, interval, c.original.KeepAliveInterval)
		if c.Enabled {
			d.Line(theme.Render(m.Locale.T("keepalive.description"), theme.Muted, theme.ModalBackground, false))
			if p.Focus == IdleID || p.Focus == IntervalID {
				d.FocusedRowEnd = len(d.Lines)
			}
		}
		return
	}
	m.dnsFields(d)
}

func (m Editor) dnsBasic(d *modal.Document) {
	p := m.Panel
	c := p.Core
	m.ControlSwitch(d, CoreEnabledID, m.Locale.T("dns.enable"), c.Enabled)
	d.Line(theme.Render(m.Locale.T("dns.description"), theme.Muted, theme.ModalBackground, false))
	if m.TUN {
		d.Line(theme.Render(m.Locale.T("dns.tun"), theme.Warning, theme.ModalBackground, false))
	}
	d.Blank()
	for _, pair := range [][2]string{{ModePrefix, "dns.mode"}, {IPv6Prefix, "dns.ipv6"}} {
		d.PreferGap()
		options := m.coreChoices(pair[0])
		label := m.Locale.T(pair[1])
		if room := d.Width - ansi.StringWidth(label) - 2; options.Rows(room) == 1 {
			block := options.Layout(room)
			padded := layout.Pad(label, d.Width-ansi.StringWidth(block.Lines[0]))
			AppendAccessFields(d, 0, layout.Block{Lines: []string{padded}}, block)
		} else {
			d.Line(label)
			AppendAccessFields(d, 0, options.Layout(d.Width))
		}
	}
	if c.Enabled {
		d.Blank()
		label, below := modal.FieldRule(m.Locale.T("dns.upstreams"), m.Locale.T("dns.upstreamRule"), d.Width)
		d.Line(label)
		m.Textarea(d, NameserversID, p.Problem != "" && p.Focus == NameserversID)
		if below != "" {
			d.Line(below)
			if p.Focus == NameserversID {
				d.FocusedRowEnd = len(d.Lines)
			}
		}
		return
	}
	d.Blank()
	d.ReviewRow(m.Locale.T("dns.upstreams"), m.savedDNSCount(c.savedDNS.Nameservers))
}

func (m Editor) keepAliveInput(d *modal.Document, columns widget.FieldLayout, id string, label widget.InputLabel, saved string) {
	if !m.Panel.Core.Enabled {
		d.ReviewRow(label.Text, m.Locale.T("settings.seconds", saved))
		return
	}
	options := m.accessInputOptions(id, d.Width)
	options.ClearID = ""
	options.Compact = m.Height < 20
	field := columns.Input(m.Panel.Field(id), options, label)
	AppendAccessFields(d, 0, field)
}

func (m Editor) CoreReview(d *modal.Document) {
	edit := m.Panel.Core.Edit
	state := m.Locale.T("dashboard.control.off")
	if edit.IPv6 != "" {
		from, to := m.Locale.T("dashboard.control.on"), state
		if edit.IPv6 == "on" {
			from, to = to, from
		}
		d.ReviewRow(m.Locale.T(IPv6ID), from+" → "+to)
		if m.TUN {
			d.Line(m.Locale.T("settings.ipv6TUN"))
		}
	} else if k := edit.KeepAlive; k != nil {
		if k.Enabled {
			state = m.Locale.T("dashboard.control.on")
		}
		d.ReviewRow(m.Locale.T(KeepAliveID), state)
		d.ReviewRow(m.Locale.T("settings.keepAliveIdle"), m.Locale.T("settings.seconds", k.Idle))
		d.ReviewRow(m.Locale.T("settings.keepAliveInterval"), m.Locale.T("settings.seconds", k.Interval))
	} else if v := edit.DNS; v != nil {
		if v.Enabled {
			state = m.Locale.T("dashboard.control.on")
		}
		d.ReviewRow(m.Locale.T(DNSOverrideID), state)
		if v.Enabled {
			d.ReviewRow(m.Locale.T("dns.mode"), m.coreChoiceLabel(ModePrefix))
			d.ReviewRow(m.Locale.T("dns.ipv6"), m.coreChoiceLabel(IPv6Prefix))
			d.ReviewRow(m.Locale.T("dns.upstreams"), m.savedDNSCount(v.Nameservers))
			rules, _ := v.RouteList()
			d.ReviewRow(m.Locale.T("dns.routes"), m.Locale.T("dns.count", len(rules)))
			saved := m.Panel.Core.savedDNS
			for _, field := range []struct{ label, before, after string }{
				{"dns.bootstrap", saved.Bootstrap, v.Bootstrap},
				{"dns.proxy", saved.ProxyDNS, v.ProxyDNS},
			} {
				if field.before != "" || field.after != "" {
					d.ReviewRow(m.Locale.T(field.label), m.savedDNSCount(field.after))
				}
			}
		}
	}
}

func (m Editor) coreChoiceLabel(prefix string) string {
	options := m.coreChoices(prefix)
	for _, option := range options.Items {
		if option.ID == options.Selected {
			return option.Label
		}
	}
	return ""
}

func NewCoreEditor(id string, s app.Snapshot, locale i18n.Localizer) Model {
	p := New()
	p.Open, p.Kind, p.Step, p.Focus, p.ReturnFocus, p.Reveal = true, id, "edit", CoreEnabledID, id, true
	p.Core = &CoreDraft{generation: s.Generation, original: s.CoreSettings}
	if id == IPv6ID {
		p.Core.Enabled = s.CoreSettings.IPv6 == "on"
	} else if id == DNSOverrideID {
		p.Core.Enabled = s.DNSOverride.Enabled
		p.Core.savedDNS, p.Core.DNS = s.DNSOverride, s.DNSOverride
		area := widget.NewTextarea(s.DNSOverride.Nameservers, "", 3)
		p.Access.Areas = map[string]*textarea.Model{NameserversID: area}
		p.initDNS(s)
		if area.Err != nil {
			p.Problem = locale.T("access.listTooLong")
		}
	} else {
		k := s.CoreSettings.KeepAlive()
		p.Core.Enabled = k.Enabled
		p.Access.Inputs = make(map[string]*textinput.Model)
		for field, value := range map[string]string{IdleID: k.Idle, IntervalID: k.Interval} {
			v := textinput.New()
			v.SetValue(value)
			v.Placeholder = value
			p.Access.Inputs[field] = &v
		}
	}
	return p
}

func (m Editor) ActivateCoreField(id string) (bool, tea.Cmd) {
	p := m.Panel
	if p.Kind == DNSOverrideID {
		if ok, cmd := m.dnsAction(id); ok {
			return true, cmd
		}
	}
	if id == CoreEnabledID {
		p.Core.Enabled = !p.Core.Enabled
	} else if p.Core.Enabled {
		switch {
		case p.Kind == DNSOverrideID && m.coreChoices(ModePrefix).Contains(id):
			p.Core.DNS.EnhancedMode = strings.TrimPrefix(id, ModePrefix)
		case p.Kind == DNSOverrideID && m.coreChoices(IPv6Prefix).Contains(id):
			p.Core.DNS.IPv6 = strings.TrimPrefix(id, IPv6Prefix)
		case p.Textarea(id) != nil:
			p.Focus, p.Reveal = id, true
			return true, p.Textarea(id).Focus()
		case p.Field(id) != nil:
			p.Focus, p.Reveal = id, true
			return true, p.Field(id).Focus()
		default:
			return false, nil
		}
	} else {
		return false, nil
	}
	p.Focus, p.Problem, p.Reveal = id, "", true
	return true, nil
}
