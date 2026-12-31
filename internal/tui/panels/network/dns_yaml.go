package network

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
)

// The root supplies the same document editor used for profile YAML. Its
// lifetime belongs to this draft, including when a DNS lookup suspends it.
type DNSYAMLEditor interface {
	Value() string
	Handle(tea.Msg, string) (tea.Cmd, string)
	Focus() tea.Cmd
	Blur()
	Lines(width, rows int) []string
}

func (p *Model) editingDNSYAML() bool {
	return p.Kind == DNSOverrideID && p.Focus == DNSYAMLID && p.Core != nil && p.Core.YAML != nil
}

func (p *Model) DNSModeLabel() string {
	if p.Core.YAML != nil {
		return "dns.visual"
	}
	return "dns.yaml"
}

// Switching modes and saving validate the same candidate. An invalid input
// keeps its original buffer, including any pasted text that failed to parse.
func (m Editor) dnsPreset() (mihomo.DNSOverride, bool) {
	p, c := m.Panel, m.Panel.Core
	d := c.DNS
	var err error
	if c.YAML != nil {
		if text := c.YAML.Value(); text != c.yamlOriginal {
			d, err = d.WithYAML(text)
		}
	} else {
		d.DisableDNS = !c.Enabled
		if !m.readDNS(&d) {
			return d, false
		}
		d, err = d.Normalize()
	}
	if err != nil {
		p.dnsFocus(p.FirstField())
		p.Problem = m.Locale.Error(err)
		return d, false
	}
	p.Problem = ""
	return d, true
}

func (m Editor) switchDNSMode() tea.Cmd {
	p, c := m.Panel, m.Panel.Core
	d, ok := m.dnsPreset()
	if !ok {
		return nil
	}
	if c.YAML != nil {
		if !p.loadDNS(d, m.Locale) {
			p.Focus, p.Reveal = DNSYAMLID, true
			return nil
		}
		c.YAML, c.yamlOriginal = nil, ""
		p.dnsFocus(CoreEnabledID)
		p.Viewport.GotoTop()
		return nil
	}
	text, err := d.YAMLText()
	if err != nil {
		p.Problem = m.Locale.Error(err)
		return nil
	}
	editor := m.NewYAML(text)
	if editor.Value() != text {
		p.Problem = m.Locale.T("access.listTooLong")
		return nil
	}
	c.DNS, c.YAML, c.yamlOriginal = d, editor, text
	p.dnsFocus(DNSYAMLID)
	p.Viewport.GotoTop()
	return editor.Focus()
}

func (p *Model) fitDNSYAML(doc *modal.Document, available int) {
	hit := &doc.Targets[0]
	hit.H = max(1, available-hit.Y)
	if p.Focus == DNSYAMLID {
		p.Core.YAML.Focus()
	} else {
		p.Core.YAML.Blur()
	}
	doc.Lines = append(doc.Lines[:hit.Y], p.Core.YAML.Lines(doc.Width, hit.H)...)
}
