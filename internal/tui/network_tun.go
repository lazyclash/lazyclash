package tui

import (
	"context"
	"errors"
	"io/fs"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type tunSettingsBackend interface {
	GetTUNSettings(context.Context) (app.TUNEditor, error)
	SaveTUNSettings(context.Context, string, mihomo.TUNSettings) error
}

func (m *Model) canConfigureTUN() bool { return m.navigationOptions().networkView().CanEditTUN() }

func (m *Model) networkTUNDocument(width int) (modal.Document, []modal.Action, string) {
	p, s := &m.network, m.snapshot
	d := modal.Document{Decorations: m.decorations, Icons: m.icons(), Pointer: p.PointerFocus, Locale: m.locale, Width: width, Hover: m.hover, Plain: m.lowColor(), Busy: m.busy}
	view := m.navigationOptions().networkView()
	subtitle := m.tr("network.tunConfig.scope")
	closeOnly := []modal.Action{{ID: "ports.cancel", Label: m.tr("profiles.close")}}
	if ansi.StringWidth(m.tr(view.TUNSettingsTitleKey()))+2+ansi.StringWidth(subtitle) > width {
		d.Hint(subtitle)
		subtitle = ""
	}
	if !s.Capabilities.TUN.Supported {
		d.Line(m.tr("network.tunConfig.userHelp"))
		return d, closeOnly, subtitle
	}
	if issue := view.TUNIssue(); issue != "" {
		d.Line(theme.Render(issue, theme.Warning, modalBackground, false))
		return d, closeOnly, subtitle
	}
	if p.Step == "review" {
		m.networkEditor().TUNReview(&d)
		d.Blank()
		d.Line(m.tunImpact(s.Service.Active))
		m.networkEditor().TUNWarnings(&d)
		return d, []modal.Action{{ID: "ports.back", Label: m.tr("ports.back_edit")}, {ID: "ports.apply", Label: m.tr("profile_settings.save")}}, subtitle
	}
	actual := "dashboard.status.unknown"
	switch {
	case s.TUNNetworkError:
		actual = "tun.network_error"
	case s.TUNOccupied:
		actual = "tun.occupied"
	case s.Service.Active && s.TUNActual != nil && *s.TUNActual:
		actual = "tun.running"
	case s.Service.Active && s.TUN && s.TUNActual != nil:
		actual = "tun.notApplied"
	case s.Service.Active && s.TUNActual != nil:
		actual = "tun.stopped"
	case !s.Service.Active && (s.Service.State == "inactive" || s.Service.State == "failed"):
		actual = "dashboard.status.stopped"
	}
	d.Value(m.tr("network.tunConfig.runtime"), m.tr(actual))
	auth := "tun.needs_grant"
	if s.Capabilities.TUNAuthorized {
		auth = "tun.granted"
	} else if s.Capabilities.TUNNeedsRepair {
		auth = "tun.repair"
	}
	d.Value(m.tr("tun.authorization"), m.tr(auth))
	policy := "dashboard.control.off"
	if s.TUN {
		policy = "dashboard.control.on"
	}
	d.Value(m.tr("network.tunConfig.policy"), m.tr(policy))
	if o := s.TUNOwner; o != nil {
		if s.TUNOccupied {
			d.Value(m.tr("tun.owner"), layout.Clean(o.Account()))
		}
		if o.Device != "" {
			d.Value(m.tr("tun.active_device"), layout.Clean(o.Device)+" · #"+strconv.Itoa(o.Index))
		}
	}
	if view.TUNRoutingUnknown() && errors.Is(s.TUNDiagnostic, fs.ErrPermission) {
		d.Line(theme.Render(m.tr("network.tunConfig.routeDenied"), theme.Warning, modalBackground, false))
	} else if s.TUNError != "" {
		d.Line(theme.Render(layout.Clean(m.locale.Diagnostic(s.TUNError, s.TUNDiagnostic)), theme.Warning, modalBackground, false))
	} else if s.Service.Active && s.TUNActual != nil && *s.TUNActual != s.TUN {
		d.Line(theme.Render(m.tr("diagnostic.snapshot.tunMismatch"), theme.Warning, modalBackground, false))
	}
	if p.Step == "loading" {
		d.Working(m.spinner.View(), m.tr("ports.loading_current"))
		return d, closeOnly, subtitle
	}
	rows := m.modalRows()
	repair := s.Capabilities.TUNNeedsRepair
	inactive := s.Service.Active && s.TUNActual != nil && !*s.TUNActual
	if !s.TUNOccupied && !s.TUNNetworkError {
		if repair {
			rows.Choice(&d, "tun.reauthorize", m.tr("tun.reauthorize"), p.Focus, "", "")
		} else if s.TUN && inactive && p.Step != "load-error" {
			rows.Choice(&d, "tun.retry", m.tr("tun.retry"), p.Focus, "", "")
		}
	}
	if s.TUN && (inactive || repair) {
		rows.Choice(&d, "tun.clear", m.tr("tun.clear"), p.Focus, "", "")
	}
	if p.Step == "load-error" {
		if repair || s.Capabilities.TUNAuthorized {
			rows.Choice(&d, "tun.revoke", m.tr("tun.revoke"), p.Focus, "", "")
		}
		return d, append(closeOnly, modal.Action{ID: "ports.retry", Label: m.tr("ports.retry")}), subtitle
	}
	editor := m.networkEditor()
	if p.TUN.Generation != "" {
		family := m.tr("tun.auto")
		if s.Service.Active && s.TUNActual != nil && *s.TUNActual {
			family = m.tr("network.tunConfig.dualStack")
			if s.TUNIPv4Only {
				family = m.tr("network.tunConfig.ipv4Only")
			}
		}
		editor.TUNFields(&d, family, &m.menu)
		d.Blank()
		editor.TUNWarnings(&d)
	}
	d.Hint(m.tunImpact(s.Service.Active))
	buttons := []modal.Action{{ID: "ports.cancel", Label: m.tr("ports.cancel")}}
	if s.Capabilities.TUNAuthorized || s.Capabilities.TUNNeedsRepair {
		buttons = append(buttons, modal.Action{ID: "tun.revoke", Label: m.tr("tun.revoke")})
	}
	if p.TUN.Generation != "" {
		d.Disabled = func(id string) bool { return id == "ports.save" && !p.Changed() }
		buttons = append(buttons, modal.Action{ID: "tun.reset", Label: m.tr("tun.settings.reset")},
			modal.Action{ID: "ports.save", Label: m.tr("profile_settings.save")})
	}
	return d, buttons, subtitle
}

func (m *Model) tunImpact(running bool) string {
	if running {
		return m.tr("network.tunConfig.live")
	}
	return m.tr("network.tunConfig.nextStart")
}

type rejectedTUNSettings struct {
	editor network.Model
	review app.TUNReview
}

// A failed write can still have published a generation. Only return to an
// unchanged editor when the follow-up snapshot confirms the original target.
func (m *Model) restoreRejectedTUNSettings(v resultMsg) {
	save := v.failedTUN
	if v.actionSucceeded || v.err == nil || diag.RequiresAttention(v.err) || errors.Is(v.err, context.Canceled) ||
		!v.hasSnapshot || v.snapshotErr != nil || m.listsStale() || !m.snapshot.Installed ||
		m.snapshot.TUNReview() != save.review || !m.canConfigureTUN() {
		return
	}
	// A running core needs a verified listener and route observation. A
	// known policy mismatch can still be the reason for editing the settings.
	if m.snapshot.Service.Active && m.snapshot.TUNActual == nil {
		return
	}
	if m.quitting || m.page != m.notification.operation.Page || m.focus != save.editor.ReturnFocus || m.inputLayer() != layerPage {
		return
	}
	m.network = save.editor
	m.network.ResumeEditing()
	m.network.Problem = m.failure
	// The editor now shows the failure. Retire its global progress card.
	n := &m.notification
	if i := n.Index(n.operation.ID, ""); i >= 0 {
		m.dismissNotificationID(n.Items[i].ID)
	}
}

// Only a pending edit needs a return path from the policy confirmation.
func (m *Model) suspendTUNEditor() *network.Model {
	var draft *network.Model
	if m.network.Changed() {
		editor := m.network
		draft = &editor
	}
	m.closeNetwork()
	return draft
}

func (m *Model) networkTUNActivate(id string) tea.Cmd {
	p := &m.network
	if !p.Open || p.Kind != "tun" || m.busy || m.quitting || !m.canConfigureTUN() {
		return nil
	}
	s := m.snapshot
	draft := &p.TUN
	if id == "tun.revoke" {
		if !s.Capabilities.TUNAuthorized && !s.Capabilities.TUNNeedsRepair {
			return nil
		}
		change := m.newTUNConfirmation(false)
		change.revoke = true
		change.draft = m.suspendTUNEditor()
		m.form, m.tunFocus, m.tunConfirm = "tun-confirm", "tun.cancel", change
		m.input.Blur()
		return nil
	}
	if id == "tun.reauthorize" && !s.Capabilities.TUNNeedsRepair {
		return nil
	}
	if id == "tun.retry" || id == "tun.clear" || id == "tun.reauthorize" {
		draft := m.suspendTUNEditor()
		cmd := m.tunAction(id != "tun.clear")
		if m.form == "tun-confirm" {
			m.tunConfirm.draft = draft
		}
		return cmd
	}
	if draft.Generation == "" || draft.Generation != s.Generation {
		p.Problem = m.tr("diagnostic.settings.editChanged")
		return nil
	}
	switch {
	case id == network.TUNDNSModeID:
		if anchor, ok := layout.Find(m.targets, id); ok && m.canChooseTUNDNSMode() && !m.menu.IsOpen() {
			m.hover, p.Focus, p.Reveal = "", id, true
			m.networkEditor().TUNDNSMode().Show(&m.menu, anchor)
		}
	case strings.HasPrefix(id, "tun."):
		return p.ActivateTUNField(id, m.animateSwitch)
	case id == "ports.save":
		m.networkEditor().ReviewTUN()
	case id == "ports.back":
		p.ResumeEditing()
	case id == "ports.apply" && p.Step == "review" && !draft.Settings.Equal(draft.Original):
		backend, ok := m.backend.(tunSettingsBackend)
		if !ok {
			return nil
		}
		save := &rejectedTUNSettings{editor: *p, review: s.TUNReview()}
		success := m.tr("tun.settings.saved")
		m.closeNetwork()
		return m.beginAction(m.tr("tun.applying"), func(ctx context.Context) resultMsg {
			draft := save.editor.TUN
			if err := backend.SaveTUNSettings(ctx, draft.Generation, draft.Settings); err != nil {
				return resultMsg{err: err, failedTUN: save}
			}
			return resultMsg{success: success}
		}, notificationOperation{Key: "tun-settings", Context: m.tr("network.tunConfig.title")})
	}
	return nil
}

func (m *Model) canChooseTUNDNSMode() bool {
	p := &m.network
	return p.Open && p.Kind == "tun" && p.Step == "edit" && !m.busy && !m.quitting && m.canConfigureTUN() &&
		p.TUN.Generation != "" && p.TUN.Generation == m.snapshot.Generation
}
