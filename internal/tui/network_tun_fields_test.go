package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestTUNSettingsHeaderAndDefaultHints(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	s := &m.snapshot
	s.Service.Active, s.Service.State = true, "active"
	s.TUN, s.TUNActual, s.Capabilities.TUNAuthorized = false, new(false), false
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		m.locale = i18n.New(lang)
		s.Version = "v1.19.36"
		m.layout()
		d, buttons, _ := m.networkTUNDocument(74)
		body := ansi.Strip(strings.Join(d.Lines, "\n"))
		for _, hidden := range []string{"IP 模式", "IP mode", "已保存开关", "Saved switch", m.tr("network.tunConfig.runtime"),
			m.tr("network.tunConfig.live"), m.tr("tun.settings.nativeDNS"), m.tr("tun.settings.list")} {
			if strings.Contains(body, hidden) {
				t.Fatalf("%s: inactive editor still shows %q:\n%s", lang, hidden, body)
			}
		}
		if !strings.Contains(body, m.tr("tun.needs_grant")) || hasAction(d.Targets, "tun.revoke") || !hasAction(d.Targets, "tun.grant") ||
			len(buttons) != 3 || buttons[0].ID != "ports.cancel" || buttons[1].ID != "tun.reset" || buttons[2].ID != "ports.save" {
			t.Fatalf("unexpected controls before authorization: %v", buttons)
		}
		for id, want := range map[string]string{"tun.field.device": "Meta", "tun.field.mtu": "9000"} {
			if field := m.network.Field(id); field.Value() != "" || field.Placeholder != want || !strings.Contains(body, want) {
				t.Fatalf("%s should show %s only as a placeholder", id, want)
			}
		}
		s.Version = "custom"
		m.layout()
		for _, id := range []string{"tun.field.device", "tun.field.mtu"} {
			if field := m.network.Field(id); field.Value() != "" || field.Placeholder != m.tr("tun.settings.coreDefault") {
				t.Fatal("unknown build presented unverified defaults")
			}
		}
	}
	m, _ = clickTarget(t, m, "tun.field.strict-route")
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Step != "review" || strings.Contains(ansi.Strip(m.screen), m.tr("network.tunConfig.live")) ||
		m.network.TUN.Settings.MTU != 0 || m.network.TUN.Settings.Device != "" || b.attempts != 0 {
		t.Fatal("inactive review claimed a disconnect or materialized default hints")
	}
}

