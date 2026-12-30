package tui

import (
	"context"
	"errors"
	"io/fs"
	"slices"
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
		d.Label(m.tr("tun.settings.review"))
		for _, key := range p.TUN.Changes() {
			text := m.tunFieldValue(key, p.TUN.Field(key))
			if p.TUN.Field(key).Source != mihomo.EditSourceSettings {
				text = m.tr("tun.settings.follow") + " · " + text
			}
			d.ReviewRow(m.tr("tun.field."+key), text)
		}
		d.Blank()
		d.Line(m.tunImpact(s.Service.Active))
		m.tunNetworkWarnings(&d)
		return d, []modal.Action{{ID: "ports.back", Label: m.tr("ports.back_edit")}, {ID: "ports.apply", Label: m.tr("profile_settings.save")}}, subtitle
	}
	if p.TUN.Editing != "" {
		buttons := m.tunFieldDocument(&d)
		return d, buttons, subtitle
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
	d.Value(m.tr("network.tunConfig.policy"), m.tunValue(strconv.FormatBool(s.TUN)))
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
	if p.TUN.Generation != "" {
		d.Blank()
		fields := mihomo.TUNSettingKeys()
		labelWidth := 0
		for _, key := range fields {
			labelWidth = max(labelWidth, ansi.StringWidth(m.tr("tun.field."+key)))
		}
		for _, key := range fields {
			if key == "auto-route" || key == "dns-mode" {
				d.Blank()
			}
			field := p.TUN.Field(key)
			source := m.tunFieldSource(field.Source)
			value := m.tunFieldValue(key, field)
			if key == "dns-hijack" || key == "route-exclude-address" {
				if field.Text != "" || field.Source != mihomo.EditSourceNative {
					count := 0
					if field.Text != "" {
						count = len(strings.Split(field.Text, ","))
					}
					value = m.tr("tun.settings.count", count)
				}
			}
			name := m.tr("tun.field." + key)
			space := width - 9 - ansi.StringWidth(source)
			col := max(ansi.StringWidth(name), min(labelWidth, space-8))
			room := max(8, space-col)
			label := layout.Pad(name, col+2) + layout.Pad(layout.Crop(value, room), room) + "  " + source
			if key == "auto-redirect" && !p.TUN.AutoRoute() {
				d.Line(theme.Render("  "+label, theme.Disabled, modalBackground, false))
			} else {
				rows.Choice(&d, "tun.field."+key, label, p.Focus, "", " ›")
			}
			if key == "mtu" {
				family := m.tr("tun.auto")
				if s.Service.Active && s.TUNActual != nil && *s.TUNActual {
					family = m.tr("network.tunConfig.dualStack")
					if s.TUNIPv4Only {
						family = m.tr("network.tunConfig.ipv4Only")
					}
				}
				d.Value(m.tr("tun.ip_family"), family)
			}
		}
		d.Blank()
		m.tunNetworkWarnings(&d)
		if len(p.TUN.Settings.Fields()) != 0 {
			rows.Choice(&d, "tun.reset", m.tr("tun.settings.reset"), p.Focus, "", "")
		}
	}
	d.Hint(m.tunImpact(s.Service.Active))
	buttons := []modal.Action{}
	if s.Capabilities.TUNAuthorized || s.Capabilities.TUNNeedsRepair {
		buttons = append(buttons, modal.Action{ID: "tun.revoke", Label: m.tr("tun.revoke")})
	}
	buttons = append(buttons, modal.Action{ID: "ports.cancel", Label: m.tr("ports.cancel")})
	if p.TUN.Generation != "" {
		d.Disabled = func(id string) bool { return id == "ports.save" && !p.TUN.Changed() }
		buttons = append(buttons, modal.Action{ID: "ports.save", Label: m.tr("profile_settings.save")})
	}
	return d, buttons, subtitle
}

func (m *Model) tunNetworkWarnings(d *modal.Document) {
	p := &m.network.TUN
	if !p.AutoRoute() {
		d.Line(theme.Render(m.tr("tun.settings.manual"), theme.Warning, modalBackground, false))
	}
	impact := mihomo.NativeTUNImpact(p.AutoRoute(), p.Field("dns-mode").Text)
	if impact.SystemDNS {
		d.Line(theme.Render(m.tr("tun.settings.nativeDNS"), theme.Warning, modalBackground, false))
	}
	if impact.SystemDNS || p.Field("dns-hijack").Text != "" || p.Field("dns-hijack").Source == mihomo.EditSourceNative {
		d.Hint(m.tr("tun.settings.dnsImpact"))
	}
}

func (m *Model) tunFieldSource(source mihomo.EditSource) string {
	switch source {
	case mihomo.EditSourceSettings:
		return m.tr("tun.settings.pinned")
	case mihomo.EditSourceBase:
		return m.tr("tun.settings.profile")
	case mihomo.EditSourceGlobalOverlay:
		return m.tr("tun.settings.global")
	case mihomo.EditSourceOverlay:
		return m.tr("tun.settings.overlay")
	default:
		return m.tr("tun.settings.follow")
	}
}

