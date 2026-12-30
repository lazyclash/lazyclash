package tui

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestChineseTUNSettingsShowScopeWithSharedTitle(t *testing.T) {
	for _, tc := range []struct{ scope, label string }{{"user", "整台主机"}, {"system", "整台主机"}} {
		b := hostTUNBackend()
		b.snapshot.Capabilities.Scope = tc.scope
		m := ready(b)
		defer m.stopRuntime()
		m.locale, m.page, m.focus = i18n.New(i18n.Chinese), "settings", "network.tunDetails"
		m.width, m.height = 160, 45
		m.activate(m.focus)
		for _, size := range [][2]int{{160, 45}, {80, 24}, {40, 16}} {
			m.width, m.height = size[0], size[1]
			m.layout()
			text := ansi.Strip(m.screen)
			if !strings.Contains(text, "虚拟网卡设置") || !strings.Contains(text, tc.label) {
				t.Fatalf("%s at %v missing title or scope:\n%s", tc.scope, size, text)
			}
		}
	}
}

func TestNetworkTUNFamilyIsObservedNotSelectable(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		m := ready(hostTUNBackend())
		defer m.stopRuntime()
		m.locale = i18n.New(lang)
		m.page, m.focus = "settings", "network.tunDetails"
		m.snapshot.TUN, m.snapshot.Service.Active = true, true
		m.openNetwork("tun")
		m.network.InitTUN(app.TUNEditor{Generation: "gen"})
		active := true
		for _, only := range []bool{true, false} {
			m.snapshot.TUNActual, m.snapshot.TUNIPv4Only = &active, only
			for _, running := range []bool{true, false} {
				m.snapshot.Service.Active = running
				doc, _, _ := m.networkTUNDocument(72)
				text := ansi.Strip(strings.Join(doc.Lines, "\n"))
				if strings.Contains(text, m.tr("network.tunConfig.ipv4Only")) != (running && only) ||
					strings.Contains(text, m.tr("network.tunConfig.dualStack")) != (running && !only) ||
					hasAction(doc.Targets, "tun.save") {
					t.Fatalf("unexpected TUN status for running=%t, IPv4 only=%t:\n%s", running, only, text)
				}
			}
		}
	}
}

func TestNetworkTUNDetailsDoNotDuplicatePolicySwitch(t *testing.T) {
	m := ready(hostTUNBackend())
	defer m.stopRuntime()
	m.width, m.height, m.page, m.focus = 120, 32, "settings", "network.tunDetails"
	m.activate(m.focus)
	m.layout()
	if !m.network.Open || hasAction(m.targets, "tun.policy") || hasAction(m.targets, "tun.save") {
		t.Fatalf("TUN details still expose a duplicate policy control: %+v", m.targets)
	}
	plain := ansi.Strip(m.screen)
	if !strings.Contains(plain, m.tr("network.tunConfig.title")) || !strings.Contains(plain, m.tr("network.tunConfig.policy")) {
		t.Fatal("TUN details lost the scope or saved policy summary")
	}
	m, _ = update(m, key("esc"))
	if m.network.Open || m.focus != "network.tunDetails" {
		t.Fatal("closing TUN details lost the originating control")
	}
}

func TestNetworkTUNDetailsIgnoreRemovedPolicyActions(t *testing.T) {
	m := ready(hostTUNBackend())
	defer m.stopRuntime()
	m.openNetwork("tun")
	if cmd := m.networkTUNActivate("tun.policy"); cmd != nil || m.networkTUNActivate("tun.save") != nil || m.busy || !m.network.Open {
		t.Fatal("TUN details still accepted removed policy controls")
	}
}

