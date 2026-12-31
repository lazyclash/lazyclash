package tui

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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

func TestNetworkTUNDetailsHaveOneSharedSwitch(t *testing.T) {
	m := ready(hostTUNBackend())
	defer m.stopRuntime()
	m.width, m.height, m.page, m.focus = 120, 32, "settings", "network.tunDetails"
	m.activate(m.focus)
	m.layout()
	if !m.network.Open || !findTarget(t, m, "tun.enable").Switch || hasAction(m.targets, "tun.policy") || hasAction(m.targets, "tun.save") {
		t.Fatal("TUN details need a single inline switch")
	}
	plain := ansi.Strip(m.screen)
	if !strings.Contains(plain, m.tr("network.tunConfig.title")) || strings.Count(plain, m.tr("tun.enable")) != 1 ||
		strings.Contains(plain, "Saved switch") || !hasAction(m.targets, "tun.revoke") {
		t.Fatalf("unexpected TUN settings header:\n%s", plain)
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

func TestNetworkTUNShowsUnknownAndUnappliedStatus(t *testing.T) {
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
					!strings.Contains(plain, m.tr("tun.enable")) || observation.actual != nil && hasAction(d.Targets, "tun.enable") {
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
	b.editor = app.TUNEditor{Generation: b.snapshot.Generation, Settings: initial}
	b.snapshot.TUNEditor = &b.editor
	m := ready(b.fakeBackend)
	m.backend, m.width, m.height = b, 160, 45
	if cmd := m.openNetwork("tun"); cmd != nil || m.busy {
		t.Fatal("opening a current TUN snapshot started another read")
	}
	m.layout()
	if m.network.Focus != "tun.field.device" || m.network.Step != "edit" {
		t.Fatalf("editor focus %q, step %q", m.network.Focus, m.network.Step)
	}
	return m, b
}

func TestTUNSettingsGearsOpenCompleteSavedFormOnFirstFrame(t *testing.T) {
	for _, page := range []string{"overview", "settings"} {
		t.Run(page, func(t *testing.T) {
			saved := mihomo.TUNSettings{
				Device: "SavedTun", Stack: "system", MTU: 1450, DNSMode: "native",
				DNSHijack: new([]string{}), RouteExcludeAddress: new([]string{"192.0.2.0/24"}),
			}
			m, b := tunEditorModel(t, saved)
			defer m.stopRuntime()
			m.closeNetwork()
			m.snapshot.TUNRuntime = mihomo.TUNConfig{Device: "LiveTun", MTU: 9000}
			b.loadErr = errors.New("the snapshot has the full form")
			m.layout()
			if page == "settings" {
				m, _ = clickTarget(t, m, "network.configure")
			}
			job := m.id
			m, _ = clickTarget(t, m, "network.tunDetails")
			if m.page != page || m.busy || m.id != job || m.network.Step != "edit" || m.network.Focus != "tun.field.device" {
				t.Fatalf("first frame did not open directly in the editor: %s, %s", m.page, m.network.Step)
			}
			text := ansi.Strip(m.screen)
			for _, key := range mihomo.TUNSettingKeys() {
				if !strings.Contains(text, m.tr("tun.field."+key)) {
					t.Fatalf("%s missing on the first frame:\n%s", key, text)
				}
			}
			if m.network.Changed() || !m.network.TUN.Settings.Equal(saved) ||
				m.network.Field("tun.field.device").Value() != "SavedTun" ||
				m.network.Field("tun.field.mtu").Value() != "1450" ||
				m.network.Textarea("tun.field.dns-hijack").Value() != "" ||
				m.network.Textarea("tun.field.route-exclude-address").Value() != "192.0.2.0/24" {
				t.Fatal("the form did not preserve the saved values")
			}
		})
	}
}

func TestTUNSettingsFallbackOnlyShowsProgressForSlowReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := tunEditorModel(t, mihomo.TUNSettings{Device: "SavedTun"})
		defer m.stopRuntime()
		m.closeNetwork()
		m.snapshot.TUNEditor = nil
		m.layout()

		start := time.Now()
		cmds := commandBatch(t, m.openNetwork("tun"))
		m.layout()
		if !m.busy || m.dashboardDimmed() || len(m.targets) != 0 || strings.Contains(ansi.Strip(m.screen), m.tr("network.tunConfig.title")) {
			t.Fatal("a short fallback read flashed a partial dialog or left the page clickable")
		}
		m, _ = update(m, cmds[0]())
		m, _ = update(m, paste("1"))
		m, _ = update(m, cmds[1]())
		if time.Since(start) != 150*time.Millisecond || m.busy || m.network.Step != "edit" || !m.network.Changed() {
			t.Fatal("a late progress event interfered with the open form")
		}
		m.closeNetwork()

		m.snapshot.TUNEditor = &app.TUNEditor{Generation: "obsolete", Settings: mihomo.TUNSettings{Device: "OldTun"}}
		for _, lang := range []string{i18n.English, i18n.Chinese} {
			m.locale = i18n.New(lang)
			start = time.Now()
			cmds = commandBatch(t, m.openNetwork("tun"))
			m, _ = update(m, cmds[1]())
			text := ansi.Strip(m.screen)
			if time.Since(start) != 150*time.Millisecond || !m.busy || !strings.Contains(text, m.tr("network.tunConfig.loading")) ||
				strings.Contains(text, strings.TrimSpace(m.tr("ports.loading_current"))) || strings.Contains(text, "OldTun") ||
				hasAction(m.targets, "ports.save") || hasAction(m.targets, "tun.enable") {
				t.Fatalf("unexpected slow read display:\n%s", text)
			}
			m, _ = update(m, cmds[0]())
			if m.busy || m.network.Step != "edit" || m.network.Field("tun.field.device").Value() != "SavedTun" {
				t.Fatal("the fallback did not open the saved form")
			}
			m.closeNetwork()
		}
	})
}

