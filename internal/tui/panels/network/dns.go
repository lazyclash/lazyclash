package network

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	basicID      = "ports.dnsBasic"
	routesID     = "ports.dnsRoutes"
	advancedID   = "ports.dnsAdvanced"
	menuID       = "ports.route.menu"
	routeQueryID = "ports.route.query"
	addID        = "ports.dnsAdd"
	bootstrapID  = "ports.dnsBootstrap"
	proxyDNSID   = "ports.dnsProxy"
	rowPrefix    = "ports.route.row."
	nameID       = "ports.route.name"
	scopePrefix  = "ports.route.scope."
	exactID      = scopePrefix + "exact"
	suffixID     = scopePrefix + "suffix"
	realID       = "ports.route.real"
	serversID    = "ports.route.servers"
	interfaceID  = "ports.route.interface"
	pickID       = "ports.route.pick"
	optionPrefix = "ports.route.option."
	editID       = "ports.route.edit"
	removeID     = "ports.route.remove"
	confirmID    = "ports.route.confirm"
	cancelID     = "ports.route.cancel"
	doneID       = "ports.route.done"
)

var dnsTabs = []string{basicID, routesID, advancedID}

type dnsEditor struct {
	tab, page    string
	rules        []mihomo.DNSRoute
	index        int // -1 for a new rule. Inputs and switches are a private working copy.
	real, suffix bool
	interfaces   []string
	pid          int
	parentView   viewport.Model
	fromMenu     bool
}

func (p *Model) initDNS(s app.Snapshot) {
	c := p.Core
	c.tab = basicID
	if s.Service.Active && s.ServiceError == "" {
		c.pid = s.Service.PID
	}
	p.Access.Inputs = make(map[string]*textinput.Model)
	p.Access.Areas[bootstrapID] = widget.NewTextarea(s.DNSOverride.Bootstrap, "", 2)
	p.Access.Areas[proxyDNSID] = widget.NewTextarea(s.DNSOverride.ProxyDNS, "", 2)
	c.rules, _ = s.DNSOverride.RouteList()
}

func (p *Model) dnsInput(id, value, hint string) {
	v := textinput.New()
	v.SetValue(value)
	v.Placeholder = hint
	p.Access.Inputs[id] = &v
}

func (p *Model) dnsFocus(id string) {
	p.Focus, p.Problem, p.Reveal = id, "", true
}

func (p *Model) dnsKey(key string) string {
	c := p.Core
	if c.page != "" {
		if key == "esc" {
			return cancelID
		}
		if p.Focus == realID && (key == "space" || key == " ") {
			return realID
		}
		return ""
	}
	if c.tab == routesID && c.Enabled && (p.Focus == addID || strings.HasPrefix(p.Focus, rowPrefix)) {
		if key == "a" {
			return addID
		}
		if p.Focus != addID {
			switch key {
			case "m":
				return menuID
			case "d":
				return removeID
			}
		}
	}
	switch key {
	case "left", "right":
		if p.EditingText() || strings.HasPrefix(p.Focus, ModePrefix) || strings.HasPrefix(p.Focus, IPv6Prefix) {
			return ""
		}
	case "ctrl+left", "ctrl+right":
	default:
		return ""
	}
	step := 1
	if strings.HasSuffix(key, "left") {
		step = -1
	}
	return dnsTabs[(slices.Index(dnsTabs, c.tab)+step+len(dnsTabs))%len(dnsTabs)]
}

func (m Editor) dnsAction(id string) (bool, tea.Cmd) {
	p := m.Panel
	c := p.Core
	if c.page != "" {
		if id == "ports.cancel" {
			id = cancelID
		}
		m.routeAction(id)
		return true, nil
	}
	if slices.Contains(dnsTabs, id) {
		c.tab = id
		p.dnsFocus(id)
		p.Viewport.GotoTop()
		return true, nil
	}
	if c.tab == routesID && c.Enabled {
		switch id {
		case addID:
			p.editRule(-1)
			return true, nil
		case menuID:
			return p.DNSRuleMenu(p.Focus), nil
		case removeID:
			if p.DNSRuleMenu(p.Focus) {
				c.fromMenu = false
				m.routeAction(removeID)
			}
			return true, nil
		}
		if p.SelectDNSRule(id) {
			p.editRule(c.index)
			return true, nil
		}
	}
	return false, nil
}