func TestNetworkTUNShowsObservedStateWithoutEditingPolicy(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		t.Run(lang, func(t *testing.T) {
			b := hostTUNBackend()
			m := ready(b)
			defer m.stopRuntime()
			m.locale = i18n.New(lang)
			m.page, m.focus = "settings", "network.tunDetails"
			m.snapshot.TUN, m.snapshot.Service.Active, m.snapshot.Service.State = true, true, "active"
			actual := false
			m.openNetwork("tun")
			for _, observation := range []struct {
				apiError, state string
				actual          *bool
			}{
				{"", "tun.notApplied", &actual},
				{"failed to read proxies", "tun.notApplied", &actual},
				{"", "dashboard.status.unknown", nil},
			} {
				m.snapshot.APIError, m.snapshot.TUNActual = observation.apiError, observation.actual
				d, _, _ := m.networkTUNDocument(76)
				plain := ansi.Strip(strings.Join(d.Lines, "\n"))
				if !strings.Contains(plain, layout.Pair(m.tr("network.tunConfig.runtime"), m.tr(observation.state), 76)) ||
					!strings.Contains(plain, m.tr("network.tunConfig.policy")) || hasAction(d.Targets, "tun.policy") || hasAction(d.Targets, "tun.save") {
					t.Fatalf("form confused the observed and saved states:\n%s", plain)
				}
			}
			m.snapshot.TUNError, m.snapshot.TUNDiagnostic = fs.ErrPermission.Error(), fs.ErrPermission
			d, _, _ := m.networkTUNDocument(96)
			text := ansi.Strip(strings.Join(d.Lines, "\n"))
			if !strings.Contains(text, m.tr("network.tunConfig.routeDenied")) ||
				!strings.Contains(text, layout.Pair(m.tr("network.tunConfig.runtime"), m.tr("dashboard.status.unknown"), 96)) {
				t.Fatalf("missing routing reason: %s", text)
			}
			m.snapshot.Capabilities.TUN.Supported = false
			m.snapshot.Capabilities.Scope = "user"
			d, buttons, subtitle := m.networkTUNDocument(76)
			if subtitle != m.tr("network.tunConfig.scope") {
				t.Fatalf("unavailable user TUN has the wrong scope: %s", subtitle)
			}
			if len(d.Targets) != 0 || len(buttons) != 1 || buttons[0].ID != "ports.cancel" {
				t.Fatal("ordinary user service exposed TUN configuration controls")
			}
		})
	}
}

type tunEditorBackend struct {
	*fakeBackend
	editor           app.TUNEditor
	saved            []mihomo.TUNSettings
	attempts         int
	loadErr, saveErr error
}

func (b *tunEditorBackend) GetTUNSettings(context.Context) (app.TUNEditor, error) {
	return b.editor, b.loadErr
}

func (b *tunEditorBackend) SaveTUNSettings(_ context.Context, generation string, v mihomo.TUNSettings) error {
	b.attempts++
	if generation != b.editor.Generation {
		return errors.New("stale TUN generation")
	}
	if b.saveErr != nil {
		return b.saveErr
	}
	b.saved = append(b.saved, v)
	return nil
}

func tunEditorModel(t *testing.T, initial mihomo.TUNSettings) (Model, *tunEditorBackend) {
	t.Helper()
	b := &tunEditorBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Generation = "selected-profile"
	b.snapshot.TUN = true
	b.editor = app.TUNEditor{
		Generation: b.snapshot.Generation, Settings: initial,
		Inherited: map[string]app.TUNField{
			"stack":    {Text: "mixed", Source: mihomo.EditSourceBase},
			"dns-mode": {Text: "native", Source: mihomo.EditSourceBase},
			"mtu":      {Text: "1400", Source: mihomo.EditSourceBase},
		},
	}
	m := ready(b.fakeBackend)
	m.backend, m.width, m.height = b, 160, 45
	cmd := m.openNetwork("tun")
	m, _ = update(m, actionCmd(t, cmd)())
	m.layout()
	if m.network.Focus != "tun.field.device" || m.network.Step != "edit" {
		t.Fatalf("editor focus %q, step %q", m.network.Focus, m.network.Step)
	}
	return m, b
}