func (m *Model) tunValue(v string) string {
	switch strings.ToLower(v) {
	case "true":
		return m.tr("dashboard.control.on")
	case "false":
		return m.tr("dashboard.control.off")
	case "mips":
		return "Mips"
	case "gvisor":
		return "gVisor"
	case "mixed":
		return "Mixed"
	case "system":
		return "System"
	}
	return layout.Clean(v)
}

func (m *Model) tunFieldValue(key string, field app.TUNField) string {
	if field.Text != "" {
		if key == "device" {
			return layout.Clean(field.Text)
		}
		if key == "dns-mode" {
			switch field.Text {
			case "native", "disabled", "hijack":
				return m.tr("tun.dns." + field.Text)
			}
		}
		return m.tunValue(field.Text)
	}
	if (key == "dns-hijack" || key == "route-exclude-address") && field.Source != mihomo.EditSourceNative {
		return "[]"
	}
	// A readback is only a display hint for fields that were not pinned.
	if _, wasPinned := m.network.TUN.Original.Fields()[key]; !wasPinned && m.snapshot.Service.Active && m.snapshot.TUNActual != nil {
		runtime := m.snapshot.TUNRuntime
		switch key {
		case "device":
			if runtime.Device != "" {
				return layout.Clean(runtime.Device)
			}
		case "stack":
			if runtime.Stack != "" {
				return m.tunValue(runtime.Stack)
			}
		case "mtu":
			if runtime.MTU > 0 {
				return strconv.Itoa(runtime.MTU)
			}
		case "dns-hijack":
			if len(runtime.DNSHijack) > 0 {
				return m.tr("tun.settings.count", len(runtime.DNSHijack))
			}
		}
	}
	switch key {
	case "auto-route", "auto-detect-interface":
		return m.tunValue("true")
	case "strict-route", "auto-redirect":
		return m.tunValue("false")
	}
	return m.tr("tun.settings.native")
}

func (m *Model) tunFieldDocument(d *modal.Document) []modal.Action {
	p := &m.network
	draft := &p.TUN
	key := draft.Editing
	d.Label(m.tr("tun.field." + key))
	d.Hint("tun." + key)
	d.Blank()
	rows := m.modalRows()
	inherited := draft.Inherited[key]
	rows.Choice(d, "tun.follow", m.tr("tun.settings.follow")+" · "+m.tunFieldValue(key, inherited), p.Focus, "", "")
	buttons := []modal.Action{{ID: "ports.cancel", Label: m.tr("ports.cancel")}}
	if choices := draft.Choices(); len(choices) > 0 {
		for _, v := range choices {
			label := m.tunValue(v)
			if key == "dns-mode" {
				label = m.tr("tun.dns." + v)
			}
			if current := draft.Field(key); current.Source == mihomo.EditSourceSettings && current.Text == v {
				label += "  ✓"
			}
			rows.Choice(d, "tun.choose."+v, label, p.Focus, "", "")
		}
	} else {
		d.Field(network.TUNInput, widget.InputLabel{Text: m.tr("tun.settings.pinned")}, &draft.Input, p.Focus, "", 12)
		if key == "dns-hijack" || key == "route-exclude-address" {
			d.Hint(m.tr("tun.settings.list"))
		}
		buttons = append(buttons, modal.Action{ID: "ports.save", Label: m.tr("tun.settings.use")})
	}
	return buttons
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
	if draft.Editing != "" {
		if id == "ports.cancel" {
			p.CloseTUNField()
			return nil
		}
		if id == network.TUNInput {
			p.Focus = id
			return draft.Input.Focus()
		}
		var value *string
		switch {
		case id == "tun.follow":
		case id == "ports.save" && len(draft.Choices()) == 0:
			v := draft.Input.Value()
			value = &v
		case strings.HasPrefix(id, "tun.choose."):
			v := strings.TrimPrefix(id, "tun.choose.")
			if !slices.Contains(draft.Choices(), v) {
				return nil
			}
			value = &v
		default:
			return nil
		}
		next, err := draft.Settings.With(draft.Editing, value)
		if err != nil {
			p.Problem = m.localizeError(err)
			return nil
		}
		draft.Settings = next
		p.CloseTUNField()
		return nil
	}
	switch {
	case strings.HasPrefix(id, "tun.field."):
		p.EditTUNField(strings.TrimPrefix(id, "tun.field."))
	case strings.HasPrefix(id, "tun.release."):
		next, err := draft.Settings.With(strings.TrimPrefix(id, "tun.release."), nil)
		if err == nil {
			draft.Settings = next
		}
	case id == "tun.reset":
		draft.Settings = mihomo.TUNSettings{}
		p.Focus = "tun.field.device"
	case id == "ports.save" && draft.Changed():
		if !draft.AutoRoute() && draft.Field("auto-redirect").Text == "true" {
			p.Problem = m.tr("diagnostic.tun.redirect")
			return nil
		}
		p.Problem = ""
		p.Review(nil)
	case id == "ports.back":
		p.ResumeEditing()
	case id == "ports.apply" && p.Step == "review" && draft.Changed():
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
