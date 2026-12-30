package network

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	tunFieldPrefix = "tun.field."
	tunStackPrefix = tunFieldPrefix + "stack."
	TUNDNSModeID   = tunFieldPrefix + "dns-mode"
)

type TUNDraft struct {
	app.TUNEditor
	Original mihomo.TUNSettings
}

func (p *Model) InitTUN(editor app.TUNEditor) {
	p.TUN = TUNDraft{TUNEditor: editor, Original: editor.Settings}
	p.loadTUNInputs(editor.Settings)
}

func (p *Model) loadTUNInputs(settings mihomo.TUNSettings) {
	p.TUN.Settings = settings
	p.Step, p.Focus, p.Reveal, p.Problem = "edit", p.FirstField(), true, ""
	p.Access.Inputs = make(map[string]*textinput.Model)
	for _, key := range []string{"device", "mtu"} {
		v := textinput.New()
		v.SetVirtualCursor(false)
		v.SetValue(mihomo.TUNFieldText(settings.Value(key)))
		p.Access.Inputs[tunFieldPrefix+key] = &v
	}
	p.Access.Areas = make(map[string]*textarea.Model)
	for _, key := range []string{"dns-hijack", "route-exclude-address"} {
		p.Access.Areas[tunFieldPrefix+key] = widget.NewTextarea(tunListText(settings.Value(key).([]string)), "", 2)
	}
}

// A comma-separated list can contain more entries than the editor has lines.
// Keep it editable after reopening by grouping only when necessary.
func tunListText(items []string) string {
	if len(items) <= textareaLineLimit {
		return strings.Join(items, "\n")
	}
	var lines []string
	for values := range slices.Chunk(items, 1+(len(items)-1)/textareaLineLimit) {
		lines = append(lines, strings.Join(values, ", "))
	}
	return strings.Join(lines, "\n")
}

// Keep partially entered text in the Bubbles editors until review. A bad
// address must not discard edits in another field or change the saved policy.
func (p *Model) tunProposal() (mihomo.TUNSettings, string, error) {
	next := p.TUN.Settings
	for _, key := range []string{"device", "mtu", "dns-hijack", "route-exclude-address"} {
		id := tunFieldPrefix + key
		var text string
		if input := p.Field(id); input != nil {
			text = input.Value()
			if text == mihomo.TUNFieldText(next.Value(key)) {
				continue
			}
		} else if area := p.Textarea(id); area != nil {
			text = area.Value()
			if text == tunListText(next.Value(key).([]string)) {
				continue
			}
		} else {
			continue
		}
		var err error
		next, err = next.With(key, text)
		if err != nil {
			return next, id, err
		}
	}
	return next, "", nil
}

func (m Editor) ReviewTUN() {
	p := m.Panel
	next, id, err := p.tunProposal()
	if err != nil {
		p.Problem, p.Focus, p.Reveal = m.Locale.Error(err), id, true
		if input := p.Field(id); input != nil {
			input.Err = err
		}
		return
	}
	if !next.Equal(p.TUN.Original) {
		p.TUN.Settings, p.Problem = next, ""
		p.Review(nil)
	}
}

func (p *Model) tunStack() widget.Segmented {
	return widget.Segmented{
		Items: []widget.Segment{
			{ID: tunStackPrefix + "mips", Label: "Mips"},
			{ID: tunStackPrefix + "mixed", Label: "Mixed"},
			{ID: tunStackPrefix + "system", Label: "System"},
			{ID: tunStackPrefix + "gvisor", Label: "gVisor"},
		},
		Selected: tunStackPrefix + p.TUN.Settings.Value("stack").(string),
		Focused:  p.Focus, PointerFocus: p.PointerFocus,
	}
}

func (m Editor) TUNDNSMode() widget.Select {
	return widget.Select{
		Icons: m.Rows.Icons, Layout: widget.SelectField, Value: cmp.Or(m.Panel.TUN.Settings.DNSMode, "auto"),
		Items: []widget.MenuItem{
			{ID: "auto", Label: m.Locale.T("dns.auto")},
			{ID: "disabled", Label: m.Locale.T("tun.dns.disabled")},
			{ID: "hijack", Label: m.Locale.T("tun.dns.hijack")},
			{ID: "native", Label: m.Locale.T("tun.dns.native")},
		},
	}
}

func (m Editor) ChooseTUNDNSMode(value string) {
	p := m.Panel
	p.Focus, p.Reveal = TUNDNSModeID, true
	if !slices.ContainsFunc(m.TUNDNSMode().Items, func(item widget.MenuItem) bool { return item.ID == value }) {
		return
	}
	if value == "auto" {
		value = ""
	}
	p.setTUNValue("dns-mode", value)
}

func (p *Model) setTUNValue(key, value string) {
	settings := p.TUN.Settings
	if key == "auto-route" && value == "false" {
		// Redirection requires routing. Review shows both changes together.
		settings.AutoRedirect = nil
	}
	if next, err := settings.With(key, value); err == nil {
		p.TUN.Settings, p.Problem = next, ""
	}
}

func (p *Model) tunSwitch(id string) widget.Switch {
	key := strings.TrimPrefix(id, tunFieldPrefix)
	on, ok := p.TUN.Settings.Value(key).(bool)
	return widget.Switch{
		On:       on,
		Disabled: !ok || key == "auto-redirect" && p.TUN.Settings.Value("auto-route") == false,
	}
}

func (p *Model) ActivateTUNField(id string, animate func(string, bool)) tea.Cmd {
	if id == "tun.reset" {
		p.loadTUNInputs(mihomo.TUNSettings{})
		return nil
	}
	if p.Textarea(id) != nil || p.Field(id) != nil {
		_, cmd := p.ActivateField(id, animate)
		return cmd
	}
	if p.tunStack().Enabled(id) {
		p.setTUNValue("stack", strings.TrimPrefix(id, tunStackPrefix))
		p.Focus, p.Reveal = id, true
		return nil
	}
	if on, ok := p.tunSwitch(id).Intent(); ok {
		p.setTUNValue(strings.TrimPrefix(id, tunFieldPrefix), strconv.FormatBool(on))
		p.Focus, p.Reveal = id, true
		animate(id, on)
	}
	return nil
}