func (p *Model) saveDNSParent() {
	p.Core.parentView = p.Viewport
	p.Viewport.GotoTop()
}

func (p *Model) SelectDNSRule(id string) bool {
	c := p.Core
	raw, ok := strings.CutPrefix(id, rowPrefix)
	if !ok || p.Kind != DNSOverrideID || p.Step != "edit" || c == nil || !c.Enabled || c.tab != routesID || c.page != "" {
		return false
	}
	i, err := strconv.Atoi(raw)
	if err != nil || i < 0 || i >= len(c.rules) {
		return false
	}
	c.index = i
	p.dnsFocus(id)
	return true
}

func (p *Model) DNSRuleMenu(id string) bool {
	if !p.SelectDNSRule(id) {
		return false
	}
	p.saveDNSParent()
	p.Core.page, p.Core.fromMenu = "dns.menu", true
	p.dnsFocus(editID)
	return true
}

func (p *Model) DNSQueryDomain(id string) (string, bool) {
	c := p.Core
	if p.Kind == DNSOverrideID && c != nil && c.page == "" && id == DNSQueryID {
		return "", true
	}
	if p.Kind != DNSOverrideID || id != routeQueryID || c == nil || c.page != "dns.menu" {
		return "", false
	}
	return c.rules[c.index].Domain, true
}

func (c *dnsEditor) currentRule() mihomo.DNSRoute {
	if c.index < 0 {
		return mihomo.DNSRoute{Real: true}
	}
	return c.rules[c.index]
}

func (p *Model) dnsRuleChanged() bool {
	c := p.Core
	if c.page != "dns.add" && c.page != "dns.edit" && c.page != "dns.pick" {
		return false
	}
	rule := c.currentRule()
	domain, suffix := strings.CutPrefix(rule.Domain, "+.")
	return c.real != rule.Real || c.suffix != suffix || p.Field(nameID).Value() != domain ||
		p.Field(interfaceID).Value() != rule.Interface || p.Textarea(serversID).Value() != rule.Servers
}

func (p *Model) editRule(index int) {
	c := p.Core
	if c.page == "" {
		p.saveDNSParent()
	}
	c.tab, c.page, c.index = routesID, "dns.add", index
	rule := c.currentRule()
	if index >= 0 {
		c.page = "dns.edit"
	}
	c.real = rule.Real
	domain, suffix := strings.CutPrefix(rule.Domain, "+.")
	c.suffix = suffix
	p.dnsInput(nameID, domain, "example.org")
	p.dnsInput(interfaceID, rule.Interface, "wg0")
	p.Access.Areas[serversID] = widget.NewTextarea(rule.Servers, "", 2)
	p.dnsFocus(nameID)
	p.Viewport.GotoTop()
}

func (p *Model) syncSuffix() {
	input := p.Field(nameID)
	if name, ok := strings.CutPrefix(strings.TrimSpace(input.Value()), "+."); ok {
		p.Core.suffix = true
		input.SetValue(name)
		input.CursorEnd()
	}
}

func (p *Model) returnToRules() {
	c := p.Core
	c.page, c.fromMenu = "", false
	p.Viewport = c.parentView
	delete(p.Access.Inputs, nameID)
	delete(p.Access.Inputs, interfaceID)
	delete(p.Access.Areas, serversID)
	p.dnsFocus(addID)
	if c.index >= 0 && len(c.rules) > 0 {
		p.dnsFocus(rowPrefix + strconv.Itoa(min(c.index, len(c.rules)-1)))
	}
}