func TestTUNSettingsSwitchReviewsHostPermission(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	s := &b.snapshot
	s.Service.Active, s.Service.State = true, "active"
	s.TUN, s.TUNActual, s.Capabilities.TUNAuthorized = false, new(false), false
	s.TUNImpact = mihomo.NativeTUNImpact(true, "")
	m.snapshot = *s
	m.layout()
	grants := 0
	m.backend = &tunPermissionBackend{b.fakeBackend, func(revoke bool, review app.TUNReview) error {
		if revoke || review != s.TUNReview() {
			t.Fatal("wrong authorization target")
		}
		grants++
		s.TUN, s.TUNActual, s.Capabilities.TUNAuthorized = true, new(true), true
		return nil
	}}
	m, _ = update(m, paste("Vpn1"), shiftTab())
	if m.network.Focus != "tun.grant" {
		t.Fatal("expected an explicit authorization action before the fields")
	}
	m, _ = update(m, shiftTab())
	if m.network.Focus != "tun.enable" || !findTarget(t, m, "tun.enable").Switch {
		t.Fatal("switch not reachable via keyboard")
	}
	m, _ = update(m, special(tea.KeySpace))
	checkConfirmationFocus(t, m, "tun", "cancel")
	text := ansi.Strip(m.screen)
	if !m.tunConfirm.authorize || !strings.Contains(text, m.tr("tun.grant")) || !strings.Contains(text, m.tr("tun.settings.discard")) ||
		!strings.Contains(text, "DNS") || !strings.Contains(text, "entire host") || grants != 0 {
		t.Fatalf("missing host, draft or DNS warning:\n%s", text)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if !m.network.Open || !m.network.Changed() || m.network.Field("tun.field.device").Value() != "Vpn1" || grants != 0 || s.TUN {
		t.Fatal("cancel lost an edit or requested permission")
	}
	m, _ = clickTarget(t, m, "tun.reset")
	m, _ = clickTarget(t, m, "tun.grant")
	checkConfirmationFocus(t, m, "tun", "cancel")
	m, cmd := clickTarget(t, m, "tun.confirm")
	if grants != 0 || !m.busy || m.network.Open {
		t.Fatal("permission must only be applied by the confirmed operation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.snapshot.TUN || !m.snapshot.Capabilities.TUNAuthorized || grants != 1 || b.attempts != 0 {
		t.Fatal("switch and parameter writes were not independent")
	}
}

func TestTUNPermissionActionRechecksCurrentState(t *testing.T) {
	m, _ := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	s := &m.snapshot
	s.TUN, s.Capabilities.TUNAuthorized = false, false
	m.layout()
	findTarget(t, m, "tun.grant")
	s.TUNOccupied = true
	m.layout()
	if hasAction(m.targets, "tun.grant") || m.activateNetwork("tun.grant") != nil || m.form != "" {
		t.Fatal("an occupied host must not offer a grant")
	}
	s.TUNOccupied, s.TUN, s.Capabilities.TUNAuthorized = false, true, true
	m.layout()
	if !hasAction(m.targets, "tun.revoke") || hasAction(m.targets, "tun.grant") ||
		m.activateNetwork("tun.grant") != nil || m.form != "" || m.busy {
		t.Fatal("a stale grant action must never turn off an authorized instance")
	}
}

func TestTUNPermissionSummaryMatchesReviewedImpact(t *testing.T) {
	for _, running := range []bool{false, true} {
		for _, dns := range []bool{false, true} {
			b := hostTUNBackend()
			b.snapshot.Capabilities.TUNAuthorized = false
			b.snapshot.Service.Active, b.snapshot.TUNImpact.SystemDNS = running, dns
			if running {
				b.snapshot.Service.State = "active"
				b.snapshot.TUNActual = new(false)
			}
			m := ready(b)
			m.locale, m.width, m.height = i18n.New(i18n.Chinese), 80, 24
			m.activate("tun.toggle")
			m.layout()
			_, block := m.tunConfirmationBlock()
			text := ansi.Strip(strings.Join(block.Lines, "\n"))
			m.stopRuntime()
			if m.tunFocus != "tun.cancel" || !strings.Contains(text, "其他用户和系统服务") ||
				!strings.Contains(text, "CAP_NET_ADMIN") || !strings.Contains(text, "保留授权") ||
				strings.Contains(text, "重启") != running || strings.Contains(text, "下次启动") == running ||
				strings.Contains(text, "DNS") != dns || len(block.Lines) != 7 {
				t.Fatalf("unexpected host grant summary (running=%t dns=%t):\n%s", running, dns, text)
			}
		}
	}
}

func TestTUNInlineHelpFollowsFieldsWithoutExtraStops(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	for _, view := range []struct {
		lang          string
		width, height int
		noColor       bool
	}{
		{i18n.Chinese, 80, 24, true},
		{i18n.English, 80, 24, true},
		{i18n.Chinese, 160, 45, false},
		{i18n.English, 160, 45, false},
	} {
		m.locale, m.noColor = i18n.New(view.lang), view.noColor
		m, _ = update(m, tea.WindowSizeMsg{Width: view.width, Height: view.height})
		m.layout()
		for _, field := range mihomo.TUNSettingKeys() {
			id := "tun.field." + field
			icon := findTarget(t, m, layout.TooltipPrefix+id)
			if slices.Contains(m.network.Controls, icon.ID) || !icon.Tooltip.HasConfigKey ||
				!strings.HasSuffix(icon.Tooltip.Text, "\ntun."+field) || !strings.HasPrefix(icon.Tooltip.Text, m.tr(id+".tooltip")) {
				t.Fatalf("%+v: wrong binding for %s: %+v", view, field, icon)
			}
			m, _ = update(m, tea.MouseMotionMsg{X: icon.X, Y: icon.Y})
			m, _ = update(m, m.tooltip.generation)
			// The key comes last, after all description lines and inside any border.
			if m.tooltip.open != icon.ID || m.tooltip.bounds.H < 2 || !strings.Contains(ansi.Strip(m.screen), "tun."+field) {
				t.Fatalf("%+v: missing or clipped tooltip on %s\n%s", view, id, ansi.Strip(m.screen))
			}
			m, _ = click(m, icon)
			if m.network.Changed() || m.form != "" || b.attempts != 0 {
				t.Fatalf("clicking %s changed a value", icon.ID)
			}
		}
	}
	m, _ = update(m, special(tea.KeyF1))
	if m.tooltip.open != layout.TooltipPrefix+"tun.field.device" {
		t.Fatal("F1 did not explain the text input")
	}
	m, _ = update(m, special(tea.KeyEscape), key("?"), key("？"))
	if !m.network.Open || m.tooltip.open != "" || m.network.Field("tun.field.device").Value() != "?？" {
		t.Fatal("help intercepted text input or closed settings")
	}
	m, _ = update(m, special(tea.KeyTab), special(tea.KeyRight), key("?"))
	if m.tooltip.open != layout.TooltipPrefix+"tun.field.stack" || m.network.TUN.Settings.Stack != "" {
		t.Fatal("stack help must follow unselected segments without changing selection")
	}
}

func TestTUNHostActionTracksCurrentSettings(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	m.snapshot.Capabilities.TUNAuthorized = true
	m.network.Focus = "tun.revoke"
	m.layout()
	findTarget(t, m, "tun.revoke")
	m, _ = update(m, special(tea.KeyF1))
	if !strings.Contains(ansi.Strip(m.screen), "CAP_NET_ADMIN") || m.form != "" {
		t.Fatal("the permission hint should explain the grant without revoking it")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m.snapshot.Capabilities.TUNAuthorized = false
	m.layout()
	if m.network.Focus != "ports.cancel" || hasAction(m.targets, "tun.revoke") {
		t.Fatal("permission change left focus on a missing action")
	}
	icon := findTarget(t, m, layout.TooltipPrefix+"tun.grant")
	m, _ = update(m, tea.MouseMotionMsg{X: icon.X, Y: icon.Y})
	m, _ = update(m, m.tooltip.generation)
	if !strings.Contains(ansi.Strip(m.screen), "CAP_NET_ADMIN") || m.form != "" {
		t.Fatal("network permission must also be explained before first use")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m.snapshot.Generation = "different-settings"
	m.activateNetwork("tun.enable")
	if m.form != "" || m.network.Step != "load-error" || b.attempts != 0 || m.busy {
		t.Fatal("stale settings must be reloaded before opening a host confirmation")
	}
}

func TestTUNSettingsKeepMihomoValuesInBothLanguages(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		t.Run(lang, func(t *testing.T) {
			m, _ := tunEditorModel(t, mihomo.TUNSettings{})
			defer m.stopRuntime()
			m.locale = i18n.New(lang)
			m.layout()
			for key, values := range map[string][]string{
				"stack":    {"mips", "mixed", "system", "gvisor"},
				"dns-mode": {"", "disabled", "native", "hijack"},
			} {
				for _, value := range values {
					id := "tun.field." + key + "." + value
					want := value
					if value == "" {
						want = "auto"
					}
					face := settingsPaintedTarget(t, m.screen, m.targets, id)
					if !strings.Contains(face, want) || !strings.Contains(m.tr("tun.field."+key+".tooltip"), want) {
						t.Errorf("%s: expected %q on the segment and in its help, got %q", id, want, face)
					}
				}
			}
			for _, id := range []string{"stack.gvisor", "dns-mode.native", "strict-route", "dns-hijack"} {
				m, _ = clickTarget(t, m, "tun.field."+id)
			}
			m.network.Textarea("tun.field.dns-hijack").SetValue("")
			m, _ = clickTarget(t, m, "ports.save")
			for _, want := range []string{"(mips) → gvisor", "auto → native", "(false) → true", "(any:53) → []"} {
				if !strings.Contains(ansi.Strip(m.screen), want) {
					t.Errorf("review is missing %q", want)
				}
			}
		})
	}
}

func TestTUNDNSModeIsOneInlineTabStop(t *testing.T) {
	m, _ := tunEditorModel(t, mihomo.TUNSettings{DNSMode: "disabled"})
	defer m.stopRuntime()
	m, _ = clickTarget(t, m, "tun.field.dns-hijack")
	m, _ = update(m, shiftTab(), special(tea.KeyRight))
	if m.network.Focus != "tun.field.dns-mode.native" || m.network.Changed() {
		t.Fatal("moving between DNS options should not select one")
	}
	for _, size := range [][2]int{{80, 24}, {40, 16}, {24, 16}, {120, 32}, {160, 45}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertScreen(t, m, size[0], size[1])
		if !hasAction(m.targets, m.network.Focus) || m.menu.IsOpen() || m.network.Changed() {
			t.Fatalf("lost focused DNS mode at %v", size)
		}
	}
	m, _ = update(m, special(tea.KeyTab), shiftTab())
	if m.network.Focus != "tun.field.dns-mode.disabled" {
		t.Fatal("Tab must return to the selected DNS mode")
	}
	m, _ = update(m, special(tea.KeyRight), special(tea.KeySpace))
	if m.network.TUN.Settings.DNSMode != "native" {
		t.Fatal("Space did not select native")
	}
	m, _ = clickTarget(t, m, "tun.field.dns-mode.hijack")
	if m.network.TUN.Settings.DNSMode != "hijack" {
		t.Fatal("click did not select hijack")
	}
	m, _ = clickTarget(t, m, "tun.field.dns-mode.")
	if m.network.TUN.Settings.DNSMode != "" {
		t.Fatal("the unset segment should clear dns-mode")
	}
	m, _ = clickTarget(t, m, "ports.save")
	if !strings.Contains(ansi.Strip(m.screen), "disabled → auto") {
		t.Fatal("review did not show the DNS mode change")
	}
}

func TestTUNListsGrowWrapAndScrollWithoutLosingEntries(t *testing.T) {
	for _, tc := range []struct {
		field, item      string
		minRows, maxRows int
	}{
		{"dns-hijack", "tcp://[2001:db8::1]:53", 1, 4},
		{"route-exclude-address", "2001:db8:1234:5678::/64", 3, 6},
	} {
		t.Run(tc.field, func(t *testing.T) {
			m, b := tunEditorModel(t, mihomo.TUNSettings{})
			defer m.stopRuntime()
			id := "tun.field." + tc.field
			area := m.network.Textarea(id)
			if area.Height() != tc.minRows || findTarget(t, m, id).H != tc.minRows+2 {
				t.Fatalf("initial visible rows = %d", area.Height())
			}
			m, _ = clickTarget(t, m, id)
			if area.Height() != tc.minRows || !strings.Contains(m.contextHelp(), "F1") {
				t.Fatal("focus must leave height stable and show editing hints")
			}
			area.SelectAll()
			m, _ = update(m, paste(tc.item+", "+tc.item+",\r\n"+tc.item+"，"+tc.item))
			if area.Value() != strings.TrimSpace(strings.Repeat(tc.item+"\n", 4)) || area.Height() != 4 {
				t.Fatalf("expected four visible rows after paste: %d %q", area.Height(), area.Value())
			}
			for range 4 {
				m, _ = update(m, special(tea.KeyEnter), paste(tc.item))
			}
			if area.LineCount() != 8 || area.Height() != tc.maxRows || area.ScrollYOffset() == 0 {
				t.Fatalf("entry count, viewport height or offset = %d/%d/%d", area.LineCount(), area.Height(), area.ScrollYOffset())
			}
			content := area.Value()
			hit := findTarget(t, m, id)
			wheel := tea.MouseWheelMsg{X: hit.X + 2, Y: hit.Y + 1, Button: tea.MouseWheelUp}
			offset := area.ScrollYOffset()
			m, _ = update(m, wheel)
			if area.ScrollYOffset() >= offset {
				t.Fatal("wheel did not scroll the focused list")
			}
			wheel.Button = tea.MouseWheelDown
			m, _ = update(m, wheel)
			if area.ScrollYOffset() != offset || area.Value() != content {
				t.Fatal("wheel did not return to the last entry")
			}
			m, _ = update(m, special(tea.KeyPgUp), special(tea.KeyPgUp))
			if area.ScrollYOffset() != 0 || m.network.Focus != id {
				t.Fatal("Page Up did not scroll within the list")
			}
			for _, size := range [][2]int{{80, 24}, {40, 16}, {24, 16}, {120, 32}, {160, 45}} {
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				assertScreen(t, m, size[0], size[1])
				if m.network.Focus != id || area.Value() != content || !hasAction(m.targets, id) {
					t.Fatalf("lost list or focus at %v", size)
				}
			}
			area.SelectAll()
			m, _ = update(m, paste(tc.item))
			if area.Height() != tc.minRows || area.ScrollYOffset() != 0 || area.Value() != tc.item {
				t.Fatal("replacing the list left stale height or viewport offset")
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 22})
			if tc.minRows == 1 && area.Height() <= 1 {
				t.Fatal("soft wrap did not expand the input")
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
			m, _ = clickTarget(t, m, "ports.save")
			if m.network.Step != "review" || !slices.Equal(m.network.TUN.Settings.Value(tc.field).([]string), []string{tc.item}) || b.attempts != 0 {
				t.Fatal("resizing or entering review changed the list")
			}
		})
	}
}

func TestTUNListIssueShowsPhysicalLineByItsField(t *testing.T) {
	for _, tc := range []struct{ field, valid string }{
		{"dns-hijack", "any:53"}, {"route-exclude-address", "192.0.2.0/24"},
	} {
		m, b := tunEditorModel(t, mihomo.TUNSettings{})
		defer m.stopRuntime()
		m.locale = i18n.New(i18n.Chinese)
		id := "tun.field." + tc.field
		m, _ = clickTarget(t, m, id)
		area := m.network.Textarea(id)
		area.SelectAll()
		m, _ = update(m, paste(tc.valid+"\n\ninvalid"))
		m, _ = clickTarget(t, m, "ports.save")
		want := m.tr(id+".invalid", 3)
		if m.network.Step != "edit" || m.network.Focus != id || m.network.Problem != want || b.attempts != 0 {
			t.Fatalf("incorrect list validation after a blank line: %s", m.network.Problem)
		}
		r := findTarget(t, m, id)
		lines := strings.Split(ansi.Strip(m.screen), "\n")
		if !strings.Contains(lines[r.Y+r.H], "第 3 行") || strings.Count(ansi.Strip(m.screen), "第 3 行") != 1 {
			t.Fatalf("the line-specific error should appear once, under the input:\n%s", ansi.Strip(m.screen))
		}
		area.SelectAll()
		m, _ = update(m, paste(tc.valid))
		if m.network.Problem != "" || strings.Contains(ansi.Strip(m.screen), "第 3 行") {
			t.Fatal("stale error after editing a list")
		}
	}
}

func TestTUNListIssueRevealsWrappedRowAboveViewport(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	const id = "tun.field.route-exclude-address"
	m, _ = clickTarget(t, m, id)
	area := m.network.Textarea(id)
	const long = "2001:0db8:0000:0000:0000:0000:0000:0000/32"
	entries := strings.Repeat(long+"\n", 3) + "bad-cidr\n" + strings.Repeat("10.0.0.0/8\n", 10)
	m, _ = update(m, paste(entries))
	if area.ScrollYOffset() < area.Height() || strings.Contains(ansi.Strip(m.screen), "bad-cidr") {
		t.Fatal("fixture did not scroll the invalid entry out of view")
	}
	m, _ = clickTarget(t, m, "ports.save")
	if area.Line() != 3 || area.Value() != entries || !strings.Contains(ansi.Strip(m.screen), "bad-cidr") ||
		m.network.Problem != m.tr(id+".invalid", 4) || b.attempts != 0 {
		t.Fatalf("invalid row was not revealed intact: %d, %s", area.Line(), m.network.Problem)
	}
}
