package network

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const textareaLineLimit = 10000 // Bubbles textarea's maximum line count.

func (p *Model) UpdateInput(msg tea.Msg, locale i18n.Localizer) tea.Cmd {
	if p.Step != "edit" {
		return nil
	}
	if editor := p.YAMLInput(p.Focus); editor != nil {
		before := editor.Value()
		cmd, problem := editor.Handle(msg, before)
		if problem != "" {
			p.Problem = locale.T(problem)
		} else if editor.Value() != before {
			p.Problem, p.Reveal = "", true
		}
		return cmd
	}
	if area := p.Textarea(p.Focus); area != nil {
		if p.Kind == "tun" {
			switch v := msg.(type) {
			case tea.PasteMsg:
				v.Content = tunListPaste(v.Content)
				msg = v
			case tea.KeyPressMsg:
				// Bubbles also treats MaxHeight as a limit on Enter.
				// Use the same insertion path as a multiline paste so the
				// visible height never limits how many entries can be edited.
				if key.Matches(v, area.KeyMap.InsertNewline) {
					msg = tea.PasteMsg{Content: "\n"}
				}
			}
		}
		// Decline the whole paste to avoid silently truncating a policy.
		if paste, ok := msg.(tea.PasteMsg); ok && area.LineCount()-strings.Count(area.SelectedText(), "\n")+strings.Count(paste.Content, "\n") > textareaLineLimit {
			p.Problem = locale.T("access.listTooLong")
			if p.Kind == "tun" {
				p.Problem = locale.T("tun.settings.listLimit", textareaLineLimit)
				p.TUN.invalidList, p.Reveal = p.Focus, true
			}
			return nil
		}
		before := area.Value()
		var cmd tea.Cmd
		*area, cmd = area.Update(msg)
		changed := area.Value() != before
		if p.Kind == "tun" {
			paste, _ := msg.(tea.PasteMsg)
			if changed || paste.Content != "" {
				p.TUN.editedLists[p.Focus] = true
			}
		}
		if changed {
			p.Problem, p.Reveal = "", true
			p.TUN.invalidList = ""
		}
		return cmd
	}
	input := p.Field(p.Focus)
	if input == nil {
		return nil
	}
	before := input.Value()
	position := input.Position()
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	// The wildcard is a complete address. Typing or pasting into it starts
	// a new address, including when Bubbles delivers a clipboard paste.
	if p.Focus == BindAddressID && before == "*" && len(input.Value()) > 1 {
		if position == 0 {
			input.SetValue(strings.TrimSuffix(input.Value(), "*"))
		} else {
			input.SetValue(strings.TrimPrefix(input.Value(), "*"))
		}
		input.CursorEnd()
	}
	if input.Value() != before {
		if p.Kind == DNSOverrideID && p.Focus == nameID {
			p.syncSuffix()
		}
		if p.Focus == BindAddressID {
			p.Access.BindMenu.Dismiss()
		}
		p.fieldEdited(p.Focus, input)
	}
	return cmd
}

func (p *Model) fieldEdited(id string, input *textinput.Model) {
	if p.Kind == DNSQueryID {
		p.query.pending, p.query.result = nil, nil
	}
	input.Err, p.Problem, p.Plan = nil, "", app.RuntimeSettingsPlan{}
	p.TUN.invalidList = ""
	if id == p.Access.bindField {
		p.Access.bindField, p.Access.bindMessage = "", ""
	}
	p.Access.randomPort = nil
	p.Reveal = true
}

func (p *Model) HasFieldTooltips() bool {
	return p.Open && (p.Kind == "proxy" || p.Kind == "control" || p.Kind == "lan" || p.Kind == "tun") && p.Step == "edit"
}

// Each segmented field has one help icon shared by all its options.
func (p *Model) TooltipFocus() string {
	if p.Kind == "tun" {
		for _, prefix := range []string{tunStackPrefix, tunDNSPrefix} {
			if strings.HasPrefix(p.Focus, prefix) {
				return strings.TrimSuffix(prefix, ".")
			}
		}
	}
	return p.Focus
}

func (p *Model) EditingText() bool {
	return p.Step == "edit" && (p.Field(p.Focus) != nil || p.Textarea(p.Focus) != nil || p.YAMLInput(p.Focus) != nil)
}

