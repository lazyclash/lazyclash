package network

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m Editor) routeTable(d *modal.Document, rules []mihomo.DNSRoute) {
	t := m.Locale.T
	dnsWidth, ifaceWidth, realWidth := 15, 10, 7
	realLabel := t("dns.realShort")
	if d.Width < 50 {
		dnsWidth, ifaceWidth, realWidth = 9, 5, 2
		realLabel = "IP"
	}
	if d.Width < 34 {
		dnsWidth = 4
	}
	domainWidth := max(1, d.Width-5-dnsWidth-ifaceWidth-realWidth)
	cell := func(value string, width int) string {
		if value == "" {
			value = "–"
		}
		if ansi.StringWidth(value) > width {
			value = layout.Crop(value, width-1) + "…"
		}
		return layout.Pad(value, width)
	}
	line := func(marker, domain, dns, iface, real string) string {
		return layout.Crop(marker+cell(domain, domainWidth)+" "+cell(dns, dnsWidth)+" "+cell(iface, ifaceWidth)+" "+cell(real, realWidth), d.Width)
	}
	header := line("  ", t("dns.domain"), "DNS", t("dns.interfaceShort"), realLabel)
	enabled := m.Panel.Core.Enabled
	headerInk := theme.Muted
	if !enabled {
		headerInk = theme.Disabled
	}
	d.Lines = append(d.Lines, theme.Render(header, headerInk, theme.ModalBackground, false))
	for i, r := range rules {
		id := rowPrefix + strconv.Itoa(i)
		marker, ink := "  ", theme.Foreground
		if !enabled {
			ink = theme.Disabled
		} else if m.Panel.Focus == id {
			marker, ink = widget.IconFocus+" ", theme.Focus
		} else if d.Hover == id {
			ink = theme.Accent
		}
		real := ""
		if r.Real {
			real = "✓"
		}
		dns := mihomo.DNSServerSummary(r.Servers)
		if ansi.StringWidth(dns) > dnsWidth && !strings.HasPrefix(dns, "×") {
			dns = "×1"
		}
		row := line(marker, layout.Clean(r.Domain), dns, layout.Clean(r.Interface), real)
		if enabled {
			d.Targets = append(d.Targets, layout.Region{ID: id, Y: len(d.Lines), W: d.Width, H: 1})
		}
		d.Lines = append(d.Lines, theme.Render(row, ink, theme.ModalBackground, false))
	}
}
