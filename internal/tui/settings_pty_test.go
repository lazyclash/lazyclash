package tui

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// TestSettingsPTYFixture runs the real TUI using only an opt-in memory backend.
// Setting writes and port reads are observed without storage or services.
func TestSettingsPTYFixture(t *testing.T) {
	runSettingsPTY(t, false)
}

// A separate entry point prevents older --binary fixtures without the fake
// resolver from accepting the driver's lookup keystrokes.
func TestSettingsDNSPTYFixture(t *testing.T) {
	runSettingsPTY(t, true)
}

func runSettingsPTY(t *testing.T, dns bool) {
	report := ptyReportPath(t, "SETTINGS")
	b := &settingsPTYBackend{
		coreSettings:    mihomo.DefaultGeneralSettings(),
		runtimeSettings: app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097, AccessRules: mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs}},
		customizationFixtureBackend: &customizationFixtureBackend{
			saved: app.ProfileCustomization{HasGlobalOverride: true, GlobalOverrideEnabled: true, GlobalOverride: []byte("tcp-concurrent: true\n")},
			fakeBackend: &fakeBackend{snapshot: app.Snapshot{
				Installed: true, ConfigReady: true, HasRun: true,
				Version: "v1.19.33", RunningVersion: "v1.19.33", MixedPort: 7897, Controller: "127.0.0.1:9097",
				ControlSocket: "/home/example/.local/share/lazyclash/installation/runtime/control.sock",
				Applied:       "settings-pty", AppliedName: "Settings preview", Generation: "settings-pty-generation",
				Service:      service.Status{Active: true, State: "active", Enabled: true, EnableState: "enabled", Linger: true, LingerKnown: true, PID: 4242},
				Mode:         app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
				Capabilities: app.Capabilities{Backend: service.SystemdBackend, Autostart: app.Capability{Supported: true}, Scope: "user", Runtime: app.Capability{Supported: true}},
			}}},
	}
	b.geoInventory = func(ctx context.Context) ([]app.GeoFile, error) {
		return []app.GeoFile{
			{Filename: "geoip.metadb", Size: 6 << 20, DefaultSource: true, State: app.GeoReady},
			{Filename: "GeoSite.dat", Size: 4 << 20, DefaultSource: true, State: app.GeoReady},
			{Filename: "GeoIP.dat", DefaultSource: true, State: app.GeoMissing},
			{Filename: "ASN.mmdb", DefaultSource: true, State: app.GeoMissing},
		}, ctx.Err()
	}
	if dns {
		b.dnsOverride = mihomo.DNSOverride{
			Enabled: true, EnhancedMode: "fake-ip", Nameservers: "192.0.2.53\n192.0.2.54",
			Bootstrap: "192.0.2.1", ProxyDNS: "192.0.2.2",
		}
		testutil.NoError(t, b.dnsOverride.SetRoutes([]mihomo.DNSRoute{
			{Domain: "lab.example", Real: true, Servers: "192.0.2.8", Interface: "wg0"},
			{Domain: "+.dev.example", Servers: "https://resolver.example/dns-query?token=qa-canary"},
			{Domain: "nas.example", Real: true},
		}))
		b.snapshot.DNSDomains = []string{"lab.example", "+.dev.example", "base.example"}
		b.snapshot.DNSPolicies = []mihomo.DNSPolicySummary{
			{Domain: "lab.example", Real: true, RealSource: "instance", ServerCount: 1, ServerSource: "instance"},
			{Domain: "+.dev.example", ServerCount: 1, ServerSource: "instance"},
			{Domain: "base.example", ServerCount: 2, ServerSource: "global"},
			{Domain: "nas.example", Real: true, RealSource: "instance"},
		}
	}
	if os.Getenv("LAZYCLASH_SETTINGS_PTY_TUN") == "1" {
		b.snapshot.TUN, b.snapshot.TUNActual = true, new(true)
		b.snapshot.Capabilities.TUNScope = "uid"
		b.snapshot.Capabilities.TUNAuthorized = true
	}
	b.getControlSecret = func(ctx context.Context, _ app.RuntimeSettings) (string, error) {
		return "example-api-key", ctx.Err()
	}
	language := ptyLanguage("SETTINGS")
	b.preferences.Language = language
	if dns {
		if b.snapshot.TUN {
			b.snapshot.Service.StartTimestampMonotonic = 1
			b.snapshot.Source = app.ConfigSource{
				Installation: "settings-pty", Generation: b.snapshot.Generation,
				PID: b.snapshot.Service.PID, Started: 1,
			}
		}
		want := b.snapshot.Source
		b.probeDNSIPv4 = func(name string, source app.ConfigSource) (app.DNSProbeResult, app.DNSProbeResult) {
			b.mu.Lock()
			defer b.mu.Unlock()
			if source != want {
				t.Error("DNS lookup used the wrong core snapshot")
			}
			b.dnsLookups = append(b.dnsLookups, name)
			system := app.DNSProbeResult{Status: "ok", Answer: "192.0.2.11, 192.0.2.12", Elapsed: 17 * time.Millisecond}
			if want != (app.ConfigSource{}) {
				// A withdrawn answer must never reach the terminal, even briefly.
				return system, app.DNSProbeResult{Status: "discarded", Answer: "198.51.100.99", Elapsed: 987 * time.Millisecond}
			}
			return system, app.DNSProbeResult{Status: "skipped"}
		}
	}
	testutil.NoError(t, Run(context.Background(), b, b))
	b.mu.Lock()
	saved := b.preferences
	coreChanges := b.coreChanges
	authCounts := b.authCounts
	bindAddress := b.runtimeSettings.BindAddress
	dnsSaves := b.dnsSaves
	dnsLookups := b.dnsLookups
	b.mu.Unlock()
	writePTYReport(t, report, map[string]any{
		"language_saves": b.languages.Load(), "hint_saves": b.hints.Load(), "port_reads": b.portReads.Load(),
		"service_changes": b.controls.Load(), "mode_changes": b.modes.Load(), "port_applies": b.portApplies.Load(),
		"log_streams": b.logStreams.Load(),
		"language":    saved.Language, "hints_hidden": saved.HideKeyHints,
		"scrollbar_saves": b.scrollbars.Load(), "scrollbars_hidden": saved.HideScrollbars,
		"theme_saves": b.themes.Load(), "theme": saved.Theme,
		"icon_saves": b.icons.Load(), "icon_style": saved.IconStyle,
		"core_changes":    coreChanges,
		"override_writes": b.overrideWrites,
		"auth_changes":    authCounts,
		"bind_address":    bindAddress,
		"dns_saves":       dnsSaves,
		"dns_lookups":     dnsLookups,
	})
}