// A segmented field is one Tab stop. Re-enter it at the selected item.
func segmentTabStop(group widget.Segmented, id string) bool {
	if group.Contains(group.Focused) {
		return id == group.Focused
	}
	return id == group.Selected
}

func (p *Model) moveFocus(reverse bool) {
	if next := widget.NextFocus(p.Controls, p.Focus, reverse); next != "" {
		p.Focus, p.Reveal = next, true
	}
}

// A field may produce a Bubbles command. A dialog action is dispatched by
// the root, exactly like a click on the corresponding button.
func (p *Model) HandleKey(k tea.KeyPressMsg, locale i18n.Localizer) (string, tea.Cmd) {
	key := k.String()
	if c := p.yamlControls(); c.modeID != "" {
		if k.IsRepeat && (key == "f2" || key == "ctrl+s") {
			return "", nil
		}
		switch key {
		case "f2":
			return c.modeID, nil
		case "ctrl+s":
			return "ports.save", nil
		case "tab", "shift+tab", "esc":
			// The dialog handles navigation and cancellation.
		default:
			if p.Focus == c.textID && c.editor != nil {
				return "", p.UpdateInput(k, locale)
			}
		}
	}
	var choices widget.Segmented
	if p.Kind == "tun" && p.Step == "edit" && !p.EditingText() {
		choices = p.tunChoices(p.Focus)
		if _, ok := p.tunSwitch(p.Focus).KeyIntent(k, true); ok {
			return p.Focus, nil
		}
	}
	if p.Kind == DNSOverrideID && p.Step == "edit" {
		if id := p.dnsKey(key); id != "" {
			return id, nil
		}
		for _, prefix := range []string{ModePrefix, IPv6Prefix, scopePrefix} {
			if strings.HasPrefix(p.Focus, prefix) {
				choices = p.dnsChoices(prefix, locale)
				break
			}
		}
	}
	if p.Kind == "proxy" && p.Step == "edit" && (strings.HasSuffix(p.Focus, ".toggle") || strings.HasSuffix(p.Focus, ".random")) &&
		(key == "space" || key == " ") && !k.IsRepeat {
		return p.Focus, nil
	}
	if choices.Contains(p.Focus) {
		switch key {
		case "left", "right":
			step := 1
			if key == "left" {
				step = -1
			}
			p.Focus, p.Reveal = choices.NextFocus(step), true
			return "", nil
		case "space", " ":
			return p.Focus, nil
		}
	}
	if (p.Focus == ControlEnabledID || p.Focus == AllowLANID || p.Focus == CoreEnabledID || p.Focus == TUNEnableID) && (key == "enter" || key == "space" || key == " ") {
		return p.Focus, nil
	}
	if p.Kind == "lan" && p.Step == "edit" && p.BindKey(key) {
		return "", nil
	}
	if p.Step == "edit" && p.Textarea(p.Focus) != nil && (key == "enter" || key == "up" || key == "down" ||
		p.Kind == "tun" && (key == "pgup" || key == "pgdown")) {
		return "", p.UpdateInput(k, locale)
	}
	if p.Kind != "" {
		switch key {
		case "down":
			key = "tab"
		case "up":
			key = "shift+tab"
		case "space", " ", "left", "right":
			if IsDisclosure(p.Focus) || p.Focus == "terminal.default" || p.Focus == "ports.private" {
				return p.Focus, nil
			}
		}
	}
	switch key {
	case "esc":
		if p.StartConflict != nil && p.Step == "edit" || p.Step == "review" {
			return "ports.back", nil
		}
		return "ports.cancel", nil
	case "tab", "shift+tab":
		p.moveFocus(key == "shift+tab")
	case "enter":
		if k.IsRepeat {
			return "", nil
		}
		if p.StartConflict != nil && p.Step == "edit" && p.Focus == "ports.mixed" {
			return "ports.start", nil
		}
		if p.Step == "edit" && p.Field(p.Focus) != nil {
			if p.Kind == DNSQueryID {
				return testDNSID, nil
			}
			if p.Kind == DNSOverrideID || p.Kind == "tun" {
				p.moveFocus(false)
				return "", nil
			}
			return "ports.save", nil
		}
		return p.Focus, nil
	case "pgup", "pgdown":
		p.Viewport, _ = p.Viewport.Update(k)
	default:
		return "", p.UpdateInput(k, locale)
	}
	return "", nil
}

