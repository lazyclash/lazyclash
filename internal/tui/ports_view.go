package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) portsDocument(width int) (wizardDocument, []wizardButton, string) {
	p := &m.ports
	if p.kind == "tun" {
		return m.networkTUNDocument(width)
	}
	d := wizardDocument{icons: m.icons(), pointer: m.ports.pointerFocus, locale: m.locale, width: width, hover: m.hover, plain: m.buttonPlain(), busy: m.busy}
	if p.startConflict != nil {
		buttons := m.startPortDocument(&d)
		return d, buttons, ""
	}
	if p.kind == "bypass" {
		if p.step == "result" {
			buttons := m.bypassResult(&d)
			return d, buttons, ""
		}
		buttons := m.bypassDocument(&d)
		return d, buttons, ""
	}
	if p.kind == "system" {
		buttons := m.systemProxyDocument(&d)
		return d, buttons, ""
	}
	buttons := []wizardButton{{"ports.cancel", m.tr("ports.cancel")}}
	if p.kind == "copyProxy" {
		m.proxyCopyAccounts(&d)
		return d, buttons, ""
	}
	subtitle := m.tr("ports.edit")
	switch p.step {
	case "loading":
		subtitle = m.tr("ports.loading")
		d.line(m.spinner.View() + m.tr("ports.loading_current"))
	case "preparing":
		subtitle = m.tr("ports.checking")
		d.label(m.tr("ports.checking_title"))
		d.line(m.spinner.View() + m.tr("ports.checking_detail"))
	case "edit":
		if p.core != nil {
			m.renderCoreEditor(&d)
		} else if p.accessEditor() {
			if p.kind == "proxy" {
				_, reviewable := m.proxyPortProposal()
				d.disabled = func(id string) bool { return id == "ports.save" && !reviewable }
			}
			m.accessEdit(&d)
			if p.kind == "rules" {
				buttons = append(buttons, wizardButton{"ports.rulesReset", m.tr("access.rulesReset")})
			}
		} else {
			m.terminalConfigFields(&d)
			subtitle = ""
			d.disabled = func(id string) bool {
				return id == "ports.save" && !p.terminal.changed(p.current.MixedPort)
			}
		}
		buttons = append(buttons, wizardButton{"ports.save", m.portsSaveLabel()})
	case "review":
		subtitle = m.tr("ports.confirmSave")
		for _, key := range p.saveWarnings {
			d.line(theme.Render(m.tr(key), theme.Warning, modalBackground, false))
		}
		if p.core == nil && !p.plan.Active {
			d.line(m.tr("ports.stopped_boundary"))
		}
		d.space()
		if slices.Contains(p.saveWarnings, "ports.openLAN") {
			m.reviewLANExposure(&d)
			d.space()
		}
		d.label(m.tr("ports.reviewed"))
		if p.core != nil {
			m.reviewCoreEditor(&d)
		} else if p.accessEditor() {
			m.accessReview(&d)
		} else if p.kind == "terminal" {
			m.terminalReview(&d)
		}
		buttons = []wizardButton{{"ports.back", m.tr("ports.back_edit")}, {"ports.apply", m.tr(p.applyLabel())}}
	case "applying":
		subtitle = m.tr("ports.applying")
		d.label(m.tr("ports.applying_title"))
		if p.cancelling {
			d.line(theme.Render(m.tr("ports.restoring"), theme.Warning, modalBackground, false))
		} else {
			d.line(m.spinner.View() + m.tr("ports.updating"))
		}
		d.line(m.tr("ports.cancel_boundary"))
	case "stale":
		subtitle = m.tr("ports.unavailable")
		buttons = []wizardButton{{"ports.done", m.tr("ports.done")}}
		d.line(m.tr("diagnostic.settings.coreEditChanged"))
	case "result":
		subtitle = m.tr("ports.result")
		buttons = []wizardButton{{"ports.done", m.tr("ports.done")}}
		if p.applied && p.core != nil {
			d.line(theme.Render(m.tr("settings.coreSaved", m.tr(p.kind)), theme.Success, modalBackground, false))
		} else if p.applied {
			d.line(theme.Render(m.tr("ports.applied"), theme.Success, modalBackground, false))
			switch {
			case p.result.Restarted:
				d.line(m.tr("ports.restarted"))
			case p.result.HotApplied:
				d.line(m.tr("ports.hot_applied"))
			case p.kind == "terminal" && p.terminal.originalDefault != p.terminal.defaultEnabled:
				d.networkValue(m.tr("network.terminalConfig.default"), m.terminalDefaultLabel(p.terminal.defaultEnabled))
			case p.kind == "control" && p.result.Changed && p.result.Settings.ExternalControlPaused:
				d.line(m.tr("access.pausedChanges"))
			case p.result.Changed:
				d.line(m.tr("ports.stopped"))
			default:
				d.line(m.tr("ports.unchanged"))
			}
		} else {
			d.line(theme.Render(m.tr("ports.incomplete"), theme.Error, modalBackground, false))
			d.line(m.tr("ports.retry_boundary"))
			buttons = append(buttons, wizardButton{"ports.retry", m.tr("ports.retry")})
		}
		if p.refreshError != "" {
			d.line(theme.Render(p.refreshError, theme.Warning, modalBackground, false))
		}
	case "load-error":
		subtitle = m.tr("ports.unavailable")
		d.line(m.tr("ports.settings_unavailable"))
		buttons = append(buttons, wizardButton{"ports.retry", m.tr("ports.retry")})
	}
	if p.cancelling && p.step != "applying" {
		d.line(theme.Render(m.tr("ports.cancelling"), theme.Warning, modalBackground, false))
	}
	return d, buttons, subtitle
}