type settingsPTYBackend struct {
	*customizationFixtureBackend
	mu                                                      sync.Mutex
	preferences                                             prefs.Values
	coreSettings                                            mihomo.GeneralSettings
	runtimeSettings                                         app.RuntimeSettings
	coreChanges                                             [][2]string
	dnsOverride                                             mihomo.DNSOverride
	dnsSaves                                                []bool
	dnsLookups                                              []string
	authUsers, pendingAuthUsers                             []app.ProxyAuthUser
	authCounts                                              []int
	languages, hints, themes, icons, portReads, portApplies atomic.Int64
	controls, modes, scrollbars                             atomic.Int64
	logStreams                                              atomic.Int64
}

func (b *settingsPTYBackend) Snapshot(ctx context.Context) (app.Snapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	snapshot, err := b.fakeBackend.Snapshot(ctx)
	snapshot.CoreSettings = b.coreSettings
	snapshot.DNSOverride = b.dnsOverride
	snapshot.RuntimeSettings = b.runtimeSettings
	return snapshot, err
}

func (b *settingsPTYBackend) SetCoreSetting(ctx context.Context, key, value string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	settings, err := b.coreSettings.With(key, value)
	if err != nil {
		return err
	}
	b.coreSettings = settings
	b.coreChanges = append(b.coreChanges, [2]string{key, value})
	return nil
}

func (b *settingsPTYBackend) SaveOverrideEdit(ctx context.Context, edit app.OverrideEdit, confirm *app.CoreRestartConfirmation) (*app.CoreRestartConfirmation, error) {
	if confirm == nil {
		changed, err := mihomo.ConfigTCPListenerPolicyChanged(edit.Document.Bytes, edit.Text)
		if err != nil {
			return nil, err
		}
		if changed {
			return &app.CoreRestartConfirmation{}, nil
		}
	}
	return b.customizationFixtureBackend.SaveOverrideEdit(ctx, edit, confirm)
}

