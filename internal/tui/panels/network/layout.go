package network

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (p *Model) ResetBounds() {
	p.Access.BindMenu.Bounds, p.BodyBounds = layout.Region{}, layout.Region{}
}

func (p *Model) SuspendLayout() {
	p.Controls = nil
	if p.Step == "review" && p.Focus == "ports.apply" {
		p.Focus = "ports.back"
	} else if p.Kind == DNSOverrideID && p.Focus == confirmID {
		p.Focus = cancelID
	}
}

func (p *Model) accessLayout() bool {
	return p.EditingAccess() || p.Kind == "copyProxy" || p.Kind == DNSQueryID || p.Core != nil
}

func (p *Model) proxySettings() bool {
	return p.Kind == "bypass" || p.Kind == "terminal" || p.Kind == "system" || p.Kind == "tun"
}

func (p *Model) DialogWidth(w int, icons widget.Icons) int {
	// Network dialogs span the dashboard but always leave a visible gutter.
	preferred := min(66, max(34, w*3/5))
	switch {
	case p.Kind == "lan" && p.Step == "edit":
		preferred = p.bindDialogWidth(icons)
	case p.Kind == "control":
		preferred = 110
	case p.Kind == "auth":
		preferred = 100
	case p.Kind == "copyProxy":
		preferred = 48
	case p.Kind == "proxy" || p.Kind == "rules" || p.Kind == DNSQueryID || p.Core != nil:
		preferred = 66
	case p.accessLayout():
		preferred = 78
	case p.Kind == "terminal":
		preferred = 56
	case p.proxySettings():
		preferred = max(74, min(82, w-20))
	}
	return min(preferred, max(0, w-4))
}

func (p *Model) DialogInset(width int) int {
	if p.proxySettings() && width >= 82 {
		return widget.DialogInset + 1
	}
	if width < 34 || (p.Kind == DNSOverrideID || p.Kind == DNSQueryID) && width < 42 {
		return 1
	}
	if (p.Kind == "proxy" || p.proxySettings()) && width < 54 {
		return widget.DialogPadding
	}
	return widget.DialogInset
}

// The body is the entire document for keyboard traversal. Pointer regions
// are clipped separately after scrolling, keeping nested controls first.
func (p *Model) collectControls(doc modal.Document, buttons []modal.Action) {
	if len(buttons) == 1 && p.Kind == "tun" && len(doc.Targets) == 0 {
		p.Focus = buttons[0].ID
	}
	p.Controls = nil
	if mode := p.yamlLayout(doc).modeID; mode != "" && !doc.Busy {
		p.Controls = append(p.Controls, mode)
	}
	keyboardTargets := doc.Targets
	if (p.Kind == "lan" || p.Kind == "terminal") && p.Step == "edit" {
		// The input frame follows its nested clear and picker targets for mouse
		// hit testing. Keyboard traversal follows their positions on screen.
		keyboardTargets = slices.Clone(doc.Targets)
		slices.SortStableFunc(keyboardTargets, func(a, b layout.Region) int {
			if a.Y != b.Y {
				return a.Y - b.Y
			}
			return a.X - b.X
		})
	}
	for _, hit := range keyboardTargets {
		if p.Kind == "tun" {
			if group := p.tunChoices(hit.ID); group.Contains(hit.ID) && !segmentTabStop(group, hit.ID) {
				continue
			}
		}
		if p.Kind == "tun" && strings.HasSuffix(hit.ID, ".clear") && p.Field(strings.TrimSuffix(hit.ID, ".clear")) != nil {
			continue
		}
		if p.Kind == DNSOverrideID && !p.dnsTabStop(hit.ID, doc.Locale) {
			continue
		}
		if !hit.TooltipOnly() && !strings.HasPrefix(hit.ID, BindOptionPrefix) {
			p.Controls = append(p.Controls, hit.ID)
		}
	}
}