func (m *Model) renderPorts(base string) (string, []layout.Region) {
	if m.ports.copyTarget != nil && !m.ports.copyTarget.current(m, m.ports.parent) {
		m.ports = *m.ports.parent
	}
	p := &m.ports
	if p.hasPendingDraft() {
		p.invalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale)
	}
	p.resetBounds()
	w, h := m.width, m.modalHeight()
	modal := p.kind != "" || m.canFloatDocument()
	if p.kind != "" {
		w, h = p.dialogWidth(w, networkview.ActivationCommand(m.snapshot.TerminalProxy), m.icons()), m.height-2
	} else if modal {
		w, h = min(78, w-12), h-4
	}
	if w < 20 || h < 10 {
		p.suspendLayout()
		label := m.resizeDialogMessage()
		if m.busy {
			label = m.tr("ports.loading_message")
			if p.cancelling {
				label = m.tr("model.canceling")
			}
		}
		if p.kind == "" {
			return m.renderModalNotice(label)
		}
		label = layout.Crop(label, max(1, m.width-2))
		surface := m.newModalSurface(ansi.StringWidth(label), 1)
		surface.Put(0, 0, label)
		return surface.Render(base), nil
	}
	inset := p.dialogInset(w)
	inner := w - 2*inset
	doc, buttons, subtitle := m.portsDocument(inner)
	if !m.busy && p.reconcileNetworkFocus(doc, buttons) {
		doc, buttons, subtitle = m.portsDocument(inner)
	}
	doc.busy = m.busy
	dialog := p.layoutDialog(doc, buttons, h, modal)
	surface := m.newModalSurface(w, dialog.height)
	hits, offscreen := m.drawPortsDialog(surface, dialog, inset, subtitle)
	if offscreen.Tooltip.Owner != "" {
		m.tooltip.offscreen = offscreen
	}
	return surface.Render(base), hits
}

func (p *portsState) resetBounds() {
	p.access.bindMenu.bounds, p.bodyBounds = layout.Region{}, layout.Region{}
}

func (p *portsState) suspendLayout() {
	p.controls = nil
	if p.step == "review" && p.focus == "ports.apply" {
		p.focus = "ports.back"
	}
}

func (p *portsState) accessLayout() bool {
	return p.accessEditor() || p.kind == "copyProxy" || p.core != nil
}

func (p *portsState) proxySettings() bool {
	return p.kind == "bypass" || p.kind == "terminal" || p.kind == "system" || p.kind == "tun"
}

func (p *portsState) dialogWidth(w int, activation string, icons components.Icons) int {
	// Network dialogs span the dashboard but always leave a visible gutter.
	preferred := min(66, max(34, w*3/5))
	switch {
	case p.kind == "lan" && p.step == "edit":
		preferred = p.bindDialogWidth(icons)
	case p.kind == "auth" || p.kind == "control":
		preferred = 90
	case p.kind == "copyProxy":
		preferred = 48
	case p.kind == "proxy" || p.kind == "rules" || p.core != nil:
		preferred = 66
	case p.accessLayout():
		preferred = 78
	case p.proxySettings():
		preferred = max(74, min(82, w-20))
		if p.kind == "terminal" && p.step == "edit" && activation != "" {
			preferred = max(preferred, min(80, ansi.StringWidth(layout.Clean(activation))+2*components.DialogInset))
		}
	}
	return min(preferred, max(0, w-4))
}

func (p *portsState) dialogInset(width int) int {
	if p.proxySettings() && width >= 82 {
		return components.DialogInset + 1
	}
	if width < 34 {
		return 1
	}
	if (p.kind == "proxy" || p.proxySettings()) && width < 54 {
		return components.DialogPadding
	}
	return components.DialogInset
}

