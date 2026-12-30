package network

import (
	"image"
	"reflect"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m Editor) TUNFields(d *modal.Document, family string, menu *widget.Menu) {
	p := m.Panel
	keys := mihomo.TUNSettingKeys()
	labels := make([]widget.InputLabel, len(keys))
	for i, key := range keys {
		labels[i].Text = m.Locale.T(tunFieldPrefix + key)
	}
	columns := widget.NewFieldLayout(d.Width, 22, d.Icons, labels...)
	if columns.Offset > 0 && columns.Width > 40 {
		columns.Offset, columns.Width = d.Width-40, 40
	}
	compact := m.Height < 36
	d.Blank()
	for i, key := range keys {
		id, label := tunFieldPrefix+key, labels[i]
		switch key {
		case "auto-route", "dns-mode":
			if m.Height >= 27 {
				d.Blank()
			}
		case "auto-redirect", "auto-detect-interface", "strict-route":
			if !compact {
				d.Blank()
			}
		default:
			d.PreferGap()
		}
		if input := p.Field(id); input != nil {
			input.Placeholder = m.Locale.T("dns.auto")
			o := m.accessInputOptions(id, columns.Width)
			o.Compact, o.Plain = compact, d.Plain
			AppendAccessFields(d, 0, columns.Input(input, o, label))
			if key == "mtu" {
				d.Value(m.Locale.T("tun.ip_family"), family)
			}
			continue
		}

		ink, row := theme.Muted, 0
		var control layout.Block
		switch {
		case key == "stack":
			m.tunStackRow(d, columns, label)
			continue
		case id == TUNDNSModeID:
			focused := d.Pointer.Keyboard(p.Focus) == id
			face, hit := m.TUNDNSMode().Render(id, widget.ButtonOptions{
				Decorations: d.Decorations, Surface: theme.ModalBackground, Plain: d.Plain,
				Focused: focused, Hovered: d.Hover == id,
			}, menu.SelectOpen(id), columns.Width)
			control = layout.Block{Lines: []string{face}, Targets: []layout.Region{hit}}
			if focused {
				ink = theme.Accent
			}
		case p.Textarea(id) != nil:
			area := p.Textarea(id)
			area.Placeholder = m.Locale.T("tun.settings.none")
			focused := p.Focus == id
			if focused {
				area.Focus()
				ink = theme.Accent
			} else {
				area.Blur()
			}
			if focused && p.Problem != "" {
				ink = theme.Error
			}
			edge := widget.InputBorder(focused, d.Hover == id, ink == theme.Error)
			multiline := area.LineCount() > 1 || ansi.StringWidth(area.Value()) >= columns.Width-4
			if compact && !multiline {
				line := widget.ModalTextarea(area, columns.Width-4, 1, edge, nil)
				control.Lines = widget.InputFrame(line, columns.Width, edge, theme.ModalBackground)[1:2]
			} else {
				height := 3
				if multiline {
					height = 4
				}
				control.Lines = widget.ModalTextarea(area, columns.Width, height, edge, d.Decorations)
				row = 1
			}
			control.Targets = []layout.Region{{ID: id, W: columns.Width, H: len(control.Lines), InputOffset: image.Pt(2, row)}}
		default:
			row := m.Rows.Switch(id, label.Text, d.Width, p.tunSwitch(id), d.Pointer.Keyboard(p.Focus), layout.Tooltip{})
			AppendAccessFields(d, 0, row)
			continue
		}
		caption := columns.Caption(label, ink, theme.ModalBackground, false, d.Decorations)
		AppendAccessFields(d, 0, columns.Place(caption, control, row))
	}
	d.Hint(m.Locale.T("tun.settings.list"))
}

func (m Editor) tunStackRow(d *modal.Document, columns widget.FieldLayout, label widget.InputLabel) {
	group := m.Panel.tunStack()
	group.Shape, group.Surface = m.Shape, theme.ModalBackground
	group.Plain, group.Hovered = d.Plain, d.Hover
	if group.Rows(columns.Width) > 1 {
		// Four 8-cell segments fit in 32 cells. Give the stack its own
		// row before wrapping into two even pairs on very small screens.
		columns = widget.NewFieldLayout(d.Width, 32, d.Icons, label)
		if columns.Width < 32 {
			columns.Width = min(16, columns.Width)
		}
	}
	control := group.Layout(columns.Width)
	if columns.Offset > 0 {
		columns.Offset = d.Width - ansi.StringWidth(control.Lines[0])
	}
	ink := theme.Muted
	if group.Contains(d.Pointer.Keyboard(group.Focused)) {
		ink = theme.Accent
	}
	caption := columns.Caption(label, ink, theme.ModalBackground, false, d.Decorations)
	block := columns.Place(caption, control, 0)
	// A click on the caption must not select the first stack.
	block.Targets[0].InputLabel = image.Rectangle{}
	AppendAccessFields(d, 0, block)
}

func (m Editor) tunReviewValue(key string, v any) string {
	switch value := v.(type) {
	case bool:
		if value {
			return m.Locale.T("tun.settings.on")
		}
		return m.Locale.T("tun.settings.off")
	case nil:
		return m.Locale.T("dns.auto")
	case []string:
		if len(value) == 0 {
			return m.Locale.T("tun.settings.none")
		}
	case string:
		switch key {
		case "stack":
			for _, item := range m.Panel.tunStack().Items {
				if item.ID == tunStackPrefix+value {
					return item.Label
				}
			}
		case "dns-mode":
			choice := m.TUNDNSMode()
			choice.Value = value
			return choice.Label()
		}
	}
	return mihomo.TUNFieldText(v)
}

func (m Editor) TUNReview(d *modal.Document) {
	d.Label(m.Locale.T("tun.settings.review"))
	draft := &m.Panel.TUN
	for _, key := range mihomo.TUNSettingKeys() {
		before, after := draft.Original.Value(key), draft.Settings.Value(key)
		if !reflect.DeepEqual(before, after) {
			d.ReviewRow(m.Locale.T(tunFieldPrefix+key), m.tunReviewValue(key, before)+" → "+m.tunReviewValue(key, after))
		}
	}
}

func (m Editor) TUNWarnings(d *modal.Document) {
	p := m.Panel
	s := p.TUN.Settings
	impact := mihomo.NativeTUNImpact(s.Value("auto-route") == true, s.DNSMode)
	if impact.ManualRoutes {
		d.Line(theme.Render(m.Locale.T("tun.settings.manual"), theme.Warning, theme.ModalBackground, false))
	}
	if impact.SystemDNS {
		d.Line(theme.Render(m.Locale.T("tun.settings.nativeDNS"), theme.Warning, theme.ModalBackground, false))
	}
	if strings.Trim(p.Textarea(tunFieldPrefix+"dns-hijack").Value(), " ,\t\r\n") != "" {
		d.Hint(m.Locale.T("tun.settings.dnsImpact"))
	}
}
