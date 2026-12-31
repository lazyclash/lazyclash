package network

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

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
	editor := m.openYAML(DNSYAMLID, text)
	if editor == nil {
		return nil
	}
	c.DNS, c.YAML, c.yamlOriginal = d, editor, text
	return editor.Focus()
}