// Hit order follows the clipped screen regions, not the keyboard order.
// An open address menu consumes outside clicks without activating the page below.
func (p *Model) Pointer(event tea.MouseMsg, targets []layout.Region) (hover string, activate bool) {
	k := event.Mouse()
	menu := &p.Access.BindMenu
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		vertical := k.Button == tea.MouseWheelUp || k.Button == tea.MouseWheelDown
		if vertical && p.Kind == "tun" && p.Step == "edit" && p.scrollTUNList(k, targets) {
			return p.Focus, false
		}
		if menu.Open && vertical && menu.Bounds.Contains(k.X, k.Y) {
			step := 1
			if k.Button == tea.MouseWheelUp {
				step = -1
			}
			menu.move(step)
			p.Reveal = true
		} else {
			p.Viewport, _ = p.Viewport.Update(event)
		}
		return "", false
	}
	_, clicked := event.(tea.MouseClickMsg)
	if menu.Open && clicked && (k.Button == tea.MouseRight || k.Button == tea.MouseLeft && !menu.Bounds.Contains(k.X, k.Y)) {
		menu.Dismiss()
		p.Reveal = true
		return "", false
	}
	for _, hit := range targets {
		if !hit.Contains(k.X, k.Y) {
			continue
		}
		if menu.Open && !strings.HasPrefix(hit.ID, BindOptionPrefix) {
			return "", false
		}
		return hit.ID, !hit.TooltipOnly() && clicked && k.Button == tea.MouseLeft
	}
	return "", false
}

func IsDisclosure(id string) bool {
	if strings.HasPrefix(id, "ports.route.open.") {
		return true
	}
	switch id {
	case TerminalBypassSection, SystemBypassSection, AuthBypassID, "ports.tlsSection", "ports.corsSection", "ports.advancedSection":
		return true
	}
	return false
}

// ActivateField handles controls belonging to the editor. Clipboard writes,
// backend requests and dialog changes are handled by the caller.
func (p *Model) ActivateField(id string, animate func(string, bool)) (bool, tea.Cmd) {
	if p.Kind == "auth" && p.activateAuth(id) {
		return true, nil
	}
	if p.Kind == "lan" && p.Access.AllowLAN && p.activateBindControl(id) {
		return true, textinput.Blink
	}
	switch id {
	case AllowLANID:
		p.Access.AllowLAN = !p.Access.AllowLAN
		animate(id, p.Access.AllowLAN)
		p.Access.BindMenu.Dismiss()
		p.Focus, p.Reveal, p.Problem = id, true, ""
		return true, nil
	case RandomSecretID:
		if field := p.Field("ports.secret"); field != nil {
			field.SetValue(app.NewControllerSecret())
			field.CursorStart()
			p.Problem, p.Plan = "", app.RuntimeSettingsPlan{}
			p.Focus, p.Reveal = id, true
		}
		return true, nil
	case ControlEnabledID:
		p.setControlEnabled(!p.Access.ControlEnabled)
		animate(id, p.Access.ControlEnabled)
		p.Focus, p.Reveal, p.Problem = id, true, ""
		return true, nil
	case "ports.tlsSection", "ports.corsSection", "ports.advancedSection":
		p.Access.Sections[id] = !p.Access.Sections[id]
		p.Focus, p.Reveal = id, true
		return true, nil
	case "ports.private":
		if p.Access.ControlEnabled {
			p.Access.Private = !p.Access.Private
			animate(id, p.Access.Private)
			p.Focus, p.Reveal, p.Problem = id, true, ""
		}
		return true, nil
	case "ports.rulesReset":
		p.resetRules()
		return true, nil
	}
	if area := p.Textarea(id); area != nil {
		p.Focus, p.Reveal = id, true
		return true, area.Focus()
	}
	if p.Field(id) != nil {
		p.Focus, p.Reveal = id, true
		return true, textinput.Blink
	}

	return false, nil
}
