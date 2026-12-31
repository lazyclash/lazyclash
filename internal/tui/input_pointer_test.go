package tui

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func dragText(m Model, from, to image.Point) Model {
	next, _ := update(m, tea.MouseClickMsg{X: from.X, Y: from.Y, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: to.X, Y: to.Y, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: to.X, Y: to.Y, Button: tea.MouseLeft})
	return next
}

func TestInputClickAcrossEditors(t *testing.T) {
	for _, scenario := range []string{
		"search-connections", "search-rules", "search-logs", "search-providers",
		"website-address", "advanced-agent", "editor-command", "profile-url", "generic-form", "masked-form",
		"rename-form", "create-name", "create-description", "create-source", "create-user-agent",
		"ports-mixed", "ports-controller", "wizard-local", "wizard-version", "wizard-prefix", "inline-local", "inline-version",
	} {
		t.Run(scenario, func(t *testing.T) {
			m, id, writes := inputFieldsScenario(t, scenario, i18n.Chinese)
			defer func() { m.stopRuntime(); m.rules.Stop(); m.providers.Stop() }()
			_, focused, active := m.activeInputField()
			if !active || id != focused {
				t.Fatalf("expected an active %q, got %q", id, focused)
			}
			const value = "a中bc"
			m, _ = update(m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl}, paste(value))
			hit := findTarget(t, m, id)
			start := hit.InputOrigin()
			// Both cells of a wide character refer to its leading boundary.
			m, _ = update(m, tea.MouseClickMsg{X: start.X + 2, Y: start.Y, Button: tea.MouseLeft})
			input, _, active := m.activeInputField()
			if !active || input.Position() != 1 || input.Value() != value || writes.Load() != 0 {
				t.Fatalf("click on wide character did not preserve the draft and place the caret in %s", id)
			}
			if cursor := m.View().Cursor; cursor == nil || cursor.X != start.X+1 || cursor.Y != start.Y {
				t.Fatalf("caret after click = %v, start = %v", cursor, start)
			}
			if scenario == "masked-form" && strings.Contains(ansi.Strip(m.View().Content), value) {
				t.Fatal("click revealed masked text")
			}
		})
	}
}

func TestInputMouseKeepsPortEditable(t *testing.T) {
	m, id, writes := inputFieldsScenario(t, "ports-mixed", i18n.Chinese)
	defer m.stopRuntime()
	m.network.Mixed.SetValue("47897")
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	p := findTarget(t, m, id).InputOrigin()
	at := p.Add(image.Pt(1, 0))
	m = dragText(m, at, at)
	m = dragText(m, at, at)
	if m.network.Mixed.Position() != 1 || m.View().Cursor == nil {
		t.Fatal("double click moved or hid the caret")
	}
	toggle := findTarget(t, m, id+".toggle")
	m = dragText(m, p.Add(image.Pt(2, 0)), image.Pt(toggle.X, toggle.Y))
	if m.network.Focus != id || m.network.Field(id) == nil || m.network.Mixed.Position() != 2 || m.View().Cursor == nil {
		t.Fatal("dragging over a switch changed focus, moved the caret or toggled the port")
	}
	m = assertCtrlCOnlyWarns(t, m)
	if m.ctrlQuit.hint != ctrlCDiscardHint || m.network.Mixed.Value() != "47897" {
		t.Fatal("Ctrl+C after a drag did not warn about the unsaved port")
	}
	m, _ = update(m, tea.MouseClickMsg{X: p.X, Y: p.Y, Button: tea.MouseRight})
	if m.View().MouseMode != tea.MouseModeAllMotion || m.View().Cursor == nil {
		t.Fatal("right click interrupted editing")
	}
	m, _ = update(m, special(tea.KeyBackspace), paste("1"))
	if m.network.Mixed.Value() != "41897" || writes.Load() != 0 {
		t.Fatal("keyboard editing and paste did not resume at the original caret")
	}
}

func TestInputMouseScrollAndGraphemes(t *testing.T) {
	m, id, _ := inputFieldsScenario(t, "generic-form", i18n.English)
	defer m.stopRuntime()
	prefix := strings.Repeat("xyz", 54)
	m.input.SetValue(prefix + "e\u0301中文tail")
	m.input.CursorEnd()
	m.layout()
	p := findTarget(t, m, id).InputOrigin()
	cursor := m.View().Cursor
	if cursor == nil {
		t.Fatal("missing cursor")
	}
	// Click just after the composed character, in the second cell of 中.
	m, _ = update(m, tea.MouseClickMsg{X: cursor.X - 7, Y: p.Y, Button: tea.MouseLeft}, paste("!"))
	if got := m.input.Value(); got != prefix+"e\u0301!中文tail" {
		t.Fatalf("editing a scrolled field split a grapheme: %q", got)
	}
}

func TestNetworkTextareaMouseSelection(t *testing.T) {
	m := bypassConfigModel(t, hostTUNBackend())
	defer m.stopRuntime()
	const id = network.BypassField
	m.network.Textarea(id).SetValue("a中文\nsecond.test")
	m.layout()
	p := findTarget(t, m, id).InputOrigin()
	m = dragText(m, p.Add(image.Pt(1, 0)), p.Add(image.Pt(6, 1)))
	if got := m.network.Textarea(id).SelectedText(); got != "中文\nsecond" || m.textareaDrag != "" {
		t.Fatalf("network selection = %q, dragging=%q", got, m.textareaDrag)
	}
	if m.network.Textarea(id).KeyMap.CopySelection.Enabled() {
		t.Fatal("textarea has a host clipboard shortcut")
	}
	m = assertCtrlCOnlyWarns(t, m)
	if m.ctrlQuit.hint == "" || m.network.Textarea(id).SelectedText() != "中文\nsecond" {
		t.Fatal("Ctrl+C did not preserve the selection while warning about exit")
	}
	m, _ = update(m, tea.MouseClickMsg{X: p.X, Y: p.Y, Button: tea.MouseRight})
	if m.View().MouseMode != tea.MouseModeAllMotion || !m.network.Open {
		t.Fatal("right click interrupted textarea editing")
	}
	m, _ = update(m, paste("bc"))
	if got := m.network.Textarea(id).Value(); got != "abc.test" {
		t.Fatalf("paste over selection left %q", got)
	}
}