func (b *settingsPTYBackend) SaveCoreSettings(ctx context.Context, edit app.CoreSettingsEdit, confirm *app.CoreRestartConfirmation) (*app.CoreRestartConfirmation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if edit.IPv6 != "" {
		if b.snapshot.TUN && confirm == nil {
			return &app.CoreRestartConfirmation{}, nil
		}
		next, err := b.coreSettings.With("ipv6", edit.IPv6)
		if err == nil {
			b.coreSettings = next
			b.coreChanges = append(b.coreChanges, [2]string{"ipv6", edit.IPv6})
		}
		return nil, err
	}
	if edit.DNS != nil {
		next, err := edit.DNS.Normalize()
		if err != nil {
			return nil, err
		}
		b.dnsOverride = next
		b.dnsSaves = append(b.dnsSaves, next.Enabled)
		return nil, nil
	}
	if os.Getenv("LAZYCLASH_SETTINGS_PTY_GEO_RESTART") == "1" && confirm == nil {
		return &app.CoreRestartConfirmation{}, nil
	}
	prev := b.coreSettings
	next, err := prev.WithGeoSchedule(*edit.Geo)
	if err != nil {
		return nil, err
	}
	for _, change := range [][3]string{
		{"geo-auto-update", prev.GeoAutoUpdate, next.GeoAutoUpdate},
		{"geo-update-interval", prev.GeoUpdateInterval, next.GeoUpdateInterval},
	} {
		if change[1] != change[2] {
			b.coreChanges = append(b.coreChanges, [2]string{change[0], change[2]})
		}
	}
	b.coreSettings = next
	return nil, nil
}

func (b *settingsPTYBackend) ReadPreferences(ctx context.Context) (prefs.Values, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.preferences, ctx.Err()
}

func (b *settingsPTYBackend) SaveLanguagePreference(ctx context.Context, language string) error {
	b.languages.Add(1)
	timer := time.NewTimer(700 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
	}
	b.mu.Lock()
	b.preferences.Language = language
	b.mu.Unlock()
	return ctx.Err()
}

func (b *settingsPTYBackend) SaveStartPagePreference(ctx context.Context, page string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	b.preferences.StartPage = page
	return nil
}

func (b *settingsPTYBackend) SaveKeyHintsPreference(ctx context.Context, hidden bool) error {
	attempt := b.hints.Add(1)
	if os.Getenv("LAZYCLASH_SETTINGS_PTY_SWITCHES") == "1" && attempt == 1 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
			return errors.New("fixture preference write failed")
		}
	}
	b.mu.Lock()
	b.preferences.HideKeyHints = hidden
	b.mu.Unlock()
	return ctx.Err()
}

func (b *settingsPTYBackend) SaveScrollbarsPreference(ctx context.Context, hidden bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.preferences.HideScrollbars = hidden
	b.scrollbars.Add(1)
	return ctx.Err()
}

func (b *settingsPTYBackend) SaveThemePreference(ctx context.Context, theme string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.preferences.Theme = theme
	b.themes.Add(1)
	return ctx.Err()
}

func (b *settingsPTYBackend) SaveIconStylePreference(ctx context.Context, style string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.preferences.IconStyle = style
	b.icons.Add(1)
	return ctx.Err()
}

func (b *settingsPTYBackend) Runtime(ctx context.Context) (app.RuntimeSnapshot, error) {
	return app.RuntimeSnapshot{State: "ready", Service: b.snapshot.Service, RunningVersion: b.snapshot.RunningVersion,
		Generation: b.snapshot.Source.Generation}, ctx.Err()
}

func (b *settingsPTYBackend) BindAddressOptions(context.Context) []app.BindAddressOption {
	if os.Getenv("LAZYCLASH_SETTINGS_PTY_NO_BIND_IPS") == "1" {
		return nil
	}
	return []app.BindAddressOption{
		{Address: "192.0.2.20", Interface: "eth0"},
		{Address: "[2001:db8:1234:5678:abcd:1234:5678:1979]", Interface: "eth0"},
	}
}

func (b *settingsPTYBackend) GetRuntimeSettings(ctx context.Context) (app.RuntimeSettings, error) {
	b.portReads.Add(1)
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.runtimeSettings, ctx.Err()
}

func (b *settingsPTYBackend) GetProxyAuth(ctx context.Context) (app.ProxyAuthSettings, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	saved := app.ProxyAuthSettings{SkipAuthPrefixes: b.runtimeSettings.SkipAuthPrefixes}
	for _, user := range b.authUsers {
		saved.Usernames = append(saved.Usernames, user.Username)
	}
	return saved, ctx.Err()
}