func TestTUNSettingsEditByKeyboardAndSaveReviewedFieldsOnly(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	if m.network.TUN.Changed() || slices.Contains(m.network.Controls, "ports.save") || len(b.saved) != 0 {
		t.Fatal("viewing settings must leave all native defaults inherited")
	}
	m, _ = update(m, key("enter"), key("V"), key("p"), key("n"), key("1"), key("enter"))
	if got := m.network.TUN.Settings.Device; got != "Vpn1" || m.network.TUN.Editing != "" {
		t.Fatalf("device %q, editing %q, problem %q", got, m.network.TUN.Editing, m.network.Problem)
	}
	m, _ = update(m, key("tab"), key("enter"))
	if m.network.Focus != "tun.follow" || !slices.Contains(m.network.Controls, "tun.choose.gvisor") {
		t.Fatalf("stack options %q, focus %q", m.network.Controls, m.network.Focus)
	}
	m, _ = update(m, key("tab"), key("enter"))
	if m.network.TUN.Settings.Stack != "mips" {
		t.Fatalf("explicit stack %q", m.network.TUN.Settings.Stack)
	}
	m, _ = update(m, key("r"))
	if got := m.network.TUN.Field("stack"); got != b.editor.Inherited["stack"] {
		t.Fatalf("restore inherited stack %+v", got)
	}
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Step != "review" || m.network.Focus != "ports.back" || len(b.saved) != 0 ||
		!strings.Contains(ansi.Strip(m.screen), m.tr("tun.settings.nativeDNS")) {
		t.Fatal("review should describe DNS impact before saving, with safe default focus")
	}
	m, _ = update(m, key("esc"))
	if m.network.Step != "edit" || m.network.TUN.Settings.Device != "Vpn1" {
		t.Fatal("going back lost the draft")
	}
	m, _ = clickTarget(t, m, "ports.save")
	_, cmd := clickTarget(t, m, "ports.apply")
	actionCmd(t, cmd)()
	if len(b.saved) != 1 || len(b.saved[0].Fields()) != 1 || b.saved[0].Device != "Vpn1" || !b.snapshot.TUN {
		t.Fatalf("saved %+v, switch %t", b.saved, b.snapshot.TUN)
	}
}

func TestTUNRevokeCancelPreservesCurrentDraft(t *testing.T) {
	for _, action := range []string{"enter", "escape", "click", "replacement"} {
		t.Run(action, func(t *testing.T) {
			m, b := tunEditorModel(t, mihomo.TUNSettings{})
			defer m.stopRuntime()
			m, _ = update(m, key("enter"), paste("Vpn1"), key("enter"))
			m, _ = clickTarget(t, m, "tun.revoke")
			checkConfirmationFocus(t, m, "tun", "cancel")
			if assertCtrlCOnlyWarns(t, m).ctrlQuit.hint != ctrlCDiscardHint {
				t.Error("revocation confirmation hid a pending draft from Ctrl+C")
			}
			switch action {
			case "click":
				m, _ = clickTarget(t, m, "tun.cancel")
			case "escape":
				m, _ = update(m, special(tea.KeyEscape), tea.KeyPressMsg{Code: tea.KeyEscape, IsRepeat: true})
			default:
				if action == "replacement" {
					m.snapshot.Generation = "replacement"
					m.layout()
					if m.ctrlCHasDraft() {
						t.Fatal("revocation kept a stale draft")
					}
				}
				m, _ = update(m, special(tea.KeyEnter))
			}
			if m.busy || m.form != "" || !m.snapshot.Capabilities.TUNAuthorized || !m.snapshot.TUN || len(b.saved) != 0 {
				t.Fatal("cancel started an operation or changed the grant or policy")
			}
			if action == "replacement" {
				if m.ctrlCHasDraft() || m.network.TUN.Generation != "" || hasAction(m.targets, "ports.save") {
					t.Fatal("cancel restored a draft from an obsolete generation")
				}
				return
			}
			if !m.network.Open || m.network.Step != "edit" || m.network.TUN.Settings.Device != "Vpn1" || !m.ctrlCHasDraft() {
				t.Fatal("cancel did not return to the pending TUN settings")
			}
			m, _ = clickTarget(t, m, "ports.save")
			if m.network.Step != "review" || m.network.Focus != "ports.back" || len(b.saved) != 0 {
				t.Fatal("restored draft bypassed review")
			}
		})
	}
}

