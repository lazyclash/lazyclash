package tui

import (
	"slices"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) networkLoadingMessage() string {
	if m.network.Kind == "tun" {
		return m.tr("network.tunConfig.loading")
	}
	return m.tr("ports.loading_current")
}

func (m *Model) networkDocument(width int) (modal.Document, []modal.Action, string) {
	p := &m.network
	if p.Kind == "tun" {
		return m.networkTUNDocument(width)
	}
	d := modal.Document{Decorations: m.decorations, Icons: m.icons(), Pointer: m.network.PointerFocus, Locale: m.locale, Width: width, Hover: m.hover, Plain: m.lowColor(), Busy: m.busy}
	if p.Kind == network.DNSQueryID {
		actions := m.networkEditor().DNSQueryFields(&d)
		return d, actions, ""
	}
	if p.StartConflict != nil {
		buttons := m.startPortDocument(&d)
		return d, buttons, ""
	}
	if p.Kind == "bypass" {
		if p.Step == "result" {
			buttons := m.bypassResult(&d)
			return d, buttons, ""
		}
		buttons := m.bypassDocument(&d)
		return d, buttons, ""
	}
	if p.Kind == "terminal" {
		buttons := m.terminalDocument(&d)
		return d, buttons, ""
	}
	if p.Kind == "system" {
		buttons := m.systemProxyDocument(&d)
		return d, buttons, ""
	}
	buttons := []modal.Action{{ID: "ports.cancel", Label: m.tr("ports.cancel")}}
	if p.Kind == "copyProxy" {
		m.proxyCopyAccounts(&d)
		return d, buttons, ""
	}
	subtitle := m.tr("ports.edit")
	switch p.Step {
	case "loading":
		subtitle = m.tr("ports.loading")
		d.Working(m.spinner.View(), m.networkLoadingMessage())
	case "preparing":
		subtitle = m.tr("ports.checking")
		d.Label(m.tr("ports.checking_title"))
		d.Working(m.spinner.View(), m.progressLabel(m.tr("ports.checking_detail")))
	case "edit":
		if p.Core != nil {
			m.networkEditor().CoreFields(&d)
			if actions := m.networkEditor().DNSActions(); actions != nil {
				return d, actions, ""
			}
			if p.Kind == network.DNSOverrideID {
				buttons = append(buttons, modal.Action{ID: network.DNSQueryID, Label: m.tr(network.DNSQueryID)})
			}
		} else if p.EditingAccess() {
			if p.Kind == "proxy" {
				_, reviewable := m.networkEditor().PortProposal()
				d.Disabled = func(id string) bool { return id == "ports.save" && !reviewable }
			}
			m.networkEditor().AccessFields(&d)
			if p.Kind == "rules" {
				buttons = append(buttons, modal.Action{ID: "ports.rulesReset", Label: m.tr("access.rulesReset")})
			}
		}
		buttons = append(buttons, modal.Action{ID: "ports.save", Label: m.tr("profile_settings.save")})
	case "review":
		subtitle = m.tr("ports.confirmSave")
		for _, key := range p.SaveWarnings {
			d.Line(theme.Render(m.tr(key), theme.Warning, modalBackground, false))
		}
		if p.Core == nil && !p.Plan.Active {
			d.Line(m.tr("ports.stopped_boundary"))
		}
		d.Blank()
		if slices.Contains(p.SaveWarnings, "ports.openLAN") {
			m.networkEditor().ReviewLANExposure(&d)
			d.Blank()
		}
		d.Label(m.tr("ports.reviewed"))
		if p.Core != nil {
			m.networkEditor().CoreReview(&d)
		} else if p.EditingAccess() {
			m.networkEditor().AccessReview(&d)
		}
		buttons = []modal.Action{{ID: "ports.back", Label: m.tr("ports.back_edit")}, {ID: "ports.apply", Label: m.tr(p.ApplyLabelKey())}}
	case "applying":
		subtitle = m.tr("ports.applying")
		d.Label(m.tr("ports.applying_title"))
		if p.Cancelling {
			d.Line(theme.Render(m.tr("ports.restoring"), theme.Warning, modalBackground, false))
		} else {
			d.Working(m.spinner.View(), m.progressLabel(m.tr("ports.updating")))
		}
		d.Line(m.tr("ports.cancel_boundary"))
	case "stale":
		subtitle = m.tr("ports.unavailable")
		buttons = []modal.Action{{ID: "ports.done", Label: m.tr("ports.done")}}
		d.Line(m.tr("diagnostic.settings.coreEditChanged"))
	case "result":
		subtitle = m.tr("ports.result")
		buttons = []modal.Action{{ID: "ports.done", Label: m.tr("ports.done")}}
		if p.Applied && p.Core != nil {
			d.Line(theme.Render(m.tr("settings.coreSaved", m.tr(p.Kind)), theme.Success, modalBackground, false))
		} else if p.Applied {
			d.Line(theme.Render(m.tr("ports.applied"), theme.Success, modalBackground, false))
			switch {
			case p.Result.Restarted:
				d.Line(m.tr("ports.restarted"))
			case p.Result.HotApplied:
				d.Line(m.tr("ports.hot_applied"))
			case p.Kind == "control" && p.Result.Changed && p.Result.Settings.ExternalControlPaused:
				d.Line(m.tr("access.pausedChanges"))
			case p.Result.Changed:
				d.Line(m.tr("ports.stopped"))
			default:
				d.Line(m.tr("ports.unchanged"))
			}
		} else {
			d.Line(theme.Render(m.tr("ports.incomplete"), theme.Error, modalBackground, false))
			d.Line(m.tr("ports.retry_boundary"))
			buttons = append(buttons, modal.Action{ID: "ports.retry", Label: m.tr("ports.retry")})
		}
		if p.RefreshError != "" {
			d.Line(theme.Render(p.RefreshError, theme.Warning, modalBackground, false))
		}
	case "load-error":
		subtitle = m.tr("ports.unavailable")
		d.Line(m.tr("ports.settings_unavailable"))
		buttons = append(buttons, modal.Action{ID: "ports.retry", Label: m.tr("ports.retry")})
	}
	if p.Cancelling && p.Step != "applying" {
		d.Line(theme.Render(m.tr("ports.cancelling"), theme.Warning, modalBackground, false))
	}
	return d, buttons, subtitle
}