func (b *settingsPTYBackend) GetProxyAuthEditor(ctx context.Context, _ app.RuntimeSettings, _ string) (app.ProxyAuthSettings, map[string]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	saved := app.ProxyAuthSettings{SkipAuthPrefixes: b.runtimeSettings.SkipAuthPrefixes}
	passwords := make(map[string]string)
	for _, user := range b.authUsers {
		saved.Usernames = append(saved.Usernames, user.Username)
		passwords[user.Username] = user.Password
	}
	return saved, passwords, ctx.Err()
}

func (b *settingsPTYBackend) GetProxyAddress(ctx context.Context, original app.ProxyAuthSettings, username string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, user := range b.authUsers {
		if username == user.Username && slices.Contains(original.Usernames, username) {
			return b.runtimeSettings.ProxyAddress(url.UserPassword(username, user.Password).String()), ctx.Err()
		}
	}
	return "", errors.New("account is no longer available")
}

func (b *settingsPTYBackend) PrepareProxyAuthRules(ctx context.Context, original app.ProxyAuthSettings, users []app.ProxyAuthUser, prefixes string) (app.RuntimeSettingsPlan, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	proposed := make([]app.ProxyAuthUser, len(users))
	names := make([]string, len(users))
	hasPassword := false
	for i, user := range users {
		names[i] = user.Username
		hasPassword = hasPassword || user.Password != ""
		if user.Password == "" {
			for _, saved := range b.authUsers {
				if user.OriginalUsername == saved.Username {
					user.Password = saved.Password
					break
				}
			}
		}
		proposed[i] = user
	}
	next := b.runtimeSettings
	next.ProxyUserCount = len(names)
	next.SkipAuthPrefixes = prefixes
	plan, err := b.fakeBackend.PrepareRuntimeSettingsEdit(ctx, b.runtimeSettings, next)
	if err == nil {
		plan.Changed = hasPassword || !slices.Equal(original.Usernames, names) || prefixes != original.SkipAuthPrefixes
		b.pendingAuthUsers = proposed
	}
	return plan, err
}

func (b *settingsPTYBackend) PrepareRuntimeSettingsEdit(ctx context.Context, current, settings app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pendingAuthUsers = nil
	return b.fakeBackend.PrepareRuntimeSettingsEdit(ctx, current, settings)
}

func (b *settingsPTYBackend) SaveRuntimeSettingsEdit(ctx context.Context, current, settings app.RuntimeSettings) (app.RuntimeSettingsPlan, *app.RuntimeSettingsResult, error) {
	return fakeSaveRuntimeSettings(ctx, b, current, settings)
}

func (b *settingsPTYBackend) ApplyRuntimeSettings(ctx context.Context, plan app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	result, err := b.fakeBackend.ApplyRuntimeSettings(ctx, plan)
	if err == nil {
		b.runtimeSettings = result.Settings
		b.snapshot.Controller, b.snapshot.MixedPort = result.Controller, result.Settings.MixedPort
		if b.pendingAuthUsers != nil {
			b.authUsers, b.pendingAuthUsers = b.pendingAuthUsers, nil
			b.authCounts = append(b.authCounts, len(b.authUsers))
		} else {
			b.portApplies.Add(1)
		}
	}
	return result, err
}

func (b *settingsPTYBackend) Control(ctx context.Context, _ string) error {
	b.controls.Add(1)
	return ctx.Err()
}

func (b *settingsPTYBackend) SetAutostart(ctx context.Context, _ bool) error {
	b.controls.Add(1)
	return ctx.Err()
}

func (b *settingsPTYBackend) SetObservedTUN(ctx context.Context, _ bool, _ app.TUNReview) error {
	b.controls.Add(1)
	return ctx.Err()
}

func (b *settingsPTYBackend) SetMode(ctx context.Context, _ string) error {
	b.modes.Add(1)
	return ctx.Err()
}

func (b *settingsPTYBackend) StreamLogs(ctx context.Context, emit func(controller.LogEntry)) error {
	b.logStreams.Add(1)
	emit(controller.LogEntry{Level: "info", Message: "settings-pty readonly log"})
	<-ctx.Done()
	return ctx.Err()
}

func (b *settingsPTYBackend) StreamRuntime(ctx context.Context, emit func(app.RuntimeEvent)) error {
	// Heartbeats identify the same installation as the DNS snapshot.
	return streamRuntimeFixture(ctx, b, func(event app.RuntimeEvent) {
		event.Installation = b.snapshot.Source.Installation
		emit(event)
	})
}
