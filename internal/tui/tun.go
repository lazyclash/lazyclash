package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
	"github.com/nelvko/lazyclash/internal/version"
)

// Freeze both the traffic scope and the expected process before leaving
// the UI for sudo. Only the terminal handles the password.
type tunConfirmation struct {
	enable, reviewedMismatch bool
	user, authorize, revoke  bool
	review                   app.TUNReview
	impact                   mihomo.TUNImpact
	draft                    *network.Model // Suspended while reviewing a policy or permission change.
}

func (m *Model) newTUNConfirmation(enabled bool) tunConfirmation {
	s := m.snapshot
	user := s.Capabilities.Scope == "user"
	return tunConfirmation{enable: enabled, impact: s.TUNImpact, user: user, authorize: enabled && !s.Capabilities.TUNAuthorized, review: s.TUNReview()}
}

func (m *Model) tunAction(enabled bool) tea.Cmd {
	if m.busy || m.quitting || !m.tunAvailable() || enabled == m.snapshot.TUN && !m.canRetryTUN(enabled) {
		return nil
	}
	change := m.newTUNConfirmation(enabled)
	if !change.enable && !change.review.Running && !m.network.Open {
		return m.applyTUN(change)
	}
	return m.confirmTUN(change)
}

func (m *Model) confirmTUN(change tunConfirmation) tea.Cmd {
	change.reviewedMismatch = m.navigationOptions().networkView().CanReviewTUN()
	if m.network.Open && m.network.Kind == "tun" {
		// Cancellation always returns to the same settings, including any
		// pending input. Confirming only applies the reviewed host action.
		editor := m.network
		change.draft = &editor
		m.closeNetwork()
	}
	m.form, m.tunFocus, m.tunConfirm = "tun-confirm", "tun.cancel", change
	m.failure = ""
	m.input.Blur()
	return nil
}

func (m *Model) tunAvailable() bool {
	if issue := m.navigationOptions().networkView().TUNIssue(); issue != "" {
		m.prepareNotification("tun", m.tr("tun.title"))
		m.failure = issue
		return false
	}
	return true
}

func (m *Model) applyTUN(change tunConfirmation) tea.Cmd {
	backend := m.backend
	pending := "tun.enabling"
	if !change.enable {
		pending = "tun.disabling"
	}
	label := m.tr(pending)
	if !change.review.Running {
		label = m.tr("tun.applying")
		pending = ""
	}
	return m.begin(label, m.tr("tun.saved"), func(ctx context.Context) error {
		return backend.SetObservedTUN(ctx, change.enable, change.review)
	}, notificationOperation{Key: "tun", Context: m.tr("tun.title"), pendingKey: pending})
}

func (m *Model) tunConfirmationAction(id string) tea.Cmd {
	if m.form != "tun-confirm" || m.busy || m.quitting {
		return nil
	}
	if id != "tun.cancel" && id != "tun.confirm" {
		return nil
	}
	if id == "tun.confirm" {
		if _, b := m.tunConfirmationBlock(); !visibleTarget(b.Targets, id) {
			return nil
		}
	}
	change := m.tunConfirm
	m.form, m.tunFocus, m.tunConfirm = "", "", tunConfirmation{}
	if id == "tun.cancel" {
		if change.draft != nil {
			m.network = *change.draft
		}
		return nil
	}
	if !m.tunAvailable() || !change.revoke && change.enable == m.snapshot.TUN && !m.canRetryTUN(change.enable) {
		return nil
	}
	if change.review != m.snapshot.TUNReview() {
		m.prepareNotification("tun", m.tr("tun.title"))
		m.failure = m.tr("tun.changed")
		return nil
	}
	if change.revoke {
		return m.authorizeTUN(change)
	}
	if !change.reviewedMismatch && m.navigationOptions().networkView().CanReviewTUN() {
		return m.openNetwork("tun")
	}
	if change.authorize {
		return m.authorizeTUN(change)
	}
	return m.applyTUN(change)
}

func (c tunConfirmation) action() string {
	if c.revoke {
		return "tun.revoke"
	}
	if c.authorize {
		return "tun.grant"
	}
	if c.enable {
		return "tun.enable"
	}
	return "tun.disable"
}