func TestTUNSettingsFallbackCancellationAndGenerationChange(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{Device: "OldTun"})
	defer m.stopRuntime()
	m.closeNetwork()
	m.snapshot.TUNEditor = nil
	cmds := commandBatch(t, m.openNetwork("tun"))
	canceled := settingsLoadProgressMsg(m.id)
	m, _ = update(m, special(tea.KeyEscape), cmds[0]())
	if m.busy || m.network.Open {
		t.Fatal("Escape during a fallback read did not dismiss the editor")
	}
	cmds = commandBatch(t, m.openNetwork("tun"))
	m, _ = update(m, canceled)
	if m.dashboardDimmed() {
		t.Fatal("a canceled read displayed progress over a later request")
	}
	m.snapshot.Generation = "replacement"
	m, _ = update(m, cmds[0]())
	if m.network.Step != "load-error" || !hasAction(m.targets, "ports.retry") || m.network.TUN.Generation != "" {
		t.Fatal("a result for an outdated generation became editable")
	}
	m.snapshot.TUNEditor = &app.TUNEditor{Generation: "replacement", Settings: mihomo.TUNSettings{Device: "NewTun"}}
	m, _ = clickTarget(t, m, "ports.retry")
	if m.busy || m.network.Step != "edit" || m.network.Field("tun.field.device").Value() != "NewTun" || b.attempts != 0 {
		t.Fatal("retry did not open the new snapshot")
	}
}

