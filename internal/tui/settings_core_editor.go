package tui

import (
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	dnsOverrideID = "settings.dnsOverride"
	keepAliveID   = "settings.tcpKeepAlive"
	coreEnabledID = "ports.coreEnabled"
	idleID        = "ports.keepAliveIdle"
	intervalID    = "ports.keepAliveInterval"
	nameserversID = "ports.nameservers"
	modePrefix    = "ports.dnsMode."
	ipv6Prefix    = "ports.dnsIPv6."
)

type coreDraft struct {
	generation   string
	original     mihomo.GeneralSettings
	dns          mihomo.DNSOverride
	savedDNS     mihomo.DNSOverride
	enabled      bool
	edit         app.CoreSettingsEdit
	confirmation *app.CoreRestartConfirmation
}

func (m *Model) openCoreEditor(id string) {
	if !m.pageSelectionMenuAvailable("settings") || !m.snapshot.Installed || m.snapshotStale {
		return
	}
	s := m.snapshot
	p := newPortsState()
	p.open, p.kind, p.step, p.focus, p.returnFocus, p.reveal = true, id, "edit", coreEnabledID, id, true
	p.core = &coreDraft{generation: s.Generation, original: s.CoreSettings}
	if id == dnsOverrideID {
		p.core.enabled = s.DNSOverride.Enabled
		p.core.savedDNS, p.core.dns = s.DNSOverride, s.DNSOverride
		area := newAccessTextarea(s.DNSOverride.Nameservers, "", 3)
		p.access.areas = map[string]*textarea.Model{nameserversID: area}
		if area.Err != nil {
			p.err = m.tr("access.listTooLong")
		}
	} else {
		k := s.CoreSettings.KeepAlive()
		p.core.enabled = k.Enabled
		p.access.inputs = make(map[string]*textinput.Model)
		for field, value := range map[string]string{idleID: k.Idle, intervalID: k.Interval} {
			v := textinput.New()
			v.SetValue(value)
			v.Placeholder = value
			p.access.inputs[field] = &v
		}
	}
	m.ports = p
}

func (m *Model) coreChoices(prefix string) components.Segmented {
	options := m.ports.dnsChoices(prefix, m.locale)
	options.PointerFocus = m.ports.pointerFocus
	options.Shape, options.Plain, options.Hovered = m.controlShape(), m.buttonPlain(), m.hover
	return options
}

func (p *portsState) dnsChoices(prefix string, locale i18n.Localizer) components.Segmented {
	options := components.Segmented{Surface: modalBackground, Focused: p.focus, Disabled: !p.core.enabled}
	options.Items = []components.Segment{{ID: prefix, Label: locale.T("dns.inherit")}}
	dns := p.core.dns
	if !p.core.enabled {
		dns = p.core.savedDNS
	}
	if prefix == modePrefix {
		options.Selected = prefix + dns.EnhancedMode
		options.Items = append(options.Items, components.Segment{ID: prefix + "fake-ip", Label: "Fake-IP"}, components.Segment{ID: prefix + "redir-host", Label: "Redir-Host"})
	} else {
		options.Selected = prefix + dns.IPv6
		options.Items = append(options.Items, components.Segment{ID: prefix + "on", Label: locale.T("dashboard.control.on")}, components.Segment{ID: prefix + "off", Label: locale.T("dashboard.control.off")})
	}
	return options
}