// The body is the entire document for keyboard traversal. Pointer regions
// are clipped separately after scrolling, keeping nested controls first.
func (p *portsState) collectControls(doc wizardDocument, buttons []wizardButton) {
	if len(buttons) == 1 && p.kind == "tun" {
		p.focus = buttons[0].ID
	}
	p.controls = nil
	keyboardTargets := doc.targets
	if (p.kind == "lan" || p.kind == "terminal") && p.step == "edit" {
		// The input frame follows its nested clear and picker targets for mouse
		// hit testing. Keyboard traversal follows their positions on screen.
		keyboardTargets = slices.Clone(doc.targets)
		slices.SortStableFunc(keyboardTargets, func(a, b layout.Region) int {
			if a.Y != b.Y {
				return a.Y - b.Y
			}
			return a.X - b.X
		})
	}
	for _, hit := range keyboardTargets {
		if p.kind == dnsOverrideID && !p.dnsTabStop(hit.ID, doc.locale) {
			continue
		}
		if !hit.TooltipOnly() && !strings.HasPrefix(hit.ID, bindOptionPrefix) {
			p.controls = append(p.controls, hit.ID)
		}
	}
}

func (p *portsState) footer(doc wizardDocument, buttons []wizardButton) layout.Block {
	inner := doc.width
	var actions []components.FooterButton
	for _, button := range buttons {
		blocked := doc.busy && button.ID != "ports.cancel" || p.cancelling && button.ID == "ports.cancel" || doc.disabled != nil && doc.disabled(button.ID)
		primary := button.ID == "bypass.refresh" || button.ID == "ports.start" || p.kind == "system" && button.ID != "ports.cancel" || button.ID == "ports.save" || button.ID == "ports.apply" || button.ID == "ports.retry" || button.ID == "ports.done" && p.applied
		kind := components.ButtonSecondary
		if button.ID == "ports.apply" {
			kind = components.ButtonDangerConfirm
		} else if primary {
			kind = components.ButtonPrimary
		} else if button.ID == "ports.rulesReset" {
			kind = components.ButtonText
		}
		actions = append(actions, components.ModalFooterButton(button.ID, button.Label, components.ButtonOptions{Kind: kind,
			Compact: p.kind == "rules" && inner < 40,
			Focused: doc.pointer.Keyboard(p.focus) == button.ID, Hovered: doc.hover == button.ID,
			Disabled: blocked && !doc.busy, Busy: blocked && doc.busy, Plain: doc.plain}))
	}
	footer := components.FooterButtons(inner, actions...)
	for _, hit := range footer.Targets {
		p.controls = append(p.controls, hit.ID)
	}
	return footer
}

type portsDialog struct {
	doc                                   wizardDocument
	footer                                layout.Block
	errors                                []string
	height, bodyY, bodyH, errorY, footerY int
}

func (p *portsState) layoutDialog(doc wizardDocument, buttons []wizardButton, h int, modal bool) portsDialog {
	p.collectControls(doc, buttons)
	footer := p.footer(doc, buttons)
	inner, access := doc.width, p.accessLayout()
	bodyY := 5
	if access || p.proxySettings() {
		bodyY = 3
		if h >= 24 || p.proxySettings() && h >= 18 {
			bodyY = 4
		}
	} else if p.startConflict != nil {
		bodyY = 3
	} else if h < 30 {
		bodyY = 2
	}
	var errors []string
	if p.err != "" {
		errors = strings.Split(layout.Wrap(p.err, inner), "\n")
	}
	if modal {
		// A short account picker has no blank line below the header divider.
		fixed := bodyY + len(errors) + len(footer.Lines) + 2
		doc.spaceControlRows(h-fixed-len(doc.lines), p.kind == "copyProxy" && bodyY == 3)
		if p.proxySettings() && len(doc.lines) > 0 && fixed+len(doc.lines) < h && doc.lines[len(doc.lines)-1] != "" {
			doc.space()
		}
		h = min(h, fixed+len(doc.lines))
	}
	footerY := h - len(footer.Lines) - 1
	// Validation stays next to the fixed actions instead of disappearing below
	// the editor. Keep at least a complete field in the scrolling body; unusually
	// long diagnostics also remain available in full at the end of that body.
	errorHeight := min(len(errors), max(1, (footerY-bodyY-1)/2))
	if len(errors) > errorHeight {
		doc.space()
		doc.line(theme.Render(p.err, theme.Error, modalBackground, false))
		errors = append([]string(nil), errors[:errorHeight]...)
		errors[len(errors)-1] = layout.Crop(errors[len(errors)-1], max(1, inner-2)) + " …"
	}
	errorY := footerY - 1 - errorHeight
	bodyH := max(1, errorY-bodyY)
	p.setViewport(doc, bodyH)
	return portsDialog{
		doc: doc, footer: footer, errors: errors, height: h,
		bodyY: bodyY, bodyH: bodyH, errorY: errorY, footerY: footerY,
	}
}