func TestTUNSettingsEditInlineAndSaveReviewedFieldsOnly(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	if m.network.Changed() || slices.Contains(m.network.Controls, "ports.save") || len(b.saved) != 0 {
		t.Fatal("opening the editor changed instance defaults")
	}
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		m.locale = i18n.New(lang)
		m.layout()
		text := ansi.Strip(m.screen)
		for _, hidden := range []string{"Follow config", "跟随配置", "已固定", "tun.follow", "tun.choose.", m.tr("tun.settings.source")} {
			if strings.Contains(text, hidden) {
				t.Errorf("form still shows %q", hidden)
			}
		}
		for _, k := range mihomo.TUNSettingKeys() {
			if !strings.Contains(text, m.tr("tun.field."+k)) {
				t.Fatalf("%s is missing in %s:\n%s", k, lang, text)
			}
		}
	}
	m, _ = update(m, key("V"), key("p"), key("n"), key("1"), special(tea.KeyEnter))
	if m.network.Field("tun.field.device").Value() != "Vpn1" || m.network.Focus != "tun.field.stack.mips" || m.network.Step != "edit" {
		t.Fatalf("direct input did not advance to stack: %q, %q", m.network.Focus, m.network.Problem)
	}
	m, _ = update(m, special(tea.KeyRight))
	if m.menu.IsOpen() || m.network.Focus != "tun.field.stack.mixed" || m.network.TUN.Settings.Stack != "" {
		t.Fatal("moving focus should leave the current stack selected")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyTab), paste("1500"), special(tea.KeyTab))
	if m.network.TUN.Settings.Stack != "mixed" || m.network.Focus != "tun.field.auto-route" {
		t.Fatalf("unexpected stack or focus: %q, %q", m.network.TUN.Settings.Stack, m.network.Focus)
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != "tun.field.auto-redirect" {
		t.Fatal("Tab must visit each switch once")
	}
	m, _ = clickTarget(t, m, "tun.field.strict-route")
	m, _ = clickTarget(t, m, "tun.field.dns-mode.native")
	if m.menu.IsOpen() || m.network.TUN.Settings.DNSMode != "native" {
		t.Fatal("clicking the native segment should set the mode inline")
	}
	m, _ = clickTarget(t, m, "tun.field.route-exclude-address")
	m, _ = update(m, paste("192.0.2.0/24\nfd00::/8"))
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Step != "review" || m.network.Focus != "ports.back" || len(b.saved) != 0 ||
		!strings.Contains(ansi.Strip(m.screen), m.tr("tun.settings.nativeDNS")) {
		t.Fatalf("review should describe DNS impact before saving, with safe default focus:\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Step != "edit" || m.network.Field("tun.field.device").Value() != "Vpn1" {
		t.Fatal("going back lost the draft")
	}
	m, _ = clickTarget(t, m, "ports.save")
	_, cmd := clickTarget(t, m, "ports.apply")
	actionCmd(t, cmd)()
	want := mihomo.TUNSettings{Device: "Vpn1", Stack: "mixed", MTU: 1500, StrictRoute: new(true), DNSMode: "native",
		RouteExcludeAddress: new([]string{"192.0.2.0/24", "fd00::/8"})}
	if len(b.saved) != 1 || !b.saved[0].Equal(want) || !b.snapshot.TUN {
		t.Fatalf("saved %+v, switch %t", b.saved, b.snapshot.TUN)
	}
}

func TestTUNRevokeCancelPreservesCurrentDraft(t *testing.T) {
	for _, action := range []string{"enter", "escape", "click", "replacement"} {
		t.Run(action, func(t *testing.T) {
			m, b := tunEditorModel(t, mihomo.TUNSettings{})
			defer m.stopRuntime()
			m, _ = update(m, paste("Vpn1"))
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
			if !m.network.Open || m.network.Step != "edit" || m.network.Field("tun.field.device").Value() != "Vpn1" || !m.ctrlCHasDraft() {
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
					m, _ = update(m, paste("Vpn1"))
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
				if action == "unchanged" {
					if !m.network.Open || m.network.Changed() || m.ctrlCHasDraft() {
						t.Fatal("cancel must return to clean settings without inventing a draft")
					}
					return
				}
				if action == "replacement" {
					if m.ctrlCHasDraft() || m.network.TUN.Generation != "" || hasAction(m.targets, "ports.save") {
						t.Fatal("cancel revived an obsolete draft")
					}
					return
				}
				if !m.network.Open || m.network.Step != "edit" || m.network.Field("tun.field.device").Value() != "Vpn1" || !m.ctrlCHasDraft() {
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
	m, _ = update(m, paste("Vpn1"))
	for _, id := range []string{"tun.field.dns-mode.", "ports.save"} {
		m, _ = clickTarget(t, m, id)
		if id != "ports.save" {
			m, _ = update(m, key("?"))
		}
		if id == "ports.save" && m.network.Step != "review" || id != "ports.save" && m.tooltip.open == "" {
			t.Fatalf("%s did not open review or help", id)
		}
		m, _ = update(m, special(tea.KeyEscape), tea.KeyPressMsg{Code: tea.KeyEscape, IsRepeat: true})
		if !m.network.Open || m.menu.IsOpen() || m.network.Step != "edit" || m.network.Field("tun.field.device").Value() != "Vpn1" {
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
	m, _ = clickTarget(t, m, "network.tunDetails")
	m, _ = update(m, paste("Vpn1"))
	m, _ = clickTarget(t, m, "ports.save")
	m, cmd := clickTarget(t, m, "ports.apply")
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
		m, _ = update(m, special(tea.KeyEnd), key("2"))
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
	m, b := tunEditorModel(t, mihomo.TUNSettings{Device: "Native", MTU: 1500, Stack: "system", DNSHijack: new([]string{})})
	defer m.stopRuntime()
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, key("r"))
	if m.network.Field("tun.field.device").Value() != "r" || m.network.Field("tun.field.mtu").Value() != "1500" {
		t.Fatal("editing a saved name triggered an old shortcut or changed another field")
	}
	m, _ = clickTarget(t, m, "tun.field.mtu.clear")
	if m.network.Field("tun.field.mtu").Value() != "" || m.network.Focus != "tun.field.mtu" {
		t.Fatal("clear should return MTU to automatic and focus its input")
	}
	m, _ = clickTarget(t, m, "tun.reset")
	if m.network.TUN.Settings != (mihomo.TUNSettings{}) || m.network.Field("tun.field.mtu").Value() != "" ||
		m.network.Textarea("tun.field.dns-hijack").Value() != "any:53" || !m.snapshot.TUN {
		t.Fatal("restoring defaults must leave the switch unchanged")
	}
	m, _ = clickTarget(t, m, "ports.save")
	m.snapshot.Generation = "another-profile"
	if cmd := m.activateNetwork("ports.apply"); cmd != nil || m.network.Step != "load-error" || len(b.saved) > 0 {
		t.Fatal("old editor was allowed to overwrite a later subscription change")
	}
}

func TestTUNStackOneTabStopAcrossResizes(t *testing.T) {
	m, _ := tunEditorModel(t, mihomo.TUNSettings{Stack: "system"})
	defer m.stopRuntime()
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != "tun.field.stack.system" {
		t.Fatal("Tab did not land on the saved stack")
	}
	m, _ = update(m, special(tea.KeyRight))
	for _, size := range [][2]int{{80, 24}, {40, 16}, {24, 16}, {120, 32}, {160, 45}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertScreen(t, m, size[0], size[1])
		if m.network.Focus != "tun.field.stack.gvisor" || m.network.Changed() || !hasAction(m.targets, m.network.Focus) {
			t.Fatalf("lost focused option or changed stack at %v", size)
		}
	}
	m, _ = update(m, special(tea.KeyTab), shiftTab())
	if m.network.Focus != "tun.field.stack.system" {
		t.Fatal("re-entering an unconfirmed group must focus the saved stack")
	}
	m, _ = update(m, special(tea.KeyRight), special(tea.KeySpace))
	if m.network.TUN.Settings.Stack != "gvisor" {
		t.Fatal("Space did not apply the focused stack")
	}
	m, _ = clickTarget(t, m, "tun.field.stack.mips")
	if m.network.TUN.Settings.Stack != "mips" || m.menu.IsOpen() {
		t.Fatal("click did not directly select mips")
	}
	m, _ = clickTarget(t, m, "ports.save")
	if !strings.Contains(ansi.Strip(m.screen), "system → mips") {
		t.Fatal("review did not show the changed stack")
	}
}

func TestTUNReviewSavesOnlyEditedFieldsAndResetRemovesThem(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	m, _ = clickTarget(t, m, "tun.field.mtu")
	m, _ = update(m, paste("1500"))
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Step != "review" || !m.network.TUN.Settings.Equal(mihomo.TUNSettings{MTU: 1500}) {
		t.Fatal("MTU edit captured defaults from untouched fields")
	}
	m, _ = clickTarget(t, m, "ports.back")
	m, _ = clickTarget(t, m, "tun.field.mtu.clear")
	m, _ = clickTarget(t, m, "tun.field.stack.mips")
	m, _ = clickTarget(t, m, "tun.field.strict-route")
	m, _ = clickTarget(t, m, "tun.field.strict-route")
	m, _ = clickTarget(t, m, "tun.field.route-exclude-address")
	m, _ = update(m, paste("192.0.2.0/24"), tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = clickTarget(t, m, "ports.save")
	want := mihomo.TUNSettings{Stack: "mips", StrictRoute: new(false), RouteExcludeAddress: new([]string{})}
	if m.network.Step != "review" || !m.network.TUN.Settings.Equal(want) ||
		!strings.Contains(ansi.Strip(m.screen), m.tr("tun.settings.coreDefault")+" (false) → false") {
		t.Fatalf("review lost explicit default-valued edits: %s", ansi.Strip(m.screen))
	}
	_, cmd := clickTarget(t, m, "ports.apply")
	actionCmd(t, cmd)()
	if len(b.saved) != 1 || !b.saved[0].Equal(want) {
		t.Fatal("save did not match review")
	}
	reset, backend := tunEditorModel(t, want)
	defer reset.stopRuntime()
	reset, _ = clickTarget(t, reset, "tun.reset")
	reset, _ = clickTarget(t, reset, "ports.save")
	if reset.network.Step != "review" || !strings.Contains(ansi.Strip(reset.screen), "mips → "+reset.tr("tun.settings.coreDefault")+" (mips)") {
		t.Fatal("review hid the return to core defaults")
	}
	_, cmd = clickTarget(t, reset, "ports.apply")
	actionCmd(t, cmd)()
	if len(backend.saved) != 1 || backend.saved[0] != (mihomo.TUNSettings{}) {
		t.Fatal("reset stored explicit default choices")
	}
}

func TestTUNSettingsUseModalSwitches(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{
		AutoRoute: new(true), AutoRedirect: new(false), AutoDetectInterface: new(true), StrictRoute: new(false),
	})
	defer m.stopRuntime()
	for _, k := range []string{"auto-route", "auto-redirect", "auto-detect-interface", "strict-route"} {
		id := "tun.field." + k
		if hit := findTarget(t, m, id); !hit.Switch || !hit.ControlRow {
			t.Fatalf("%s must use the shared modal switch row", id)
		}
		initial := m.network.TUN.Settings.Value(k)
		m, _ = clickTarget(t, m, id)
		if m.network.Focus != id || m.network.TUN.Settings.Value(k) == initial || !m.network.Changed() {
			t.Fatalf("click did not toggle %s", id)
		}
		m, _ = update(m, tea.KeyPressMsg{Code: tea.KeySpace, IsRepeat: true}, special(tea.KeySpace))
		if m.network.Changed() {
			t.Fatalf("Space must toggle %s exactly once", id)
		}
		m, _ = update(m, special(tea.KeyEnter), tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
		if !m.network.Changed() || m.network.TUN.Settings.Value(k) == initial {
			t.Fatalf("Enter must toggle %s exactly once", id)
		}
		m, _ = update(m, special(tea.KeyEnter))
	}
	if m.network.Changed() || m.network.Step != "edit" || len(b.saved) > 0 {
		t.Fatal("switch edits must stay in the draft")
	}
}

func TestTUNSettingsDisableAutoRedirectAndCancelExplicitList(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{AutoRedirect: new(true)})
	defer m.stopRuntime()
	m, _ = clickTarget(t, m, "tun.field.auto-route")
	if hasAction(m.targets, "tun.field.auto-redirect") || slices.Contains(m.network.Controls, "tun.field.auto-redirect") ||
		strings.Contains(ansi.Strip(m.screen), m.tr("tun.settings.manual")) {
		t.Fatal("manual routing must disable automatic redirection and defer the warning to review")
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != "tun.field.auto-detect-interface" {
		t.Fatal("Tab focused a disabled switch")
	}
	m, _ = clickTarget(t, m, "tun.field.dns-hijack")
	m, _ = update(m, special(tea.KeyEnd), tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = clickTarget(t, m, "ports.save")
	list := m.network.TUN.Settings.DNSHijack
	if list == nil || *list == nil || len(*list) != 0 || m.network.TUN.Settings.Value("auto-redirect") != false ||
		!strings.Contains(ansi.Strip(m.screen), m.tr("tun.field.auto-redirect")) ||
		!strings.Contains(ansi.Strip(m.screen), strings.Split(m.tr("tun.settings.manual"), ".")[0]) {
		t.Fatalf("review omitted redirect, routing warning or empty DNS list:\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = clickTarget(t, m, "ports.cancel")
	if m.network.Open || len(b.saved) > 0 {
		t.Fatal("cancelled settings were not discarded")
	}
}

func TestTUNInlineValidationAndResize(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	m, _ = update(m, paste("vpn1"))
	m, _ = clickTarget(t, m, "tun.field.dns-mode.")
	m, _ = update(m, special(tea.KeyRight), tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.menu.IsOpen() || !m.network.Open || m.network.Focus != "tun.field.dns-mode.disabled" || m.network.TUN.Settings.DNSMode != "" {
		t.Fatal("resizing changed the DNS selection or closed the editor")
	}
	m, _ = clickTarget(t, m, "tun.field.mtu")
	m, _ = update(m, paste("42"))
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Step != "edit" || m.network.Focus != "tun.field.mtu" || m.network.Problem == "" {
		t.Fatal("invalid MTU was not reported at its input")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, paste("1480"))
	for _, size := range [][2]int{{40, 16}, {80, 24}, {120, 32}, {160, 45}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertScreen(t, m, size[0], size[1])
		if m.network.Field("tun.field.mtu").Value() != "1480" || m.network.Field("tun.field.device").Value() != "vpn1" {
			t.Fatal("resize lost an inline edit")
		}
	}
	m, _ = clickTarget(t, m, "tun.field.route-exclude-address")
	m, _ = update(m, paste("192.0.2.0/24, bad"))
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Step != "edit" || m.network.Focus != "tun.field.route-exclude-address" || m.network.Problem != m.tr("tun.field.route-exclude-address.invalid", 2) || len(b.saved) != 0 {
		t.Fatal("invalid prefix accepted")
	}
}

func TestTUNRepairIsExplicitWhenLiveCoreRetainsPermission(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	m.closeNetwork()
	on := true
	m.snapshot.Service.Active, m.snapshot.Service.State, m.snapshot.TUNActual = true, "active", &on
	m.snapshot.Capabilities.TUNAuthorized, m.snapshot.Capabilities.TUNNeedsRepair = false, true
	m.snapshot.TUNEditor = nil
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