// Tab moves between fields. Arrow keys move within a segmented choice.
// Re-enter each group at its saved choice, even after wrapping on narrow screens.
func (p *portsState) dnsTabStop(id string, locale i18n.Localizer) bool {
	for _, prefix := range []string{modePrefix, ipv6Prefix} {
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

func (m *Model) coreFieldAction(id string) (bool, tea.Cmd) {
	p := &m.ports
	if id == coreEnabledID {
		p.core.enabled = !p.core.enabled
		m.animateSwitch(id, p.core.enabled)
	} else if p.core.enabled {
		switch {
		case p.kind == dnsOverrideID && m.coreChoices(modePrefix).Contains(id):
			p.core.dns.EnhancedMode = strings.TrimPrefix(id, modePrefix)
		case p.kind == dnsOverrideID && m.coreChoices(ipv6Prefix).Contains(id):
			p.core.dns.IPv6 = strings.TrimPrefix(id, ipv6Prefix)
		case p.textarea(id) != nil:
			p.focus, p.reveal = id, true
			return true, p.textarea(id).Focus()
		case p.field(id) != nil:
			p.focus, p.reveal = id, true
			return true, p.field(id).Focus()
		default:
			return false, nil
		}
	} else {
		return false, nil
	}
	p.focus, p.err, p.reveal = id, "", true
	return true, nil
}

func (m *Model) coreProposal() (app.CoreSettingsEdit, bool) {
	p := &m.ports
	c := p.core
	edit := app.CoreSettingsEdit{Generation: c.generation}
	if p.kind == dnsOverrideID {
		next := c.savedDNS
		if c.enabled {
			area := p.textarea(nameserversID)
			if area.Err != nil {
				p.err = m.tr("access.listTooLong")
				return edit, false
			}
			next = c.dns
			next.Nameservers = area.Value()
			var err error
			next, err = next.Normalize()
			if err != nil {
				p.err, p.focus, p.reveal = m.localizeError(err), nameserversID, true
				return edit, false
			}
		}
		next.Enabled = c.enabled
		edit.DNS = &next
		return edit, next != c.savedDNS
	}
	k := c.original.KeepAlive()
	k.Enabled = c.enabled
	if k.Enabled {
		for _, id := range []string{idleID, intervalID} {
			input := p.field(id)
			v := strings.TrimSpace(input.Value())
			if v == "" {
				continue // Clearing a timer retains the saved interval.
			}
			key := "keep-alive-idle"
			if id == intervalID {
				key = "keep-alive-interval"
			}
			next, err := c.original.With(key, v)
			if err != nil {
				p.err, p.focus, p.reveal, input.Err = m.tr("keepalive.invalid"), id, true, err
				return edit, false
			}
			if id == idleID {
				k.Idle = next.KeepAliveIdle
			} else {
				k.Interval = next.KeepAliveInterval
			}
		}
	}
	edit.KeepAlive = &k
	return edit, k != c.original.KeepAlive()
}

func (m *Model) saveCoreEditor() tea.Cmd {
	p := &m.ports
	c := p.core
	if p.step == "edit" {
		edit, changed := m.coreProposal()
		if !changed {
			if p.err == "" {
				m.closePorts()
			}
			return nil
		}
		c.edit, c.confirmation = edit, nil
	} else if p.step != "review" || c.confirmation == nil {
		return nil
	}
	backend, edit, confirmation := m.backend, c.edit, c.confirmation
	ctx := m.newJob("ports-apply", notificationOperation{Key: p.kind, Context: m.tr(p.kind)})
	id := m.id
	p.beginApply()
	m.message = m.tr("settings.coreSaving", m.tr(p.kind))
	return tea.Batch(func() tea.Msg {
		review, err := backend.SaveCoreSettings(ctx, edit, confirmation)
		if review != nil && err == nil {
			return portsMsg{id: id, kind: "core-review", coreReview: review}
		}
		return portsMsg{id: id, kind: "apply", err: err, saveOutcome: observeSave(ctx, backend, err == nil)}
	}, m.spinner.Tick)
}

func (m *Model) renderCoreEditor(d *wizardDocument) {
	p := &m.ports
	c := p.core
	if p.kind == keepAliveID {
		m.accessControlSwitch(d, coreEnabledID, m.tr("keepalive.enable"), c.enabled)
		d.space()
		m.keepAliveInput(d, idleID, "settings.keepAliveIdle", c.original.KeepAliveIdle)
		d.space()
		m.keepAliveInput(d, intervalID, "settings.keepAliveInterval", c.original.KeepAliveInterval)
		if c.enabled {
			d.line(theme.Render(m.tr("keepalive.description"), theme.Muted, modalBackground, false))
			if p.focus == idleID || p.focus == intervalID {
				d.focusedRowEnd = len(d.lines)
			}
		}
		return
	}
	m.accessControlSwitch(d, coreEnabledID, m.tr("dns.enable"), c.enabled)
	d.line(theme.Render(m.tr("dns.description"), theme.Muted, modalBackground, false))
	if m.snapshot.TUN {
		d.line(theme.Render(m.tr("dns.tun"), theme.Warning, modalBackground, false))
	}
	for _, pair := range [][2]string{{modePrefix, "dns.mode"}, {ipv6Prefix, "dns.ipv6"}} {
		d.space()
		options := m.coreChoices(pair[0])
		label := m.tr(pair[1])
		if room := d.width - ansi.StringWidth(label) - 2; options.Rows(room) == 1 {
			block := options.Layout(room)
			padded := layout.Pad(label, d.width-ansi.StringWidth(block.Lines[0]))
			appendAccessFields(d, 0, layout.Block{Lines: []string{padded}}, block)
		} else {
			d.line(label)
			appendAccessFields(d, 0, options.Layout(d.width))
		}
	}
	d.space()
	if c.enabled {
		label, below := fieldRule(m.tr("dns.upstreams"), m.tr("dns.upstreamRule"), d.width)
		d.line(label)
		m.accessTextarea(d, nameserversID, p.err != "" && p.focus == nameserversID)
		if below != "" {
			d.line(below)
			if p.focus == nameserversID {
				d.focusedRowEnd = len(d.lines)
			}
		}
		return
	}
	d.line(m.tr("dns.upstreams"))
	if c.savedDNS.Nameservers == "" {
		d.line(theme.Render(m.tr("dns.inherit"), theme.Muted, modalBackground, false))
	} else {
		for upstream := range strings.SplitSeq(c.savedDNS.Nameservers, "\n") {
			d.line(theme.Render(layout.Clean(upstream), theme.Muted, modalBackground, false))
		}
	}
}

func (m *Model) keepAliveInput(d *wizardDocument, id, key, saved string) {
	label := m.tr(key)
	if !m.ports.core.enabled {
		d.accessReviewRow(label, m.tr("settings.seconds", saved))
		return
	}
	p := &m.ports
	v := p.field(id)
	if p.focus == id {
		v.Focus()
	} else {
		v.Blur()
	}
	unit := " " + m.tr("keepalive.seconds")
	width := min(16, d.width-ansi.StringWidth(unit))
	*v = components.PrepareInput(*v, components.InputTextWidth(width, 0, false), modalBackground, v.Err != nil)
	field := components.Input(*v, components.InputOptions{
		ID: id, Width: width, Compact: true, Surface: modalBackground,
		Focused: p.focus == id, Hovered: m.hover == id, Invalid: v.Err != nil,
	})
	available := d.width - width - ansi.StringWidth(unit)
	if ansi.StringWidth(label)+1 > available {
		d.line(label)
		label = ""
	}
	appendAccessFields(d, 0, layout.Block{Lines: []string{layout.Pad(label, available)}}, field, layout.Block{Lines: []string{unit}})
}

func (m *Model) reviewCoreEditor(d *wizardDocument) {
	edit := m.ports.core.edit
	state := m.tr("dashboard.control.off")
	if k := edit.KeepAlive; k != nil {
		if k.Enabled {
			state = m.tr("dashboard.control.on")
		}
		d.accessReviewRow(m.tr(keepAliveID), state)
		d.accessReviewRow(m.tr("settings.keepAliveIdle"), m.tr("settings.seconds", k.Idle))
		d.accessReviewRow(m.tr("settings.keepAliveInterval"), m.tr("settings.seconds", k.Interval))
	} else if v := edit.DNS; v != nil {
		if v.Enabled {
			state = m.tr("dashboard.control.on")
		}
		d.accessReviewRow(m.tr(dnsOverrideID), state)
		if v.Enabled {
			d.accessReviewRow(m.tr("dns.mode"), m.coreChoiceLabel(modePrefix))
			d.accessReviewRow(m.tr("dns.ipv6"), m.coreChoiceLabel(ipv6Prefix))
			upstreams := m.tr("dns.inherit")
			if v.Nameservers != "" {
				upstreams = m.tr("dns.serverCount", strings.Count(v.Nameservers, "\n")+1)
			}
			d.accessReviewRow(m.tr("dns.upstreams"), upstreams)
		}
	}
}

func (m *Model) coreChoiceLabel(prefix string) string {
	options := m.coreChoices(prefix)
	for _, option := range options.Items {
		if option.ID == options.Selected {
			return option.Label
		}
	}
	return ""
}
