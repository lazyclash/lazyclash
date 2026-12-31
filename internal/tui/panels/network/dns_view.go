package network

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (p *Model) dnsMain() bool {
	return p.Kind == DNSOverrideID && p.Step == "edit" && p.Core != nil && p.Core.page == ""
}

// Keep the mode button in the same place when its label or the draft changes.
func (p *Model) dnsHeader(doc modal.Document) layout.Block {
	t := doc.Locale.T
	labelWidth := max(ansi.StringWidth(t("dns.yaml")), ansi.StringWidth(t("dns.visual")))
	button := widget.Button(t(p.DNSModeLabel()), widget.ButtonOptions{
		Kind: widget.ButtonModalAccent, Surface: theme.ModalBackground, Width: labelWidth,
		Decorations: doc.Decorations, Plain: doc.Plain, Disabled: doc.Busy,
		Focused: doc.Pointer.Keyboard(p.Focus) == DNSModeID, Hovered: doc.Hover == DNSModeID,
	})
	x := doc.Width - ansi.StringWidth(button)
	header := modal.Title(t(DNSOverrideID), x-1)
	title := header.Lines[0]
	if draft := t("dns.draft"); p.Changed() && ansi.StringWidth(title)+2+ansi.StringWidth(draft) <= x {
		title += "  " + theme.Render(draft, theme.Muted, theme.ModalBackground, false)
	}
	header.Lines[0] = layout.Pad(title, x) + button
	if !doc.Busy {
		header.Targets = []layout.Region{{ID: DNSModeID, X: x, W: doc.Width - x, H: 1}}
	}
	return header
}

func (m Editor) savedDNSCount(value string) string {
	if strings.TrimSpace(value) == "" {
		return m.Locale.T("dns.inherit")
	}
	return m.Locale.T("dns.serverCount", strings.Count(value, "\n")+1)
}

// DNSActions replaces the instance footer while a nested dialog is open.
func (m Editor) DNSActions() []modal.Action {
	page := m.Panel.Core.page
	if page == "" {
		return nil
	}
	t := m.Locale.T
	actions := []modal.Action{{ID: cancelID, Label: t("ports.cancel")}}
	switch page {
	case "dns.edit", "dns.add":
		return append(actions, modal.Action{ID: doneID, Label: t("dns.done")})
	case "dns.deleteTitle":
		return append(actions, modal.Action{ID: confirmID, Label: t("dns.remove")})
	}
	return actions
}

func (m Editor) dnsField(d *modal.Document, id, key string) {
	o := m.accessInputOptions(id, d.Width)
	o.ClearID = ""
	o.Compact = true
	o.Invalid = m.Panel.Problem != "" && m.Panel.Focus == id
	label := widget.InputLabel{Text: m.Locale.T(key)}
	cols := widget.NewFieldLayout(d.Width, 16, m.Rows.Icons, label)
	AppendAccessFields(d, 0, cols.Input(m.Panel.Field(id), o, label))
}

func (m Editor) dnsFields(d *modal.Document) {
	p := m.Panel
	c := p.Core
	t := m.Locale.T
	if c.page != "" {
		m.routeFields(d)
	} else {
		switch {
		case !c.DNS.Enabled && c.savedDNS.Enabled:
			d.Hint(t("dns.deactivating"))
		case !c.DNS.Enabled:
			d.Hint(t("dns.inactive"))
		case !c.savedDNS.Enabled:
			d.Hint(t("dns.activating"))
		default:
			d.Hint(t("dns.description"))
		}
		if m.TUN {
			d.Line(theme.Render(m.Locale.T("dns.tun"), theme.Warning, theme.ModalBackground, false))
		}
		if c.YAML != nil {
			d.Hint(t("dns.yamlHint"))
			d.Targets = append(d.Targets, layout.Region{ID: DNSYAMLID, Y: len(d.Lines), W: d.Width, H: 1})
			d.Blank() // Fill the remaining body after measuring the footer and errors.
			return
		}
		d.PreferGap()
		m.dnsBasic(d)
		d.Blank()
		d.Label(t("dns.routes"))
		m.routeList(d)
	}
	for i, hit := range d.Targets {
		if help := dnsHelp(hit.ID); help != "" {
			d.Targets[i].Tooltip = layout.Tooltip{Owner: hit.ID, Text: t("dns.help." + help)}
		}
	}
}

func dnsHelp(id string) string {
	switch {
	case strings.HasPrefix(id, ModePrefix):
		return "mode"
	case strings.HasPrefix(id, IPv6Prefix):
		return "ipv6"
	case strings.HasPrefix(id, scopePrefix):
		return "scope"
	}
	return dnsFieldHelp[id]
}

var dnsFieldHelp = map[string]string{
	CoreEnabledID: "enable", NameserversID: "upstreams", bootstrapID: "bootstrap", proxyDNSID: "proxy",
	nameID: "domain", realID: "real", serversID: "routeServers", interfaceID: "interface", pickID: "interface",
}

func (m Editor) routeFields(d *modal.Document) {
	p := m.Panel
	c := p.Core
	t := m.Locale.T
	switch c.page {
	case "dns.menu":
		d.Label(layout.Clean(c.rules[c.index].Domain))
		d.Blank()
		AppendAccessFields(d, 0, m.TextAction(editID, t("dns.edit"), theme.Accent, true))
		AppendAccessFields(d, 0, m.TextAction(routeQueryID, t("settings.dnsQuery"), theme.Accent, true))
		AppendAccessFields(d, 0, m.TextAction(removeID, t("dns.remove"), theme.ButtonDangerForeground, true))
	case "dns.deleteTitle":
		d.Line(t("dns.deleteHint", layout.Clean(c.rules[c.index].Domain)))
	case "dns.pick":
		if len(c.interfaces) == 0 {
			d.Hint(t("dns.noInterfaces"))
		}
		for i, name := range append([]string{t("dns.auto")}, c.interfaces...) {
			d.Control(optionPrefix+strconv.Itoa(i), layout.Clean(name), p.Focus, widget.ButtonText)
		}
	case "dns.edit", "dns.add":
		m.dnsField(d, nameID, "dns.domain")
		d.PreferGap()
		d.Label(t("dns.scope"))
		AppendAccessFields(d, 0, m.coreChoices(scopePrefix).Layout(d.Width))
		m.ControlSwitch(d, realID, t("dns.real"), c.real)
		d.Blank()
		d.Label(t("dns.routeServers"))
		m.Textarea(d, serversID, p.Focus == serversID && p.Problem != "")
		d.Hint(t("dns.routeHint"))
		d.Blank()
		m.dnsField(d, interfaceID, "dns.interface")
		AppendAccessFields(d, 0, m.TextAction(pickID, t("dns.pick"), theme.Accent, true))
	}
}

func (m Editor) routeList(d *modal.Document) {
	c := m.Panel.Core
	t := m.Locale.T
	AppendAccessFields(d, 0, m.TextAction(addID, t("dns.add"), theme.Accent, true))
	d.Blank()
	rules := c.rules
	if len(rules) == 0 {
		d.Hint(t("dns.empty"))
		return
	}
	d.Label(t("dns.count", len(rules)))
	m.routeTable(d, rules)
}

func dnsDetail(d *modal.Document, text string) {
	for line := range strings.SplitSeq(layout.Wrap(text, d.Width-2), "\n") {
		d.Hint("  " + line)
	}
}
