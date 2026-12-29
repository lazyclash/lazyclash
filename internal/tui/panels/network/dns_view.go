package network

import (
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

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
		tabs := widget.Tabs{Selected: c.tab, Focused: p.Focus, Hovered: d.Hover, PointerFocus: p.PointerFocus, Surface: theme.ModalBackground, Plain: d.Plain, Compact: m.Height <= 24, Gap: 2}
		for i, key := range []string{"dns.basic", "dns.routes", "dns.advanced"} {
			if d.Width < 40 {
				key += ".compact"
			}
			tabs.Items = append(tabs.Items, widget.Tab{ID: dnsTabs[i], Label: t(key)})
		}
		AppendAccessFields(d, 0, tabs.Layout(d.Width))
		switch c.tab {
		case basicID:
			m.dnsBasic(d)
		case routesID:
			m.routeList(d)
		case advancedID:
			if c.Enabled {
				d.Hint(t("dns.upstreamRule"))
			} else {
				d.Hint(t("dns.disabled"))
			}
			d.PreferGap()
			for i, field := range [][3]string{{bootstrapID, "dns.bootstrap", c.savedDNS.Bootstrap}, {proxyDNSID, "dns.proxy", c.savedDNS.ProxyDNS}} {
				if i > 0 {
					d.Blank()
				}
				if c.Enabled {
					d.Label(t(field[1]))
					m.Textarea(d, field[0], p.Focus == field[0] && p.Problem != "")
					continue
				}
				// Render a non-interactive summary, never the editor or its raw values.
				summary := m.savedDNSCount(field[2])
				d.Line(theme.Render(t(field[1]), theme.Disabled, theme.ModalBackground, false))
				d.Lines = append(d.Lines, widget.InputFrame([]string{summary, ""}, d.Width, theme.Disabled, theme.ModalBackground)...)
			}
		}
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
	AppendAccessFields(d, 0, m.TextAction(addID, t("dns.add"), theme.Accent, c.Enabled))
	d.Blank()
	rules := c.rules
	if !c.Enabled {
		rules, _ = c.savedDNS.RouteList()
		d.Hint(t("dns.disabled"))
	}
	if len(rules) == 0 {
		d.Hint(t("dns.empty"))
		return
	}
	if c.Enabled {
		d.Label(t("dns.count", len(rules)))
	} else {
		d.Line(theme.Render(t("dns.count", len(rules)), theme.Disabled, theme.ModalBackground, false))
	}
	m.routeTable(d, rules)
}

func dnsDetail(d *modal.Document, text string) {
	for line := range strings.SplitSeq(layout.Wrap(text, d.Width-2), "\n") {
		d.Hint("  " + line)
	}
}
