package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestCustomizationDiagnosticsShowSourceAndPolicyWithoutValues(t *testing.T) {
	_, report, err := mihomo.BuildWithReport(mihomo.BuildOptions{
		Base:           []byte("mode: rule\ndns: {nameserver: [https://never-render-upstream.example/dns-query]}"),
		GlobalOverride: []byte("secret: never-render-this\nipv6: false\ndns: {default-nameserver: null}"),
		Overrides:      []byte("dns: {enable: false, nameserver: null}\ntun: {enable: false, mtu: 9000}"),
		Secret:         "never-render-that", TUN: true, TUNSettings: mihomo.TUNSettings{MTU: 1500},
	})
	testutil.NoError(t, err)
	for _, width := range []int{80, 132} {
		m, b := customizationFixtureModel(t)
		m.locale = i18n.New(i18n.Chinese)
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 28})
		m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
		c := &m.profileDialogs.customization
		c.Draft.View = report
		c.Inline.Stale = true
		m.layout()
		m = enterAggregatePreview(t, m)
		m, _ = clickTarget(t, m, overrides.PreviewPrefix+"diagnostics")
		text := ansi.Strip(m.View().Content)
		if strings.Contains(text, "never-render") || strings.Contains(text, "1.1.1.1") || strings.Contains(text, "8.8.8.8") {
			t.Fatal("configuration value leaked into diagnostics")
		}
		for _, want := range []string{
			"dns.enable · 订阅覆写 → TUN 强制开启", "ipv6 · 全局覆写 → 客户端设置",
			"tun.enable · 订阅覆写 → 虚拟网卡开关", "tun.mtu · 订阅覆写 → 实例设置 (1500)",
			"secret · 全局覆写 → 客户端设置",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("width %d: missing %q in diagnostics: %s", width, want, text)
			}
		}
		m, _ = clickTarget(t, m, overrides.PreviewPrefix+"tun")
		preview := m.overrideView().TUNPreview()
		if !strings.Contains(preview, "tun.enable = true  ·  虚拟网卡开关") ||
			!strings.Contains(preview, "tun.mtu = 1500  ·  实例设置") || strings.Contains(preview, "never-render") {
			t.Fatalf("missing effective TUN sources at %d: %s", width, preview)
		}
		m.locale = i18n.New(i18n.English)
		if english := m.overrideView().Diagnostics(); !strings.Contains(english, "tun.enable · Profile YAML → TUN switch") ||
			!strings.Contains(english, "dns.enable · Profile YAML → Required by TUN") {
			t.Fatal("English diagnostics lost the distinction between a default and a forced setting")
		}
	}
}

func TestCustomizationDiagnosticsTUNAutomaticAndAdvancedValues(t *testing.T) {
	_, report, err := mihomo.BuildWithReport(mihomo.BuildOptions{
		Base:           []byte("mode: rule"),
		Secret:         "fixture",
		GlobalOverride: []byte("tun: {mtu: 9182, stack: Mips, inet4-route-exclude-address: [192.0.2.0/24]}"),
		Overrides:      []byte("tun: {device: IgnoredDevice, dns-mode: native, strict-route: false, iproute2-table-index: 2541}"),
	})
	testutil.NoError(t, err)
	m, _ := customizationFixtureModel(t)
	defer m.stopRuntime()
	m.profileDialogs.customization.Draft.View = report
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		m.locale = i18n.New(lang)
		v := m.overrideView()
		preview, diagnostics := v.TUNPreview(), v.Diagnostics()
		if !strings.Contains(preview, "tun.stack = "+m.tr("tun.settings.coreDefault")+" (mips)") ||
			!strings.Contains(preview, "tun.strict-route = "+m.tr("tun.settings.coreDefault")+" (false)") {
			t.Fatalf("preview failed to identify omitted fields: %s", preview)
		}
		for path, item := range map[string]struct{ value, origin string }{
			"tun.device":   {m.tr("tun.settings.coreDefault"), "customization.origin.profile"},
			"tun.mtu":      {m.tr("tun.settings.coreDefault"), "customization.origin.global"},
			"tun.dns-mode": {"auto", "customization.origin.profile"},
		} {
			if !strings.Contains(preview, path+" = "+item.value+"  ·  "+m.tr("tun.settings.source")) ||
				!strings.Contains(diagnostics, m.tr("customization.managed_tun_field", path, m.tr(item.origin), item.value)) {
				t.Fatalf("missing automatic value for %s in %s:\n%s\n%s", path, lang, preview, diagnostics)
			}
		}
		if !strings.Contains(preview, "tun.iproute2-table-index = 2541  ·  "+m.tr("customization.origin.profile")) ||
			!strings.Contains(diagnostics, m.tr("customization.managed_tun_exclude", "tun.inet4-route-exclude-address", m.tr("customization.origin.global"))) {
			t.Fatalf("missing advanced value or ignored legacy route in %s:\n%s\n%s", lang, preview, diagnostics)
		}
		for _, hidden := range []string{"IgnoredDevice", "9182", "192.0.2.0/24"} {
			if strings.Contains(preview+diagnostics, hidden) {
				t.Errorf("%s exposed an ignored setting: %s", lang, hidden)
			}
		}
		if strings.Contains(diagnostics, "tun.stack") || strings.Contains(diagnostics, "tun.strict-route") {
			t.Errorf("%s warned about settings matching the defaults: %s", lang, diagnostics)
		}
	}
}
