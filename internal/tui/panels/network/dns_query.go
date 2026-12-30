package network

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const (
	DNSQueryID = "settings.dnsQuery"
	queryID    = "ports.dnsQuery"
	testDNSID  = "ports.dnsTest"
)

type dnsQuery struct {
	suffix  string
	pending *string // Unique per submission, even when the same name is retyped.
	result  *DNSResult
}

type DNSResult struct {
	request      *string
	source       app.ConfigSource
	system, core app.DNSProbeResult
}

func NewDNSQuery(domain string, parent *Model) Model {
	p := New()
	p.Open, p.Kind, p.Step, p.Focus = true, DNSQueryID, "edit", queryID
	p.Parent, p.ReturnFocus = parent, DNSQueryID
	if suffix, ok := strings.CutPrefix(domain, "+."); ok {
		p.query.suffix, domain = suffix, ""
	}
	p.Access.Inputs = make(map[string]*textinput.Model)
	p.dnsInput(queryID, domain, "host.example")
	return p
}

func (m Editor) DNSQueryAction(id string, source app.ConfigSource, probe func(string, app.ConfigSource) (app.DNSProbeResult, app.DNSProbeResult)) tea.Cmd {
	p := m.Panel
	if id == queryID {
		p.Focus, p.Reveal = id, true
		return textinput.Blink
	}
	if id != testDNSID || p.query.pending != nil {
		return nil
	}
	name := strings.TrimSpace(p.Field(queryID).Value())
	if !mihomo.ValidDNSName(name) {
		p.dnsFocus(queryID)
		p.Problem = m.Locale.T("dns.invalidName")
		return nil
	}
	p.Problem = ""
	p.Viewport.GotoTop()
	p.query.pending, p.query.result = &name, nil
	return func() tea.Msg {
		system, core := probe(name, source)
		return DNSResult{request: &name, source: source, system: system, core: core}
	}
}

func (p *Model) AcceptDNS(result DNSResult, current app.ConfigSource) bool {
	if !p.Open || p.Kind != DNSQueryID || p.query.pending == nil || p.query.pending != result.request {
		return false
	}
	p.query.pending = nil
	if *result.request == strings.TrimSpace(p.Field(queryID).Value()) {
		// A newer observation can arrive between the backend check and delivery.
		// Only the Mihomo answer depends on the queried core and configuration.
		if result.source == (app.ConfigSource{}) {
			result.core = app.DNSProbeResult{Status: "skipped"}
		} else if current != result.source && result.core.Status != "skipped" {
			result.core = app.DNSProbeResult{Status: "discarded"}
		}
		p.query.result = &result
	}
	return true
}

func (m Editor) DNSQueryFields(d *modal.Document) []modal.Action {
	t := m.Locale.T
	q := m.Panel.query
	m.dnsField(d, queryID, "dns.domain")
	if q.suffix != "" && q.result == nil {
		d.Hint(t("dns.querySuffix", layout.Clean(q.suffix)))
	}
	d.Hint(t("dns.live"))
	label := t("dns.test")
	if q.pending != nil {
		label = t("dns.testing")
		d.Disabled = func(id string) bool { return id == testDNSID }
	}
	if q.result != nil {
		d.Blank()
		m.dnsAnswer(d, t("dns.system"), q.result.system)
		d.PreferGap()
		m.dnsAnswer(d, "Mihomo", q.result.core)
	}
	return []modal.Action{{ID: "ports.cancel", Label: t("profiles.close")}, {ID: testDNSID, Label: label}}
}

func (m Editor) dnsAnswer(d *modal.Document, label string, result app.DNSProbeResult) {
	t := m.Locale.T
	switch result.Status {
	case "skipped":
		d.Pair(label, t("dns.probe.skipped"))
		dnsDetail(d, t("dns.noTun"))
		return
	case "discarded":
		d.Pair(label, t("dns.probe.discarded"))
		dnsDetail(d, t("dns.unconfirmed"))
		return
	}
	elapsed := t("dns.elapsed", result.Elapsed.Milliseconds())
	if result.Status != "ok" {
		d.Pair(label, t("dns.probe."+result.Status)+" · "+elapsed)
		return
	}
	d.Pair(label, elapsed)
	for ip := range strings.SplitSeq(result.Answer, ",") {
		d.Line("  " + layout.Clean(strings.TrimSpace(ip)))
	}
}
