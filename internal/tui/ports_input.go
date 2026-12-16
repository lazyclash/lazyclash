package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (p *portsState) updateInput(msg tea.Msg, locale i18n.Localizer) tea.Cmd {
	if p.step != "edit" {
		return nil
	}
	if area := p.textarea(p.focus); area != nil {
		// Bubbles clamps pasted text to 10,000 lines. Decline the whole
		// paste instead of applying a silently truncated access policy.
		if paste, ok := msg.(tea.PasteMsg); ok && area.LineCount()-strings.Count(area.SelectedText(), "\n")+strings.Count(paste.Content, "\n") > 10000 {
			p.err = locale.T("access.listTooLong")
			return nil
		}
		before := area.Value()
		var cmd tea.Cmd
		*area, cmd = area.Update(msg)
		if area.Value() != before {
			p.err, p.reveal = "", true
		}
		return cmd
	}
	input := p.field(p.focus)
	if input == nil {
		return nil
	}
	before := input.Value()
	position := input.Position()
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	// The wildcard is a complete address. Typing or pasting into it starts
	// a new address, including when Bubbles delivers a clipboard paste.
	if p.focus == bindAddressID && before == "*" && len(input.Value()) > 1 {
		if position == 0 {
			input.SetValue(strings.TrimSuffix(input.Value(), "*"))
		} else {
			input.SetValue(strings.TrimPrefix(input.Value(), "*"))
		}
		input.CursorEnd()
	}
	if input.Value() != before {
		if p.focus == bindAddressID {
			p.access.bindMenu.dismiss()
		}
		input.Err, p.err, p.plan = nil, "", app.RuntimeSettingsPlan{}
		if p.focus == p.access.bindField {
			p.access.bindField, p.access.bindMessage = "", ""
		}
		p.reveal = true
	}
	return cmd
}

func (p *portsState) hasFieldTooltips() bool {
	return p.open && (p.kind == "proxy" || p.kind == "control" || p.kind == "lan") && p.step == "edit"
}

func (p *portsState) editingText() bool {
	return p.step == "edit" && (p.field(p.focus) != nil || p.textarea(p.focus) != nil)
}

func (p *portsState) moveFocus(reverse bool) {
	p.normalizeProxyZero()
	if next := components.NextFocus(p.controls, p.focus, reverse); next != "" {
		p.focus, p.reveal = next, true
	}
}

// A field may produce a Bubbles command. A dialog action is dispatched by
// the root, exactly like a click on the corresponding button.
func (p *portsState) handleKey(k tea.KeyPressMsg, locale i18n.Localizer) (string, tea.Cmd) {
	var choices components.Segmented
	if p.kind == dnsOverrideID && p.step == "edit" && p.core.enabled {
		for _, prefix := range []string{modePrefix, ipv6Prefix} {
			if strings.HasPrefix(p.focus, prefix) {
				choices = p.dnsChoices(prefix, locale)
				break
			}
		}
	}
	key := k.String()
	if choices.Contains(p.focus) {
		switch key {
		case "left", "right":
			step := 1
			if key == "left" {
				step = -1
			}
			p.focus, p.reveal = choices.NextFocus(step), true
			return "", nil
		case "space", " ":
			return p.focus, nil
		}
	}
	if (p.focus == controlEnabledID || p.focus == allowLANID || p.focus == coreEnabledID) && (key == "enter" || key == "space" || key == " ") {
		return p.focus, nil
	}
	if p.kind == "lan" && p.step == "edit" && p.bindMenuKey(key) {
		return "", nil
	}
	if p.step == "edit" && p.textarea(p.focus) != nil && (key == "enter" || key == "up" || key == "down") {
		return "", p.updateInput(k, locale)
	}
	if p.kind != "" {
		switch key {
		case "down":
			key = "tab"
		case "up":
			key = "shift+tab"
		case "space", " ", "left", "right":
			if isDisclosure(p.focus) || p.focus == "terminal.default" || p.focus == "tun.policy" || p.focus == "ports.private" {
				return p.focus, nil
			}
		}
	}
	switch key {
	case "esc":
		if p.startConflict != nil && p.step == "edit" || p.step == "review" {
			return "ports.back", nil
		}
		return "ports.cancel", nil
	case "tab", "shift+tab":
		p.moveFocus(key == "shift+tab")
	case "enter":
		if k.IsRepeat {
			return "", nil
		}
		if p.startConflict != nil && p.step == "edit" && p.focus == "ports.mixed" {
			return "ports.start", nil
		}
		if p.step == "edit" && p.field(p.focus) != nil {
			return "ports.save", nil
		}
		return p.focus, nil
	case "pgup", "pgdown":
		p.viewport, _ = p.viewport.Update(k)
	default:
		return "", p.updateInput(k, locale)
	}
	return "", nil
}

// Hit order follows the clipped screen regions, not the keyboard order.
// An open address menu consumes outside clicks without activating the page below.
func (p *portsState) pointer(event tea.MouseMsg, targets []layout.Region) (hover string, activate bool) {
	k := event.Mouse()
	menu := &p.access.bindMenu
	pointer := layout.Region{X: k.X, Y: k.Y, W: 1, H: 1}
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		vertical := k.Button == tea.MouseWheelUp || k.Button == tea.MouseWheelDown
		if menu.open && vertical && layout.Overlap(pointer, menu.bounds) {
			step := 1
			if k.Button == tea.MouseWheelUp {
				step = -1
			}
			menu.move(step)
			p.reveal = true
		} else {
			p.viewport, _ = p.viewport.Update(event)
		}
		return "", false
	}
	_, clicked := event.(tea.MouseClickMsg)
	if menu.open && clicked && (k.Button == tea.MouseRight || k.Button == tea.MouseLeft && !layout.Overlap(pointer, menu.bounds)) {
		menu.dismiss()
		p.reveal = true
		return "", false
	}
	for _, hit := range targets {
		if !layout.Overlap(pointer, hit) {
			continue
		}
		if menu.open && !strings.HasPrefix(hit.ID, bindOptionPrefix) {
			return "", false
		}
		return hit.ID, !hit.TooltipOnly() && clicked && k.Button == tea.MouseLeft
	}
	return "", false
}

// If Tab would have reached the zero's clear button, that control disappears
// along with the value. Skip it in this same navigation event.
func (p *portsState) normalizeProxyZero() {
	if p.kind != "proxy" || p.step != "edit" {
		return
	}
	if input := p.field(p.focus); input != nil {
		raw := strings.TrimSpace(input.Value())
		if raw != "" && strings.Trim(raw, "0") == "" {
			input.SetValue("")
			p.controls = slices.DeleteFunc(p.controls, func(id string) bool { return id == p.focus+".clear" })
		}
	}
}