func (p *Model) footer(doc modal.Document, buttons []modal.Action) layout.Block {
	inner := doc.Width
	var actions []widget.ButtonSpec
	for _, button := range buttons {
		blocked := doc.Busy && button.ID != "ports.cancel" || p.Cancelling && button.ID == "ports.cancel" || doc.Disabled != nil && doc.Disabled(button.ID)
		primary := button.ID == "bypass.refresh" || button.ID == "ports.start" ||
			strings.HasPrefix(button.ID, "system.") ||
			button.ID == "ports.save" || button.ID == "ports.retry" || button.ID == "ports.done" && p.Applied
		kind := widget.ButtonSecondary
		if button.ID == "ports.apply" || button.ID == confirmID {
			kind = widget.ButtonDangerConfirm
		} else if primary || button.ID == doneID || button.ID == testDNSID {
			kind = widget.ButtonPrimary
		} else if button.ID == "ports.rulesReset" {
			kind = widget.ButtonText
		}
		actions = append(actions, widget.ModalFooterButton(button.ID, button.Label, widget.ButtonOptions{Decorations: doc.Decorations, Kind: kind,
			Compact: p.Kind == "rules" && inner < 40,
			Focused: doc.Pointer.Keyboard(p.Focus) == button.ID, Hovered: doc.Hover == button.ID,
			Disabled: blocked && !doc.Busy, Busy: blocked && doc.Busy, Plain: doc.Plain}))
	}
	footer := widget.FooterButtons(inner, actions...)
	for _, hit := range footer.Targets {
		p.Controls = append(p.Controls, hit.ID)
	}
	return footer
}

type Dialog struct {
	doc                                   modal.Document
	footer                                layout.Block
	errors                                []string
	Height, bodyY, bodyH, errorY, footerY int
}

func (p *Model) LayoutDialog(doc modal.Document, buttons []modal.Action, h int, floating bool) Dialog {
	p.collectControls(doc, buttons)
	footer := p.footer(doc, buttons)
	inner, access := doc.Width, p.accessLayout()
	bodyY := 5
	if access || p.proxySettings() {
		bodyY = 3
		if h >= 24 || p.proxySettings() && h >= 18 {
			bodyY = 4
		}
	} else if p.StartConflict != nil {
		bodyY = 3
	} else if h < 30 {
		bodyY = 2
	}
	var errors []string
	if p.Problem != "" && !p.inlineTUNProblem() {
		errors = strings.Split(layout.Wrap(p.Problem, inner), "\n")
	}
	if floating {
		frame := bodyY + len(footer.Lines) + 2
		fixed := frame + len(errors)
		mode := p.yamlLayout(doc)
		if mode.editor == nil {
			doc.SpaceControls(h-fixed-len(doc.Lines), p.Kind == "copyProxy" && bodyY == 3)
		}
		if mode.modeID != "" {
			// Measure the opening form once. Allow room for the standard
			// form after a resize, and for longer lists already on screen.
			if p.editBodyRows == 0 {
				p.editBodyRows = max(34, len(doc.Lines)+1)
			}
			h = min(h, frame+p.editBodyRows)
			if mode.editor != nil {
				p.fitYAML(&doc, mode.editor, h-fixed)
			}
		} else {
			if p.proxySettings() && len(doc.Lines) > 0 && fixed+len(doc.Lines) < h && doc.Lines[len(doc.Lines)-1] != "" {
				doc.Blank()
			}
			h = min(h, fixed+len(doc.Lines))
		}
	}
	footerY := h - len(footer.Lines) - 1
	// Validation stays next to the fixed actions instead of disappearing below
	// the editor. Keep at least a complete field in the scrolling body; unusually
	// long diagnostics also remain available in full at the end of that body.
	errorHeight := min(len(errors), max(1, (footerY-bodyY-1)/2))
	if len(errors) > errorHeight {
		doc.Blank()
		doc.Line(theme.Render(p.Problem, theme.Error, theme.ModalBackground, false))
		errors = append([]string(nil), errors[:errorHeight]...)
		errors[len(errors)-1] = layout.Crop(errors[len(errors)-1], max(1, inner-2)) + " …"
	}
	errorY := footerY - 1 - errorHeight
	bodyH := max(1, errorY-bodyY)
	p.setViewport(doc, bodyH)
	return Dialog{
		doc: doc, footer: footer, errors: errors, Height: h,
		bodyY: bodyY, bodyH: bodyH, errorY: errorY, footerY: footerY,
	}
}