func (m Editor) routeAction(id string) {
	p := m.Panel
	c := p.Core
	if id == cancelID && c.fromMenu && (c.page == "dns.edit" || c.page == "dns.deleteTitle") {
		focus := editID
		if c.page == "dns.deleteTitle" {
			focus = removeID
		}
		c.page = "dns.menu"
		p.dnsFocus(focus)
		p.Viewport.GotoTop()
		return
	}
	switch c.page {
	case "dns.menu":
		switch id {
		case editID:
			p.editRule(c.index)
		case removeID:
			c.page = "dns.deleteTitle"
			p.dnsFocus(cancelID)
		case cancelID:
			p.returnToRules()
		}
	case "dns.deleteTitle":
		if id == confirmID {
			c.rules = slices.Delete(c.rules, c.index, c.index+1)
			// Removing an item from a validated list preserves its validity.
			_ = c.DNS.SetRoutes(c.rules)
		}
		if id == cancelID || id == confirmID {
			p.returnToRules()
		}
	case "dns.pick":
		if id != cancelID {
			i, err := strconv.Atoi(strings.TrimPrefix(id, optionPrefix))
			if err != nil || i < 0 || i > len(c.interfaces) {
				return
			}
			value := ""
			if i > 0 {
				value = c.interfaces[i-1]
			}
			p.Field(interfaceID).SetValue(value)
		}
		c.page = "dns.edit"
		if c.index < 0 {
			c.page = "dns.add"
		}
		p.dnsFocus(interfaceID)
	case "dns.edit", "dns.add":
		switch id {
		case cancelID:
			p.returnToRules()
		case doneID:
			m.finishRule()
		case pickID:
			if m.DNSInterfaces != nil {
				c.interfaces = m.DNSInterfaces(c.pid)
			}
			c.page = "dns.pick"
			p.dnsFocus(optionPrefix + strconv.Itoa(1+slices.Index(c.interfaces, p.Field(interfaceID).Value())))
		case realID:
			c.real = !c.real
			p.dnsFocus(id)
		case exactID, suffixID:
			c.suffix = id == suffixID
			p.dnsFocus(id)
		case nameID, interfaceID, serversID:
			p.dnsFocus(id)
		}
	}
}

func (m Editor) finishRule() {
	p := m.Panel
	c := p.Core
	area := p.Textarea(serversID)
	if area.Err != nil {
		p.dnsFocus(serversID)
		p.Problem = m.Locale.T("access.listTooLong")
		return
	}
	p.syncSuffix()
	name := strings.TrimSpace(p.Field(nameID).Value())
	if c.suffix {
		name = "+." + name
	}
	rule := mihomo.DNSRoute{Domain: name, Real: c.real, Servers: area.Value(), Interface: p.Field(interfaceID).Value()}
	if err := mihomo.ValidateDNSRoute(rule, c.rules, c.index); err != nil {
		m.routeError(err)
		return
	}
	list := slices.Clone(c.rules)
	if c.index < 0 {
		list = append(list, rule)
	} else {
		list[c.index] = rule
	}
	// Round-trip through the same canonical form used by the instance.
	if err := c.DNS.SetRoutes(list); err != nil {
		m.routeError(err)
		return
	}
	c.rules, _ = c.DNS.RouteList()
	if c.index < 0 {
		c.index = len(c.rules) - 1
	}
	p.returnToRules()
}

func (m Editor) routeError(err error) {
	p := m.Panel
	id := nameID
	if issue, ok := err.(*mihomo.DNSFieldError); ok {
		switch issue.Field {
		case "servers":
			id = serversID
		case "interface":
			id = interfaceID
		}
	}
	p.dnsFocus(id)
	p.Problem = m.Locale.Error(err)
}

func (m Editor) readDNS(d *mihomo.DNSOverride) bool {
	p := m.Panel
	for _, field := range []struct {
		tab, id string
		dest    *string
	}{
		{basicID, NameserversID, &d.Nameservers}, {advancedID, bootstrapID, &d.Bootstrap}, {advancedID, proxyDNSID, &d.ProxyDNS},
	} {
		area := p.Textarea(field.id)
		value, err := mihomo.NormalizeServers(area.Value())
		if area.Err != nil || err != nil {
			p.Core.tab = field.tab
			p.dnsFocus(field.id)
			p.Problem = m.Locale.T("access.listTooLong")
			if err != nil {
				p.Problem = m.Locale.Error(err)
			}
			return false
		}
		*field.dest = value
	}
	if err := d.SetRoutes(p.Core.rules); err != nil {
		if issue, ok := err.(*mihomo.DNSFieldError); ok && issue.Rule > 0 && issue.Rule <= len(p.Core.rules) {
			p.editRule(issue.Rule - 1)
			m.routeError(err)
		} else {
			p.Problem = m.Locale.Error(err)
		}
		return false
	}
	return true
}
