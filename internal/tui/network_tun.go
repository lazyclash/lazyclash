package tui

import (
	"context"
	"errors"
	"io/fs"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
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
	if ansi.StringWidth(m.tr(view.TUNSettingsTitleKey()))+2+ansi.StringWidth(subtitle) > p.HeaderWidth(d) {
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
		if s.Service.Active && s.TUNActual != nil && *s.TUNActual {
			d.Hint(m.tr("network.tunConfig.live"))
		} else if s.TUN && !s.Service.Active {
			d.Hint(m.tr("network.tunConfig.nextStart"))
		}
		return d, []modal.Action{{ID: "ports.back", Label: m.tr("ports.back_edit")}, {ID: "ports.apply", Label: m.tr("profile_settings.save")}}, subtitle
	}

	rows := m.modalRows()
	control := m.tunSettingsSwitch()
	tip := layout.Tooltip{Owner: network.TUNEnableID, Text: m.tr("tun.settings.enableHelp") + "\ntun.enable", HasConfigKey: true}
	network.AppendAccessFields(&d, 0, rows.Switch(network.TUNEnableID, m.tr("tun.enable"), width, control, d.Pointer.Keyboard(p.Focus), tip))
	m.tunPermissionRow(&d, control)
	m.tunRuntimeStatus(&d)

	if p.Step == "loading" {
		d.Working(m.spinner.View(), m.tr("network.tunConfig.loading"))
		return d, closeOnly, subtitle
	}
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
		return d, append(closeOnly, modal.Action{ID: "ports.retry", Label: m.tr("ports.retry")}), subtitle
	}
	buttons := []modal.Action{{ID: "ports.cancel", Label: m.tr("ports.cancel")}}
	if p.TUN.Generation != "" {
		m.networkEditor().TUNFields(&d, s.Version)
		d.Disabled = func(id string) bool { return id == "ports.save" && !p.Changed() }
		buttons = append(buttons, modal.Action{ID: "tun.reset", Label: m.tr("tun.settings.reset")},
			modal.Action{ID: "ports.save", Label: m.tr("profile_settings.save")})
	}
	return d, buttons, subtitle
}

// Keep the quick switch and the editor on the same availability rules.
// A mismatch needs an explicit recovery action, not an inverted observation.
func (m *Model) tunSettingsSwitch() widget.Switch {
	view := m.navigationOptions().networkView()
	control := view.TUNStatus().Toggle
	control.Disabled = control.Disabled || m.network.Step != "edit" || !view.CanEditTUN() || view.CanReviewTUN()
	return control
}

func (m *Model) tunPermissionRow(d *modal.Document, control widget.Switch) {
	c := m.snapshot.Capabilities
	id, state := "tun.grant", m.tr("tun.needs_grant")
	on, enabled := control.Intent()
	show := enabled && on && !m.snapshot.TUN
	if c.TUNAuthorized || c.TUNNeedsRepair {
		id, state, show = "tun.revoke", m.tr("tun.granted"), m.network.Step != "loading"
		if c.TUNNeedsRepair {
			state = m.tr("tun.repair")
		}
	}
	label := widget.InputLabel{
		Text: m.tr("tun.authorization"), Hover: d.Hover,
		Tooltip: layout.Tooltip{Owner: id, Text: m.tr("tun.settings.permissionHelp")},
	}
	columns := widget.NewFieldLayout(d.Width, ansi.StringWidth(state), d.Icons, label)
	caption := columns.Caption(label, theme.Muted, theme.ModalBackground, false, d.Decorations)
	var button string
	if show {
		button = widget.ButtonWithin(d.Width, m.tr(id), widget.ButtonOptions{
			Kind: widget.ButtonSecondary, Surface: theme.ModalBackground, Decorations: d.Decorations, Plain: d.Plain,
			Focused: d.Pointer.Keyboard(m.network.Focus) == id, Hovered: d.Hover == id,
		})
	}
	w := ansi.StringWidth(button)
	inline := w > 0 && ansi.StringWidth(state)+2+w <= columns.Width
	if inline {
		state += "  " + button
	}
	d.PreferGap()
	value := layout.Block{Lines: []string{layout.Pair("", state, columns.Width)}}
	network.AppendAccessFields(d, 0, columns.Place(caption, value, 0))
	if button == "" {
		return
	}
	if !inline {
		d.Lines = append(d.Lines, layout.Pair("", button, d.Width))
	}
	d.Targets = append(d.Targets, layout.Region{ID: id, X: d.Width - w, Y: len(d.Lines) - 1, W: w, H: 1})
}

