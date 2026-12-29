package network

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestDNSSpacing(t *testing.T) {
	l := i18n.New(i18n.English)
	render := func(tab string, width, height int) (*Model, func() modal.Document) {
		p := NewCoreEditor(DNSOverrideID, app.Snapshot{}, l)
		m := Editor{Panel: &p, Locale: l, Height: height}
		m.ActivateCoreField(CoreEnabledID)
		m.ActivateCoreField(tab)
		for i := range 8 {
			p.Core.rules = append(p.Core.rules, mihomo.DNSRoute{Domain: "r" + strconv.Itoa(i) + ".example", Real: true})
		}
		return &p, func() modal.Document {
			d := modal.Document{Width: width, Locale: l}
			m.CoreFields(&d)
			return p.LayoutDialog(d, nil, height, true).doc
		}
	}
	target := func(t *testing.T, d modal.Document, id string) layout.Region {
		t.Helper()
		for _, hit := range d.Targets {
			if hit.ID == id {
				return hit
			}
		}
		t.Fatalf("missing target %s", id)
		return layout.Region{}
	}
	checkGap := func(t *testing.T, d modal.Document, id, label string) {
		t.Helper()
		hit := target(t, d, id)
		y := hit.Y + hit.H
		if y+1 >= len(d.Lines) || strings.TrimSpace(ansi.Strip(d.Lines[y])) != "" || !strings.Contains(ansi.Strip(d.Lines[y+1]), label) {
			t.Fatalf("want one blank line between %s and %q:\n%s", id, label, ansi.Strip(strings.Join(d.Lines, "\n")))
		}
	}
	t.Run("routes", func(t *testing.T) {
		p, draw := render(routesID, 60, 32)
		checkGap(t, draw(), addID, l.T("dns.count", len(p.Core.rules)))
	})
	t.Run("advanced", func(t *testing.T) {
		_, draw := render(advancedID, 60, 32)
		checkGap(t, draw(), bootstrapID, l.T("dns.proxy"))
	})
	t.Run("table", func(t *testing.T) {
		for _, width := range []int{30, 60} {
			p, draw := render(routesID, width, 32)
			d := draw()
			first := target(t, d, rowPrefix+"0").Y
			for i, rule := range p.Core.rules {
				hit := target(t, d, rowPrefix+strconv.Itoa(i))
				if hit.H != 1 || hit.Y != first+i || !strings.Contains(d.Lines[hit.Y], rule.Domain) || ansi.StringWidth(d.Lines[hit.Y]) > width {
					t.Fatalf("width %d: expected %s on one row at %d, got %+v", width, rule.Domain, first+i, hit)
				}
			}
		}
	})
	t.Run("scroll", func(t *testing.T) {
		for _, tc := range []struct{ tab, last, text string }{
			{routesID, rowPrefix + "7", "r7.example"},
			{advancedID, proxyDNSID, "192.0.2.1"},
		} {
			p, draw := render(tc.tab, 30, 12)
			p.Textarea(proxyDNSID).SetValue("192.0.2.1")
			draw()
			if strings.Contains(p.Viewport.View(), tc.text) {
				t.Fatalf("%s already visible before scrolling", tc.last)
			}
			for range p.Controls {
				p.moveFocus(false)
				draw()
				if p.Focus == tc.last {
					break
				}
			}
			if p.Focus != tc.last || p.Viewport.YOffset() == 0 || !strings.Contains(ansi.Strip(p.Viewport.View()), tc.text) {
				t.Fatalf("cannot reach %s: focus %s, offset %d:\n%s", tc.last, p.Focus, p.Viewport.YOffset(), p.Viewport.View())
			}
		}
	})
}