func (m *Model) renderNetwork(base string) (string, []layout.Region) {
	if m.network.Opening() {
		return base, nil
	}
	if m.network.CopyTarget != nil && !m.currentCopyTarget(m.network.CopyTarget, m.network.Parent) {
		m.network = *m.network.Parent
	}
	p := &m.network
	if p.Kind == network.DNSQueryID && p.Parent != nil && p.Parent.HasPendingDraft() {
		p.Parent.InvalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale)
	}
	if p.HasPendingDraft() {
		p.InvalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale)
	}
	p.ResetBounds()
	if p.Kind == "terminal" && p.Step == "remove" {
		return m.renderTerminalRemoval(base)
	}
	w, h := m.width, m.modalHeight()
	floating := p.Kind != "" || m.canFloatDocument()
	if p.Kind != "" {
		w, h = p.DialogWidth(w, m.icons()), m.height-2
	} else if floating {
		w, h = min(78, w-12), h-4
	}
	if w < 20 || h < 10 {
		p.SuspendLayout()
		label := m.resizeDialogMessage()
		if m.busy {
			label = m.networkLoadingMessage()
			if p.Cancelling {
				label = m.tr("model.canceling")
			}
		}
		if p.Kind == "" {
			return m.renderModalNotice(label)
		}
		label = layout.Crop(label, max(1, m.width-2))
		surface := m.newModalSurface(ansi.StringWidth(label), 1)
		surface.Put(0, 0, label)
		return surface.Render(base), nil
	}
	inset := p.DialogInset(w)
	inner := w - 2*inset
	doc, buttons, subtitle := m.networkDocument(inner)
	if !m.busy && p.ReconcileFocus(doc, buttons) {
		doc, buttons, subtitle = m.networkDocument(inner)
	}
	doc.Busy = m.busy
	dialog := p.LayoutDialog(doc, buttons, h, floating)
	surface := m.newModalSurface(w, dialog.Height)
	hits, offscreen := p.DrawDialog(surface, dialog, inset, subtitle, m.modalRows(), m.navigationOptions().networkView().TUNSettingsTitleKey())
	if offscreen.Tooltip.Owner != "" {
		m.tooltip.offscreen = offscreen
	}
	return surface.Render(base), hits
}

func (m *Model) networkEditor() network.Editor {
	return network.Editor{
		DNSInterfaces: app.DNSInterfaces,
		NewYAML: func(text string) network.DNSYAMLEditor {
			editor := document.NewEditor(text)
			return &editor
		},
		Panel: &m.network, Rows: m.modalRows(), Locale: m.locale, HideScrollbars: m.hideScrollbars,
		Height: m.height, Shape: m.controlShape(), TUN: m.snapshot.TUN, Busy: m.busy,
	}
}