func TestTUNPolicyCancelPreservesCurrentDraft(t *testing.T) {
	for _, id := range []string{"tun.retry", "tun.clear", "tun.reauthorize"} {
		for _, action := range []string{"escape", "cancel", "replacement", "unchanged"} {
			t.Run(id+"/"+action, func(t *testing.T) {
				m, b := tunEditorModel(t, mihomo.TUNSettings{})
				defer m.stopRuntime()
				on := id == "tun.reauthorize"
				m.snapshot.Service.Active, m.snapshot.Service.State, m.snapshot.TUNActual = true, "active", &on
				m.snapshot.Capabilities.TUNAuthorized, m.snapshot.Capabilities.TUNNeedsRepair = !on, on
				m.layout()
				if action != "unchanged" {
					m, _ = update(m, key("enter"), paste("Vpn1"), key("enter"))
				}
				job := m.id
				m, _ = clickTarget(t, m, id)
				checkConfirmationFocus(t, m, "tun", "cancel")
				if m.tunConfirm.authorize != on || m.tunConfirm.enable != (id != "tun.clear") {
					t.Fatal("unexpected switch or authorization request")
				}
				if action == "replacement" {
					m.snapshot.Generation = "replacement"
					m.layout()
				}
				keep := action == "escape" || action == "cancel"
				if m.ctrlCHasDraft() != keep {
					t.Error("exit warning disagrees with the suspended draft")
				}
				if action == "escape" {
					m, _ = update(m, special(tea.KeyEscape), tea.KeyPressMsg{Code: tea.KeyEscape, IsRepeat: true})
				} else {
					m, _ = clickTarget(t, m, "tun.cancel")
				}
				if m.busy || m.id != job || m.form != "" || b.attempts != 0 || !m.snapshot.TUN ||
					m.snapshot.Capabilities.TUNAuthorized != !on || m.snapshot.Capabilities.TUNNeedsRepair != on {
					t.Fatal("cancel submitted a job or changed the switch or permission")
				}
				if !keep {
					if m.ctrlCHasDraft() || m.network.TUN.Generation != "" || hasAction(m.targets, "ports.save") ||
						action == "unchanged" && m.network.Open {
						t.Fatal("cancel revived an obsolete or unchanged draft")
					}
					return
				}
				if !m.network.Open || m.network.Step != "edit" || m.network.TUN.Settings.Device != "Vpn1" || !m.ctrlCHasDraft() {
					t.Fatal("cancel discarded the pending TUN settings")
				}
				m, _ = clickTarget(t, m, "ports.save")
				if m.network.Step != "review" || m.network.Focus != "ports.back" || b.attempts != 0 {
					t.Fatal("restored draft bypassed review")
				}
			})
		}
	}
}