func (p *portsState) setViewport(doc wizardDocument, bodyH int) {
	p.viewport.SetWidth(doc.width)
	p.viewport.SetHeight(bodyH)
	p.viewport.SetContentLines(doc.lines)
	if p.reveal {
		for _, hit := range doc.targets {
			if hit.ID == strings.TrimSuffix(p.focus, ".clear") {
				// The focus marker and copy icon identify a wrapped account
				// on its first line, even if the name exceeds the viewport.
				if p.kind == "copyProxy" && hit.H > bodyH {
					p.viewport.SetYOffset(hit.Y)
					break
				}
				// Keep the field and any wrapped feedback visible together.
				top, bottom := max(0, hit.Y-1), hit.Y+hit.H
				bottom = max(bottom, min(doc.focusedRowEnd, hit.Y+bodyH))
				if hit.ID == bindAddressID && p.access.bindMenu.open {
					// On very short screens prioritize the whole highlighted option.
					bottom = max(bottom, doc.focusedRowEnd)
				}
				if top < p.viewport.YOffset() {
					p.viewport.SetYOffset(top)
				}
				if bottom > p.viewport.YOffset()+bodyH {
					p.viewport.SetYOffset(bottom - bodyH)
				}
			}
		}
		p.reveal = false
	}
	p.viewport.SetYOffset(p.viewport.YOffset())
}

func (m *Model) drawPortsDialog(surface components.Surface, dialog portsDialog, inset int, subtitle string) ([]layout.Region, layout.Region) {
	p := &m.ports
	doc, footer, errors := dialog.doc, dialog.footer, dialog.errors
	bodyY, bodyH, errorY, footerY := dialog.bodyY, dialog.bodyH, dialog.errorY, dialog.footerY
	inner, access := doc.width, p.accessLayout()
	var offscreen layout.Region
	title := "ports.title"
	if p.startConflict != nil {
		title = "ports.startConflict.title"
	} else if p.core != nil {
		title = p.kind
		if p.step == "review" && p.kind == keepAliveID {
			title = "settings.keepAliveRestartTitle"
		}
	} else if access {
		title = "access." + p.kind + "Title"
	} else if p.kind == "tun" {
		title = m.navigationOptions().networkView().TUNSettingsTitleKey()
	} else if p.kind != "" {
		title = "network." + p.kind + "Config.title"
	}
	if access || p.proxySettings() {
		if access && p.step == "edit" {
			subtitle = ""
		}
		accessHeader(surface, doc.tr(title), subtitle, inset)
	} else {
		heading := doc.tr(title)
		surface.Put(inset, 1, layout.Crop(heading, inner))
		if bodyY == 5 {
			surface.Put(inset, 2, theme.Render(subtitle, theme.Muted, modalBackground, false))
			surface.Divider(3)
		}
	}
	var hits []layout.Region
	bounds := layout.Region{X: inset, Y: bodyY, W: inner, H: bodyH}
	lines := strings.Split(p.viewport.View(), "\n")
	m.putModalBody(surface, bounds, lines[:min(bodyH, len(lines))], doc.targets, p.pointerFocus.Keyboard(p.focus), p.viewport.YOffset())
	body := surface.Screen(bounds)
	p.bodyBounds = body
	screenBodyHit := func(hit layout.Region) (layout.Region, bool) {
		hit.X += body.X
		hit.Y += body.Y - p.viewport.YOffset()
		if clipped, ok := layout.Clip(hit, body.X, body.Y, body.W, body.H); ok {
			return clipped, true
		}
		return layout.Region{}, false
	}
	p.access.bindMenu.bounds, _ = screenBodyHit(doc.optionList)
	for _, hit := range doc.targets {
		if clipped, ok := screenBodyHit(hit); ok {
			hits = append(hits, clipped)
		} else if hit.Tooltip.Owner != "" && hit.Tooltip.Owner == p.focus {
			offscreen = hit
		}
	}
	for i, line := range errors {
		surface.Put(inset, errorY+i, theme.Render(layout.Pad(line, inner), theme.Error, modalBackground, false))
	}
	surface.Divider(footerY - 1)
	hits = append(hits, surface.PutBlock(inset, footerY, footer)...)
	if len(doc.lines) > bodyH {
		// Match the profile editor. A disclosure arrow or switch may occupy
		// the entire right edge of the last visible row.
		surface.Put(surface.Bounds.W-components.DialogPadding-1, footerY-1, theme.Render(m.icons().Glyph(components.IconScrollBoth), theme.Muted, modalBackground, false))
	}
	return hits, offscreen
}