func (p *Model) setViewport(doc modal.Document, bodyH int) {
	p.Viewport.SetWidth(doc.Width)
	p.Viewport.SetHeight(bodyH)
	p.Viewport.SetContentLines(doc.Lines)
	if p.Reveal {
		for _, hit := range doc.Targets {
			if hit.ID == strings.TrimSuffix(p.Focus, ".clear") {
				// The focus marker and copy icon identify a wrapped account
				// on its first line, even if the name exceeds the viewport.
				if p.Kind == "copyProxy" && hit.H > bodyH {
					p.Viewport.SetYOffset(hit.Y)
					break
				}
				// Keep the field and any wrapped feedback visible together.
				top, bottom := max(0, hit.Y+min(-1, hit.InputLabel.Min.Y)), hit.Y+hit.H
				bottom = max(bottom, min(doc.FocusedRowEnd, hit.Y+bodyH))
				if hit.ID == BindAddressID && p.Access.BindMenu.Open {
					// On very short screens prioritize the whole highlighted option.
					bottom = max(bottom, doc.FocusedRowEnd)
				}
				if top < p.Viewport.YOffset() {
					p.Viewport.SetYOffset(top)
				}
				if bottom > p.Viewport.YOffset()+bodyH {
					p.Viewport.SetYOffset(bottom - bodyH)
				}
			}
		}
		p.Reveal = false
	}
	p.Viewport.SetYOffset(p.Viewport.YOffset())
}

func (p *Model) DrawDialog(surface widget.Surface, dialog Dialog, inset int, subtitle string, rows modal.Rows, tunTitle string) ([]layout.Region, layout.Region) {
	doc, footer, errors := dialog.doc, dialog.footer, dialog.errors
	bodyY, bodyH, errorY, footerY := dialog.bodyY, dialog.bodyH, dialog.errorY, dialog.footerY
	inner, access := doc.Width, p.accessLayout()
	var offscreen layout.Region
	title := "ports.title"
	if p.StartConflict != nil {
		title = "ports.startConflict.title"
	} else if p.Kind == DNSQueryID {
		title = DNSQueryID
	} else if p.Core != nil {
		title = p.Kind
		if p.Kind == DNSOverrideID && p.Step == "edit" && p.Core.page != "" {
			title = p.Core.page
		}
	} else if access {
		title = "access." + p.Kind + "Title"
	} else if p.Kind == "tun" {
		title = tunTitle
	} else if p.Kind != "" {
		title = "network." + p.Kind + "Config.title"
	}
	var hits []layout.Region
	if p.yamlLayout(doc).modeID != "" {
		hits = surface.PutBlock(inset, 1, p.yamlHeader(doc, doc.Locale.T(title), subtitle))
		surface.Divider(2)
	} else if access || p.proxySettings() {
		if access && p.Step == "edit" {
			subtitle = ""
		}
		modal.Header(surface, doc.Locale.T(title), subtitle, inset)
	} else {
		heading := doc.Locale.T(title)
		surface.Put(inset, 1, layout.Crop(heading, inner))
		if bodyY == 5 {
			surface.Put(inset, 2, theme.Render(subtitle, theme.Muted, theme.ModalBackground, false))
			surface.Divider(3)
		}
	}
	bounds := layout.Region{X: inset, Y: bodyY, W: inner, H: bodyH}
	lines := strings.Split(p.Viewport.View(), "\n")
	rows.PutBody(surface, bounds, lines[:min(bodyH, len(lines))], doc.Targets, p.PointerFocus.Keyboard(p.Focus), p.Viewport.YOffset())
	body := surface.Screen(bounds)
	p.BodyBounds = body
	screenBodyHit := func(hit layout.Region) (layout.Region, bool) {
		hit.X += body.X
		hit.Y += body.Y - p.Viewport.YOffset()
		if clipped, ok := layout.Clip(hit, body.X, body.Y, body.W, body.H); ok {
			return clipped, true
		}
		return layout.Region{}, false
	}
	p.Access.BindMenu.Bounds, _ = screenBodyHit(doc.OptionList)
	for _, hit := range doc.Targets {
		if clipped, ok := screenBodyHit(hit); ok {
			hits = append(hits, clipped)
		} else if hit.Tooltip.Owner != "" && hit.Tooltip.Owner == p.TooltipFocus() {
			offscreen = hit
		}
	}
	for i, line := range errors {
		surface.Put(inset, errorY+i, theme.Render(layout.Pad(line, inner), theme.Error, theme.ModalBackground, false))
	}
	surface.Divider(footerY - 1)
	hits = append(hits, surface.PutBlock(inset, footerY, footer)...)
	if len(doc.Lines) > bodyH {
		// Match the profile editor. A disclosure arrow or switch may occupy
		// the entire right edge of the last visible row.
		surface.Put(surface.Bounds.W-widget.DialogPadding-1, footerY-1, theme.Render(rows.Icons.Glyph(widget.IconScrollBoth), theme.Muted, theme.ModalBackground, false))
	}
	return hits, offscreen
}