func TestTUNRepeatedEscapeStopsAtParentEditor(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	m, _ = update(m, key("enter"), paste("Vpn1"), key("enter"))
	for _, id := range []string{"tun.field.mtu", "ports.save"} {
		m, _ = clickTarget(t, m, id)
		m, _ = update(m, special(tea.KeyEscape), tea.KeyPressMsg{Code: tea.KeyEscape, IsRepeat: true})
		if !m.network.Open || m.network.TUN.Editing != "" || m.network.Step != "edit" || m.network.TUN.Settings.Device != "Vpn1" {
			t.Fatalf("held Escape discarded the draft after leaving %s", id)
		}
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || m.ctrlCHasDraft() || len(b.saved) != 0 {
		t.Fatal("a new Escape should close the editor without saving")
	}
}

func pendingTUNSettingsSave(t *testing.T, settings bool) (Model, *tunEditorBackend, tea.Cmd) {
	t.Helper()
	return pendingTUNSettingsSaveWithActual(t, settings, nil)
}

func pendingTUNSettingsSaveWithActual(t *testing.T, settings bool, actual *bool) (Model, *tunEditorBackend, tea.Cmd) {
	t.Helper()
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	if actual != nil {
		m.snapshot.Service.Active, m.snapshot.Service.State = true, "active"
		pinListSource(&m.snapshot, b.editor.Generation)
		m.snapshot.TUNActual = actual
		if !*actual {
			m.snapshot.TUNError = "saved switch is not active"
		}
		b.snapshot = m.snapshot
	}
	m.closeNetwork()
	m.layout()
	if settings {
		m, _ = clickTarget(t, m, "network.configure")
	}
	m, cmd := clickTarget(t, m, "network.tunDetails")
	m, _ = update(m, profileJobMessage(t, cmd))
	m, _ = update(m, key("enter"), paste("Vpn1"), key("enter"))
	m, _ = clickTarget(t, m, "ports.save")
	m, cmd = clickTarget(t, m, "ports.apply")
	if !m.busy || m.network.Open || b.attempts != 0 {
		t.Fatal("saving should leave the originating page available")
	}
	b.saveErr = errors.New("fixture rejected settings")
	return m, b, cmd
}

func TestRejectedTUNSettingsRequireVerifiedLiveState(t *testing.T) {
	for _, outcome := range []string{"unknown", "routing error", "known mismatch", "running"} {
		t.Run(outcome, func(t *testing.T) {
			actual := outcome != "known mismatch"
			m, b, cmd := pendingTUNSettingsSaveWithActual(t, false, &actual)
			defer m.stopRuntime()
			switch outcome {
			case "unknown":
				b.snapshot.TUNActual = nil
			case "routing error":
				b.snapshot.TUNActual = nil
				b.snapshot.TUNNetworkError = true
				b.snapshot.TUNError = "route check failed"
			}
			m, _ = update(m, profileJobMessage(t, cmd))
			if m.busy || b.attempts != 1 || len(b.saved) != 0 || m.snapshot.TUNReview() != b.snapshot.TUNReview() {
				t.Fatal("rejected save did not settle on its original process and generation")
			}
			if b.snapshot.TUNActual != nil {
				if !m.network.Open || m.network.TUN.Settings.Device != "Vpn1" || m.network.Problem == "" {
					t.Fatal("a known runtime state lost the rejected edit")
				}
				return
			}
			if m.network.Open || m.ctrlCHasDraft() || hasAction(m.targets, "ports.apply") {
				t.Error("unverified live state restored a rejected edit")
			}
			if m.notification.Index(m.notification.operation.ID, "") < 0 || !strings.Contains(m.failure, b.saveErr.Error()) {
				t.Fatal("missing save error after an inconclusive readback")
			}
		})
	}
}

func TestTUNRejectedSettingsReturnToEdit(t *testing.T) {
	for _, settings := range []bool{false, true} {
		m, b, cmd := pendingTUNSettingsSave(t, settings)
		defer m.stopRuntime()
		result := profileJobMessage(t, cmd)
		m, _ = update(m, result)
		if m.busy || !m.network.Open || m.network.Step != "edit" || m.network.TUN.Settings.Device != "Vpn1" ||
			m.network.Problem == "" || !m.ctrlCHasDraft() || hasAction(m.targets, "ports.apply") || b.attempts != 1 || len(b.saved) != 0 {
			t.Fatalf("rejected edit was not safely restored on %s, focus=%q", m.page, m.focus)
		}
		if m.notification.Index(m.notification.operation.ID, "") >= 0 || !strings.Contains(ansi.Strip(m.screen), b.saveErr.Error()) {
			t.Fatal("rejected write left a pending notification or hid the reason")
		}
		m, _ = clickTarget(t, m, "tun.field.device")
		m, _ = update(m, key("2"), key("enter"))
		m, _ = clickTarget(t, m, "ports.save")
		if m.network.Step != "review" || m.network.Focus != "ports.back" || b.attempts != 1 {
			t.Fatal("retry skipped review")
		}
		b.saveErr = nil
		m, cmd = clickTarget(t, m, "ports.apply")
		m, _ = update(m, result)
		if !m.busy || m.network.Open {
			t.Fatal("an earlier rejection interrupted the new save")
		}
		m, _ = update(m, profileJobMessage(t, cmd))
		if m.busy || m.network.Open || m.ctrlCHasDraft() || b.attempts != 2 || len(b.saved) != 1 || b.saved[0].Device != "Vpn12" {
			t.Fatal("corrected settings did not commit exactly once")
		}
	}
}

func TestTUNSettingsRejectionNeedsFreshQuitConsent(t *testing.T) {
	m, _, cmd := pendingTUNSettingsSave(t, false)
	defer m.stopRuntime()
	m, _ = confirmCtrlCForTest(m)
	if !m.ctrlQuit.waiting || m.quitting {
		t.Fatal("exit did not wait for the save")
	}
	m, _ = update(m, profileJobMessage(t, cmd))
	if m.quitting || m.ctrlQuit.waiting || m.ctrlQuit.hint != ctrlCRetained || !m.network.Open || !m.ctrlCHasDraft() {
		t.Fatal("exit confirmation from before the rejection discarded the restored settings")
	}
}

func TestTUNSettingsSaveDoesNotRestoreUnverifiedOrAbandonedDraft(t *testing.T) {
	for _, outcome := range []string{"committed-read-error", "read-error", "replacement", "uninstalled", "recovery", "navigation", "focus", "canceled"} {
		t.Run(outcome, func(t *testing.T) {
			m, b, cmd := pendingTUNSettingsSave(t, false)
			defer m.stopRuntime()
			switch outcome {
			case "committed-read-error":
				b.saveErr, b.snapshotErr = nil, errors.New("read failed")
			case "read-error":
				b.snapshotErr = errors.New("read failed")
			case "replacement":
				b.snapshot.Generation = "replacement"
			case "uninstalled":
				b.snapshot.Installed = false
			case "recovery":
				b.saveErr = diag.New("diagnostic.profile.reloadRecovery", "recovery required")
			case "navigation":
				m, _ = update(m, key("2"))
				if m.page == "overview" {
					t.Fatal("save blocked page navigation")
				}
			case "focus":
				m, _ = update(m, special(tea.KeyTab))
				if m.focus == "network.tunDetails" {
					t.Fatal("save blocked keyboard navigation")
				}
			case "canceled":
				m.cancelTask(false)
			}
			page := m.page
			m, _ = update(m, profileJobMessage(t, cmd))
			if m.page != page || m.busy || m.network.Open || m.ctrlCHasDraft() || m.activateNetwork("ports.apply") != nil || b.attempts != 1 {
				t.Fatal("completion reopened an unsafe draft, changed page or enabled a duplicate write")
			}
			if outcome == "committed-read-error" && (len(b.saved) != 1 || !m.snapshotStale || !strings.Contains(m.failure, m.tr("tun.settings.saved"))) {
				t.Fatal("lost the successful commit receipt on refresh failure")
			}
		})
	}
}

func TestTUNSettingsRestoreAllAndCheckGeneration(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{Device: "Native", MTU: 1500})
	defer m.stopRuntime()
	m, _ = clickTarget(t, m, "tun.reset")
	if len(m.network.TUN.Settings.Fields()) != 0 || m.network.TUN.Field("mtu").Text != "1400" || !m.snapshot.TUN {
		t.Fatal("restoring parameters must leave the switch unchanged")
	}
	m, _ = clickTarget(t, m, "ports.save")
	m.snapshot.Generation = "another-profile"
	if cmd := m.activateNetwork("ports.apply"); cmd != nil || m.network.Step != "load-error" || len(b.saved) > 0 {
		t.Fatal("old editor was allowed to overwrite a later subscription change")
	}
}

