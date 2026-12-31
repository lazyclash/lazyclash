package network

import (
	"image"
	"reflect"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m Editor) TUNFields(d *modal.Document, version string) {
	p := m.Panel
	if p.TUN.YAML != nil {
		yamlField(d, TUNYAMLID, m.Locale.T("tun.settings.yamlHint"))
		return
	}
	keys := mihomo.TUNSettingKeys()
	labels := make([]widget.InputLabel, len(keys))
	for i, key := range keys {
		id := tunFieldPrefix + key
		labels[i] = widget.InputLabel{
			Text: m.Locale.T(id), Hover: d.Hover,
			Tooltip: layout.Tooltip{Owner: id, Text: m.Locale.T(id+".tooltip") + "\ntun." + key, HasConfigKey: true},
		}
	}
	columns := widget.NewFieldLayout(d.Width, 22, d.Icons, labels...)
	if columns.Offset > 0 && columns.Width > 40 {
		columns.Offset, columns.Width = d.Width-40, 40
	}
	device, mtu := mihomo.LinuxTUNDefaults(version)
	compact := m.Height < 36
	if m.Height >= 27 {
		d.Blank()
	}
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
		switch {
		case p.Field(id) != nil:
			input := p.Field(id)
			input.Placeholder = m.Locale.T("tun.settings.coreDefault")
			if key == "device" && device != "" {
				input.Placeholder = device
			} else if key == "mtu" && mtu > 0 {
				input.Placeholder = strconv.Itoa(mtu)
			}
			o := m.accessInputOptions(id, columns.Width)
			o.Compact, o.Plain = compact, d.Plain
			AppendAccessFields(d, 0, columns.Input(input, o, label))
		case key == "stack" || key == "dns-mode":
			m.tunChoiceRow(d, columns, label, p.tunChoices(id+"."))
		case p.Textarea(id) != nil:
			m.tunListRow(d, columns, label)
		default:
			row := m.Rows.Switch(id, label.Text, d.Width, p.tunSwitch(id), d.Pointer.Keyboard(p.Focus), label.Tooltip)
			AppendAccessFields(d, 0, row)
		}
	}
}

func (p *Model) inlineTUNProblem() bool {
	return p.Kind == "tun" && p.Step == "edit" && p.TUN.invalidList != "" && p.Problem != ""
}

func (m Editor) tunListRow(d *modal.Document, columns widget.FieldLayout, label widget.InputLabel) {
	p, id := m.Panel, label.Tooltip.Owner
	area := p.Textarea(id)
	area.Placeholder = m.Locale.T(id + ".placeholder")
	ink := theme.Muted
	if p.Focus == id {
		area.Focus()
		ink = theme.Accent
	} else {
		area.Blur()
	}
	invalid := p.inlineTUNProblem() && p.TUN.invalidList == id
	if invalid {
		ink = theme.Error
	}
	edge := widget.InputBorder(p.Focus == id, d.Hover == id, invalid)
	// Bubbles measures wrapped lines at the new content width before the
	// frame is drawn. On short screens keep both sides but omit its caps.
	if contentWidth := columns.Width - 4; area.Width() != contentWidth {
		area.SetWidth(contentWidth)
	}
	decorations := d.Decorations
	compact := m.Height < 27
	if compact {
		decorations = nil
	}
	lines := widget.ModalTextarea(area, columns.Width, area.Height()+2, edge, decorations)
	row := 1
	if compact {
		lines, row = lines[1:len(lines)-1], 0
		// Leave half a cell between adjacent fields even when the dialog
		// cannot afford a full line of padding between them.
		if len(lines) > 1 {
			for _, end := range []struct {
				y    int
				mark string
			}{{0, "╷"}, {len(lines) - 1, "╵"}} {
				side := theme.Render(end.mark, edge, theme.ModalBackground, false)
				lines[end.y] = side + ansi.Cut(lines[end.y], 1, columns.Width-1) + side
			}
		}
	}
	control := layout.Block{Lines: lines, Targets: []layout.Region{{ID: id, W: columns.Width, H: len(lines), InputOffset: image.Pt(2, row)}}}
	caption := columns.Caption(label, ink, theme.ModalBackground, false, d.Decorations)
	AppendAccessFields(d, 0, columns.Place(caption, control, row))
	if invalid {
		message := strings.Split(layout.Wrap(p.Problem, columns.Width), "\n")
		for _, line := range columns.Below(message) {
			d.Line(theme.Render(line, theme.Error, theme.ModalBackground, false))
		}
		if p.Focus == id {
			d.FocusedRowEnd = len(d.Lines)
		}
	}
}

func (m Editor) tunChoiceRow(d *modal.Document, columns widget.FieldLayout, label widget.InputLabel, group widget.Segmented) {
	group.Shape, group.Surface = m.Shape, theme.ModalBackground
	group.Plain, group.Hovered = d.Plain, d.Hover
	if group.Rows(columns.Width) > 1 {
		// Give all four segments their own row before wrapping into pairs.
		fullWidth := len(group.Items) * group.MinSegmentWidth()
		columns = widget.NewFieldLayout(d.Width, fullWidth, d.Icons, label)
		if columns.Width < fullWidth {
			columns.Width = min(fullWidth/2, columns.Width)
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
	// The caption and its help icon must never select a segment.
	for i := range block.Targets {
		block.Targets[i].InputLabel = image.Rectangle{}
	}
	AppendAccessFields(d, 0, block)
}

func (m Editor) TUNReview(d *modal.Document) {
	d.Label(m.Locale.T("tun.settings.review"))
	draft := &m.Panel.TUN
	for _, key := range mihomo.TUNSettingKeys() {
		before, after := draft.Original.SavedValue(key), draft.Settings.SavedValue(key)
		if !reflect.DeepEqual(before, after) {
			d.ReviewRow(m.Locale.T(tunFieldPrefix+key), networkview.TUNValue(m.Locale, key, before)+" → "+networkview.TUNValue(m.Locale, key, after))
		}
	}
	before := mihomo.NativeTUNImpact(draft.Original.Value("auto-route") == true, draft.Original.DNSMode)
	after := mihomo.NativeTUNImpact(draft.Settings.Value("auto-route") == true, draft.Settings.DNSMode)
	if after.ManualRoutes && !before.ManualRoutes {
		d.Line(theme.Render(m.Locale.T("tun.settings.manual"), theme.Warning, theme.ModalBackground, false))
	}
	if m.TUN && (before.SystemDNS != after.SystemDNS || after.SystemDNS && draft.Original.DNSMode != draft.Settings.DNSMode) {
		d.Line(theme.Render(m.Locale.T("tun.settings.nativeDNS"), theme.Warning, theme.ModalBackground, false))
	}
}