func TestInputMouseSelectionInOverrideText(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	defer m.stopRuntime()
	m.openCustomizationMenu(t)
	m.openCustomizationInput("add-outbound", "")
	m, _ = update(m, paste("first\n第二行"))
	hit := findTarget(t, m, customText)
	start := image.Pt(hit.X+2, hit.Y+1)
	m = dragText(m, start.Add(image.Pt(4, 1)), start.Add(image.Pt(2, 0)))
	if got := m.profileDialogs.customization.Text.SelectedText(); got != "rst\n第二" {
		t.Fatalf("backwards multiline selection = %q", got)
	}
	m, _ = update(m, paste("X"))
	if got := m.profileDialogs.customization.Text.Value(); got != "fiX行" {
		t.Fatalf("paste over reverse selection left %q", got)
	}
}

func TestInputClickInCompactEditors(t *testing.T) {
	check := func(t *testing.T, m Model, id string) {
		t.Helper()
		p := findTarget(t, m, id).InputOrigin()
		m, _ = update(m, tea.MouseClickMsg{X: p.X + 1, Y: p.Y, Button: tea.MouseLeft})
		input, activeID, ok := m.activeInputField()
		if !ok || activeID != id || input.Position() != 1 || m.View().Cursor == nil {
			t.Fatalf("caret was not placed in %s at %v", id, p)
		}
	}
	t.Run("GEO interval", func(t *testing.T) {
		m, _ := coreEditorModel(t, network.GeoScheduleID, false)
		m, _ = update(m, key("enter"))
		check(t, m, network.GeoIntervalID)
	})
	t.Run("proxies", func(t *testing.T) {
		m, _ := proxiesModel(t, 120, 32)
		defer m.stopRuntime()
		m.focusProxySearch()
		m, _ = update(m, paste("HK"))
		check(t, m, "proxies.search")
	})
	t.Run("runtime search", func(t *testing.T) {
		m := headerModel("profiles", 128, 36)
		defer m.stopRuntime()
		m.snapshot.ConfigReady = true
		m.layout()
		m, cmd := clickTarget(t, m, "profiles.runtime")
		m, _ = update(m, profileJobMessage(t, cmd), key("/"), paste("mode"))
		check(t, m, document.SearchID)
	})
	for _, tc := range []struct{ page, field string }{
		{"rules", overrides.RuleContentID}, {"groups", overrides.GroupNameID}, {"rules", overrides.FilterID},
	} {
		t.Run(tc.field, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			defer m.stopRuntime()
			m.loadIncremental(t, b.snapshot.Applied, tc.page)
			m, _ = clickTarget(t, m, tc.field)
			m, _ = update(m, paste("draft"))
			check(t, m, tc.field)
		})
	}
}

func TestInputClickInsideMenu(t *testing.T) {
	m, b := overviewMemberFixture(t, 120, 32)
	defer m.stopRuntime()
	m, _ = clickTarget(t, m, overview.RouteMemberID)
	m, _ = update(m, paste("HK"))
	_, hit, ok := m.menu.SearchField()
	if !ok {
		t.Fatal("menu has no search field")
	}
	p := hit.InputOrigin()
	m, _ = update(m, tea.MouseClickMsg{X: p.X + 1, Y: p.Y, Button: tea.MouseLeft})
	search, _, ok := m.menu.SearchField()
	if !ok || search.Position() != 1 || b.selections != 0 {
		t.Fatal("clicking menu search did not position the caret or chose an item")
	}
	m, _ = update(m, tea.MouseClickMsg{X: p.X, Y: p.Y, Button: tea.MouseRight})
	if m.menu.IsOpen() || m.View().MouseMode != tea.MouseModeAllMotion || b.selections != 0 {
		t.Fatal("right click did not dismiss the searchable menu normally")
	}
}

func TestInputMouseFocusAndActionPriority(t *testing.T) {
	m, _, _ := inputFieldsScenario(t, "create-name", i18n.English)
	defer m.stopRuntime()
	m.profileDialogs.fields.description.SetValue("12345")
	m.layout()
	id := profileCreateFieldID(profileCreateDescription)
	p := findTarget(t, m, id).InputOrigin()
	m, _ = update(m, tea.MouseClickMsg{X: p.X + 3, Y: p.Y, Button: tea.MouseLeft})
	field := &m.profileDialogs.fields.description
	if !field.Focused() || field.Position() != 3 || m.profileDialogs.fields.name.Focused() {
		t.Fatal("clicking an inactive input did not focus and position the caret")
	}
	clear := findTarget(t, m, id+".clear")
	m, _ = update(m, tea.MouseClickMsg{X: clear.X, Y: clear.Y, Button: tea.MouseRight})
	if m.profileDialogs.fields.description.Value() != "12345" {
		t.Fatal("right click cleared the draft")
	}
	m, _ = click(m, clear)
	if m.profileDialogs.fields.description.Value() != "" {
		t.Fatal("clear lost pointer priority")
	}
}