func (m *Model) tunRuntimeStatus(d *modal.Document) {
	s := m.snapshot
	var actual string
	switch {
	case s.TUNNetworkError:
		actual = m.tr("tun.network_error")
	case s.TUNOccupied:
		actual = m.tr("tun.occupied")
	case s.Service.Active && s.TUNActual != nil && *s.TUNActual:
		family := "network.tunConfig.dualStack"
		if s.TUNIPv4Only {
			family = "network.tunConfig.ipv4Only"
		}
		actual = m.tr("tun.running") + " · " + m.tr(family)
	case s.Service.Active && s.TUNActual != nil:
		if s.TUN {
			actual = m.tr("tun.notApplied")
		}
	case !s.Service.Active && (s.Service.State == "inactive" || s.Service.State == "failed"):
		if s.TUN {
			actual = m.tr("tun.onNextStart")
		}
	default:
		actual = m.tr("dashboard.status.unknown")
	}
	if actual != "" {
		d.Value(m.tr("network.tunConfig.runtime"), actual)
	}
	if o := s.TUNOwner; o != nil {
		if s.TUNOccupied {
			d.Value(m.tr("tun.owner"), layout.Clean(o.Account()))
		}
		if o.Device != "" {
			d.Value(m.tr("tun.active_device"), layout.Clean(o.Device)+" · #"+strconv.Itoa(o.Index))
		}
	}
	if m.navigationOptions().networkView().TUNRoutingUnknown() && errors.Is(s.TUNDiagnostic, fs.ErrPermission) {
		d.Line(theme.Render(m.tr("network.tunConfig.routeDenied"), theme.Warning, modalBackground, false))
	} else if s.TUNError != "" {
		d.Line(theme.Render(layout.Clean(m.locale.Diagnostic(s.TUNError, s.TUNDiagnostic)), theme.Warning, modalBackground, false))
	} else if s.Service.Active && s.TUNActual != nil && *s.TUNActual != s.TUN {
		d.Line(theme.Render(m.tr("diagnostic.snapshot.tunMismatch"), theme.Warning, modalBackground, false))
	}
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

func (m *Model) networkTUNActivate(id string) tea.Cmd {
	p := &m.network
	if !p.Open || p.Kind != "tun" || m.busy || m.quitting || !m.canConfigureTUN() {
		return nil
	}
	s := m.snapshot
	draft := &p.TUN
	if id == network.TUNEnableID || id == "tun.grant" {
		on, ok := m.tunSettingsSwitch().Intent()
		// An old grant target must never toggle an already authorized instance.
		if !ok || id == "tun.grant" && (!on || s.TUN || s.Capabilities.TUNAuthorized) {
			return nil
		}
		return m.tunAction(on)
	}
	if id == "tun.revoke" {
		if !s.Capabilities.TUNAuthorized && !s.Capabilities.TUNNeedsRepair {
			return nil
		}
		change := m.newTUNConfirmation(false)
		change.revoke = true
		return m.confirmTUN(change)
	}
	if id == "tun.reauthorize" && !s.Capabilities.TUNNeedsRepair {
		return nil
	}
	if id == "tun.retry" || id == "tun.clear" || id == "tun.reauthorize" {
		return m.tunAction(id != "tun.clear")
	}
	if draft.Generation == "" || draft.Generation != s.Generation {
		p.Problem = m.tr("diagnostic.settings.editChanged")
		return nil
	}
	switch {
	case p.Step == "edit" && network.IsTUNField(id):
		return m.networkEditor().ActivateTUNField(id, m.animateSwitch)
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