func TestTUNSettingsDisableAutoRedirectAndCancelExplicitList(t *testing.T) {
	off := false
	m, b := tunEditorModel(t, mihomo.TUNSettings{AutoRoute: &off})
	defer m.stopRuntime()
	if slices.Contains(m.network.Controls, "tun.field.auto-redirect") || !strings.Contains(ansi.Strip(m.screen), strings.Split(m.tr("tun.settings.manual"), ".")[0]) {
		t.Fatal("manual routing must disable automatic redirection and show a warning")
	}
	m, _ = clickTarget(t, m, "tun.field.dns-hijack")
	m, _ = update(m, key("enter"))
	list := m.network.TUN.Settings.DNSHijack
	if list == nil || *list == nil || len(*list) != 0 {
		t.Fatal("clearing a list must set it explicitly to []")
	}
	m, _ = clickTarget(t, m, "ports.cancel")
	if m.network.Open || len(b.saved) > 0 {
		t.Fatal("cancelled settings were not discarded")
	}
}

func TestTUNRepairIsExplicitWhenLiveCoreRetainsPermission(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	m.closeNetwork()
	on := true
	m.snapshot.Service.Active, m.snapshot.Service.State, m.snapshot.TUNActual = true, "active", &on
	m.snapshot.Capabilities.TUNAuthorized, m.snapshot.Capabilities.TUNNeedsRepair = false, true
	b.loadErr = errors.New("missing approval")
	cmd := m.activate("tun.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if !slices.Contains(m.network.Controls, "tun.reauthorize") || !slices.Contains(m.network.Controls, "tun.revoke") {
		t.Fatalf("missing repair or revoke after a failed load %q", m.network.Controls)
	}
	m, _ = clickTarget(t, m, "tun.reauthorize")
	if m.form != "tun-confirm" || m.tunFocus != "tun.cancel" || !m.tunConfirm.authorize {
		t.Fatal("repair must require explicit authorization")
	}
	m, _ = update(m, key("enter"))
	if m.form != "" || !m.snapshot.TUN || len(b.saved) != 0 {
		t.Fatal("default action should cancel authorization and preserve the active core")
	}
}
