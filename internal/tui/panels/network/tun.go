package network

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	TUNModeID      = "tun.mode"
	TUNYAMLID      = "tun.yaml"
	tunFieldPrefix = "tun.field."
	tunStackPrefix = tunFieldPrefix + "stack."
	tunDNSPrefix   = tunFieldPrefix + "dns-mode."
	tunHijackID    = tunFieldPrefix + "dns-hijack"
	tunExcludeID   = tunFieldPrefix + "route-exclude-address"
	TUNEnableID    = "tun.enable"
)

type TUNDraft struct {
	app.TUNEditor
	Original    mihomo.TUNSettings
	YAML        YAMLEditor
	yamlSource  string // Last valid document, retained while editing the form.
	invalidList string
	editedLists map[string]bool
}

func (p *Model) InitTUN(editor app.TUNEditor) {
	p.TUN = TUNDraft{TUNEditor: editor, Original: editor.Settings}
	p.loadTUNInputs(editor.Settings)
}

func (p *Model) loadTUNInputs(settings mihomo.TUNSettings) {
	p.TUN.YAML = nil
	p.TUN.Settings = settings
	p.TUN.invalidList = ""
	p.TUN.editedLists = make(map[string]bool)
	p.Step, p.Focus, p.Reveal, p.Problem = "edit", p.FirstField(), true, ""
	p.Access.Inputs = make(map[string]*textinput.Model)
	for _, key := range []string{"device", "mtu"} {
		v := textinput.New()
		v.SetVirtualCursor(false)
		v.SetValue(mihomo.TUNFieldText(settings.Value(key)))
		p.Access.Inputs[tunFieldPrefix+key] = &v
	}
	p.Access.Areas = make(map[string]*textarea.Model)
	for _, field := range []struct {
		id               string
		minRows, maxRows int
	}{{tunHijackID, 1, 4}, {tunExcludeID, 3, 6}} {
		items := settings.Value(strings.TrimPrefix(field.id, tunFieldPrefix)).([]string)
		area := widget.NewTextarea(tunListText(items), "", field.minRows)
		area.DynamicHeight, area.MinHeight, area.MaxHeight = true, field.minRows, field.maxRows
		p.Access.Areas[field.id] = area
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

func tunListPaste(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if !strings.ContainsAny(text, ",，") {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		items := strings.FieldsFunc(strings.TrimSpace(line), func(r rune) bool { return r == ',' || r == '，' })
		for j := range items {
			items[j] = strings.TrimSpace(items[j])
		}
		lines[i] = strings.Join(items, "\n")
	}
	return strings.Join(lines, "\n")
}

// Let the form scroll again when the focused list reaches its edge.
func (p *Model) scrollTUNList(mouse tea.Mouse, targets []layout.Region) bool {
	area := p.Textarea(p.Focus)
	if area == nil {
		return false
	}
	hit, ok := layout.Find(targets, p.Focus)
	if !ok || !hit.Contains(mouse.X, mouse.Y) {
		return false
	}
	before := area.ScrollYOffset()
	if mouse.Button == tea.MouseWheelUp {
		if before == 0 {
			return false
		}
		area.PageUp()
		if area.ScrollYOffset() == before {
			area.PageUp()
		}
	} else {
		if area.ScrollPercent() >= 1 {
			return false
		}
		area.PageDown()
		if area.ScrollYOffset() == before {
			area.PageDown()
		}
	}
	return area.ScrollYOffset() != before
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
			// Editing back to the displayed default (including an empty
			// list) is an explicit choice. Unvisited lists remain omitted.
			if !p.TUN.editedLists[id] && text == tunListText(next.Value(key).([]string)) {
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

// Both switching views and reviewing validate the same draft. On failure
// keep the active editor and focus the offending input.
func (m Editor) readTUN() (mihomo.TUNSettings, bool) {
	p := m.Panel
	if editor := p.TUN.YAML; editor != nil {
		text := editor.Value()
		next, err := mihomo.ParseTUNSettingsYAML(text)
		if err != nil {
			p.Problem, p.Focus, p.Reveal = m.Locale.Error(err), TUNYAMLID, true
			return next, false
		}
		p.TUN.yamlSource, p.Problem = text, ""
		return next, true
	}
	next, id, err := p.tunProposal()
	p.TUN.invalidList = ""
	if err != nil {
		p.Problem, p.Focus, p.Reveal = m.Locale.Error(err), id, true
		if input := p.Field(id); input != nil {
			input.Err = err
		} else if area := p.Textarea(id); area != nil {
			// The core reports entry numbers. Empty lines and comma-separated
			// entries make those differ from the line the user needs to edit.
			key := strings.TrimPrefix(id, tunFieldPrefix)
			line, content := 0, area.Value()
			for text := range strings.SplitSeq(content, "\n") {
				line++
				if _, issue := (mihomo.TUNSettings{}).With(key, text); issue != nil {
					p.TUN.invalidList = id
					p.Problem = m.Locale.T(id+".invalid", line)
					focusTUNLine(area, line-1, len(content))
					break
				}
			}
		}
		return next, false
	}
	return next, true
}

func (m Editor) ReviewTUN() {
	p := m.Panel
	next, ok := m.readTUN()
	if !ok {
		return
	}
	p.TUN.Settings, p.Problem = next, ""
	if !next.Equal(p.TUN.Original) {
		p.Review(nil)
	} else if p.TUN.YAML != nil {
		p.Focus, p.Reveal = TUNYAMLID, true
	}
}

func (m Editor) switchTUNMode() tea.Cmd {
	p := m.Panel
	next, ok := m.readTUN()
	if !ok {
		return nil
	}
	if p.TUN.YAML != nil {
		p.loadTUNInputs(next)
		p.Viewport.GotoTop()
		return nil
	}
	return m.openTUNYAML(next, p.TUN.yamlSource)
}

func (m Editor) openTUNYAML(next mihomo.TUNSettings, source string) tea.Cmd {
	p := m.Panel
	text, err := next.YAMLText(source)
	if err != nil {
		p.Problem = m.Locale.Error(err)
		return nil
	}
	editor := m.openYAML(TUNYAMLID, text)
	if editor == nil {
		return nil
	}
	p.Access = accessDraft{}
	p.TUN.Settings, p.TUN.YAML, p.TUN.yamlSource = next, editor, text
	return editor.Focus()
}

// Textarea positions are relative to the scrolled, soft-wrapped viewport.
// Seek the first display row of the invalid logical line without moving the
// cursor one line at a time (each move recalculates the viewport).
func focusTUNLine(area *textarea.Model, row, size int) {
	offset := area.ScrollYOffset()
	y := row
	if area.PositionAt(0, y-offset).Row < row {
		y = sort.Search(size+1, func(n int) bool { return area.PositionAt(0, n-offset).Row >= row })
	}
	area.BeginSelection(0, y-offset)
	area.EndSelection()
}

func (p *Model) tunChoices(id string) widget.Segmented {
	group := widget.Segmented{Focused: p.Focus, PointerFocus: p.PointerFocus}
	switch {
	case strings.HasPrefix(id, tunStackPrefix):
		group.Selected = tunStackPrefix + p.TUN.Settings.Value("stack").(string)
		group.Items = []widget.Segment{
			widget.ValueSegment(tunStackPrefix, "mips"),
			widget.ValueSegment(tunStackPrefix, "mixed"),
			widget.ValueSegment(tunStackPrefix, "system"),
			widget.ValueSegment(tunStackPrefix, "gvisor"),
		}
	case strings.HasPrefix(id, tunDNSPrefix):
		group.Selected = tunDNSPrefix + p.TUN.Settings.DNSMode
		group.Items = []widget.Segment{
			{ID: tunDNSPrefix, Label: networkview.UnsetDNSMode},
			widget.ValueSegment(tunDNSPrefix, "disabled"),
			widget.ValueSegment(tunDNSPrefix, "native"),
			widget.ValueSegment(tunDNSPrefix, "hijack"),
		}
	}
	return group
}

func (p *Model) setTUNValue(key, value string) {
	settings := p.TUN.Settings
	if key == "auto-route" && value == "false" && settings.Value("auto-redirect") == true {
		// Redirection requires routing. Review shows both changes together.
		settings.AutoRedirect = nil
	}
	if next, err := settings.With(key, value); err == nil {
		p.TUN.Settings, p.Problem, p.TUN.invalidList = next, "", ""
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

func IsTUNField(id string) bool {
	return id == TUNModeID || id == TUNYAMLID || id == "tun.reset" || strings.HasPrefix(id, tunFieldPrefix)
}

func (m Editor) ActivateTUNField(id string, animate func(string, bool)) tea.Cmd {
	p := m.Panel
	switch id {
	case TUNModeID:
		return m.switchTUNMode()
	case "tun.reset":
		if p.TUN.YAML != nil {
			return m.openTUNYAML(mihomo.TUNSettings{}, "")
		}
		p.TUN.yamlSource = ""
		p.loadTUNInputs(mihomo.TUNSettings{})
		return nil
	}
	if p.TUN.YAML != nil {
		if id == TUNYAMLID {
			p.Focus = TUNYAMLID
			return p.TUN.YAML.Focus()
		}
		return nil
	}
	if p.Textarea(id) != nil || p.Field(id) != nil {
		_, cmd := p.ActivateField(id, animate)
		return cmd
	}
	if p.tunChoices(id).Enabled(id) {
		key, value, _ := strings.Cut(strings.TrimPrefix(id, tunFieldPrefix), ".")
		p.setTUNValue(key, value)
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