func (m *Model) tunConfirmationBlock() (int, layout.Block) {
	width := min(76, m.width)
	if width < 24 || m.modalHeight() < 9 {
		return width, layout.Block{}
	}
	title, scope := "tun.confirm_title", "tun.confirm_host"
	if !m.tunConfirm.enable {
		title = "tun.confirm_disable"
		scope = "tun.disable_impact"
	}
	if m.tunConfirm.authorize {
		title = "tun.grant_title"
	}
	impact := m.tr("network.tunConfig.nextStart")
	if m.tunConfirm.review.Running {
		impact = m.tr("tun.keep_running")
		if !m.tunConfirm.enable && m.snapshot.TUNActual != nil && *m.snapshot.TUNActual {
			impact = m.tr("network.tunConfig.live")
		}
	}
	if m.tunConfirm.revoke {
		title, scope, impact = "tun.revoke_title", "tun.revoke_scope", m.tr("tun.revoke_impact")
	}
	details := []string{theme.Render(m.tr(scope), theme.Warning, modalBackground, false)}
	if m.tunConfirm.authorize {
		permission := m.tr("tun.grant_root")
		if m.tunConfirm.user {
			permission = m.tr("tun.confirm_grant")
		}
		if m.tunConfirm.review.Running {
			permission = m.tr("tun.grant_running", permission)
		} else {
			permission = m.tr("tun.grant_stopped", permission)
		}
		details = append(details, theme.Render(permission, theme.Foreground, modalBackground, false))
		if m.tunConfirm.user && version.IsDev() {
			details = append(details, theme.Render(m.tr("tun.trust_build"), theme.Warning, modalBackground, false))
		}
		impact = m.tr("tun.grant_impact")
	}
	if m.tunConfirm.enable && !m.tunConfirm.revoke {
		if m.tunConfirm.impact.ManualRoutes {
			details = append(details, theme.Render(m.tr("tun.settings.manual"), theme.Foreground, modalBackground, false))
		}
		if m.tunConfirm.impact.SystemDNS {
			impact = m.tr("tun.dns_impact", impact)
		}
	}
	if draft := m.tunConfirm.draft; draft != nil && draft.Changed() {
		details = append(details, theme.Render(m.tr("tun.settings.discard"), theme.Warning, modalBackground, false))
	}
	details = append(details, theme.Render(impact, theme.Foreground, modalBackground, false))
	return width, modal.Confirmation(width, m.modalHeight(),
		theme.Render(m.tr(title), theme.Foreground, modalBackground, false),
		details,
		m.modalButton("tun.cancel", m.tr("wizard.cancel"), widget.ButtonSecondary, m.tunFocus),
		m.modalButton("tun.confirm", m.tr(m.tunConfirm.action()), widget.ButtonDangerConfirm, m.tunFocus),
	)
}

func (m *Model) renderTUNConfirmation(base string) (string, []layout.Region) {
	if p := m.tunConfirm.draft; p != nil {
		p.InvalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale)
	}
	width, b := m.tunConfirmationBlock()
	if len(b.Targets) == 0 {
		m.tunFocus = "tun.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}

func (m *Model) canRetryTUN(enabled bool) bool {
	s := m.snapshot
	return enabled && (s.Capabilities.TUNNeedsRepair || s.Service.Active && s.TUNActual != nil && !*s.TUNActual)
}

type tunAuthorizationBackend interface {
	TUNAuthorization(context.Context, bool, app.TUNReview) error
}

func (m *Model) authorizeTUN(change tunConfirmation) tea.Cmd {
	backend, ok := m.backend.(tunAuthorizationBackend)
	if !ok {
		m.failure = m.tr("tun.unavailable")
		return nil
	}
	key, summary := "tun", "tun.saved"
	if change.revoke {
		key, summary = "tun-auth", "tun.revoked"
	}
	return m.begin(m.tr("tun.authorizing"), m.tr(summary), func(ctx context.Context) error {
		return backend.TUNAuthorization(ctx, change.revoke, change.review)
	}, notificationOperation{Key: key, Context: m.tr("tun.title")})
}
