package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestAccountChoiceWrapsAndKeepsHoverSeparateFromActivation(t *testing.T) {
	users := []string{"desktop", "studio-network-testing-notebook-secondary", "tablet"}
	for _, tc := range []struct {
		name     string
		keyboard bool
		want     string
	}{
		{"keyboard", true, users[0]},
		{"click continuation", false, users[1]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			b.snapshot.RuntimeSettings.ProxyUserCount = len(users)
			b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
				return app.ProxyAuthSettings{Usernames: users}, nil
			}
			var reads []string
			b.getProxyAddress = func(_ context.Context, _ app.ProxyAuthSettings, name string) (string, error) {
				reads = append(reads, name)
				return "http://127.0.0.1:7897", nil
			}
			m := focusedPortsEntry(b, 40, 24)
			defer m.stopRuntime()
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			m.focus = "settings.copyProxyAddress"
			open := m.copyProxyAddress()
			if open == nil || m.acceptProxyCopy(open().(proxyCopyMsg)) != nil {
				t.Fatal("expected an account picker before copying")
			}
			m.layout()
			first := findTarget(t, m, proxyCopyAccountID(0))
			second := findTarget(t, m, proxyCopyAccountID(1))
			if first.H != 1 || second.H != 2 || second.Y != first.Y+2 {
				t.Fatalf("unexpected account positions: %+v / %+v", first, second)
			}
			targets := slices.Clone(m.targets)
			x, y := second.X+second.W-1, second.Y+1
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: second.Y - 1, Button: tea.MouseLeft})
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
			if m.ports.focus != first.ID || m.hover != second.ID || !slices.Equal(targets, m.targets) || len(reads) != 0 || m.busy {
				t.Fatal("spacer click or hover changed focus, layout or requested credentials")
			}
			cells := themeViewCells(m)
			if cells.CellAt(first.X, first.Y).Content != components.IconFocus ||
				cells.CellAt(x, second.Y).Content != components.IconCopy || cells.CellAt(x, y).Content != " " ||
				cells.CellAt(x, first.Y-1).Content != "▄" || cells.CellAt(x, y+1).Content != "▀" {
				t.Fatal("missing choice marker, copy icon or half-cell edge")
			}
			shared := cells.CellAt(x, second.Y-1)
			expectThemeColor(t, "focus above hovered row", shared.Style.Bg, theme.ModalRowHighlight)
			expectThemeColor(t, "hover below focused row", shared.Style.Fg, theme.ModalRowHover)
			for _, col := range []int{second.X - 1, second.X + 2, x, x + 1} {
				for row := second.Y; row <= y; row++ {
					expectThemeColor(t, "wrapped hover", cells.CellAt(col, row).Style.Bg, theme.ModalRowHover)
				}
			}
			var cmd tea.Cmd
			if tc.keyboard {
				cmd = m.portsKey(special(tea.KeyEnter))
			} else {
				cmd = m.portsMouse(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			}
			if cmd == nil || cmd().(proxyCopyMsg).write == nil || !slices.Equal(reads, []string{tc.want}) || m.ports.open {
				t.Fatal("activation did not copy exactly the intended account")
			}
		})
	}
}

func TestAccountChoiceKeepsLongNameVisibleOnResize(t *testing.T) {
	users := []string{"first", strings.Repeat("long-name-", 12), "last"}
	entry, _ := credentialDialog(t, true, "dash", 80, users)
	m := *entry
	m.ports.focus, m.ports.reveal = credentialSOCKS, true
	m.layout()
	open := m.portsKey(special(tea.KeyEnter))
	if open == nil || m.acceptProxyCopy(open().(proxyCopyMsg)) != nil {
		t.Fatal("expected an account picker for the SOCKS address")
	}
	m.layout()
	m, _ = update(m, special(tea.KeyDown))
	m.noColor = true
	m, _ = update(m, tea.WindowSizeMsg{Width: 24, Height: 12})
	hit := findTarget(t, m, proxyCopyAccountID(1))
	line := ansi.Cut(strings.Split(ansi.Strip(m.View().Content), "\n")[hit.Y], hit.X, hit.X+hit.W)
	if !strings.HasPrefix(line, "› long-name-") || !strings.HasSuffix(line, components.IconCopy) || hit.H != m.ports.bodyBounds.H {
		t.Fatalf("long account lost its first line or marker: %q", line)
	}
	m, _ = update(m, special(tea.KeyDown))
	findTarget(t, m, proxyCopyAccountID(2))
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 32})
	if m.ports.focus != proxyCopyAccountID(2) || m.ports.viewport.YOffset() != 0 || strings.ContainsAny(ansi.Strip(m.View().Content), "▄▀") {
		t.Fatal("expanded plain picker did not retain selection or clear scrolling")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.ports.kind != "terminal" || m.ports.focus != credentialSOCKS || m.ports.terminal.mixedPort != 18082 {
		t.Fatal("cancelling the picker lost the parent draft or copy action")
	}
}

func TestReinstallChoiceOnlyPreviewsTheChange(t *testing.T) {
	for _, replacing := range []bool{true, false} {
		b := &fakeBackend{snapshot: settingsTestSnapshot()}
		b.prepare = func(ctx context.Context, r release.Info, local string, reinstall bool) (app.InstallPlan, error) {
			op := "use existing"
			if reinstall {
				op = "reinstall"
			}
			return app.InstallPlan{Release: r, ExistingVersion: r.Version, Operation: op}, ctx.Err()
		}
		m := confirmModel(t, b)
		t.Cleanup(m.stopRuntime)
		m.wizard.replacing, m.wizard.focus = replacing, "back"
		m.noColor, m.colorProfile = false, colorprofile.TrueColor
		m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 42})
		hit := findTarget(t, m, "reinstall")
		x := hit.X + hit.W - 1
		m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
		cells := themeViewCells(m)
		expectThemeColor(t, "reinstall hover", cells.CellAt(x, hit.Y).Style.Bg, theme.ModalRowHover)
		if m.wizard.focus != "back" || m.wizard.reinstall || cells.CellAt(x, hit.Y-1).Content != "▄" || cells.CellAt(x, hit.Y+hit.H).Content != "▀" {
			t.Fatal("hover changed the review or is missing an edge")
		}
		m, cmd := update(m, tea.MouseClickMsg{X: x, Y: hit.Y, Button: tea.MouseLeft})
		if !m.wizard.reinstall || m.job != "prepare" || hasAction(m.targets, "reinstall") {
			t.Fatal("click should request a new plan and disable the option while busy")
		}
		m, _ = update(m, actionCmd(t, cmd)())
		if m.wizard.step != stepConfirm || m.wizard.focus != "back" || m.wizard.plan.Operation != "reinstall" || !strings.Contains(ansi.Strip(m.View().Content), "[x]") {
			t.Fatal("reinstall did not return to the review with Back focused")
		}
	}
}

func TestModalRowHoverAndDisclosure(t *testing.T) {
	m := focusedPortsEntry(&fakeBackend{snapshot: settingsTestSnapshot()}, 120, 40)
	defer m.stopRuntime()
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	cmd := m.activate("settings.externalControl")
	m, _ = update(m, actionCmd(t, cmd)())
	toggle := findTarget(t, m, controlEnabledID)
	tooltip := findTarget(t, m, layout.TooltipPrefix+controlEnabledID)
	before := m.ports.access.controlEnabled
	m, _ = click(m, tooltip)
	if m.ports.access.controlEnabled != before || m.ports.focus != toggle.ID {
		t.Fatal("clicking the info icon activated the switch or moved focus")
	}
	head := findTarget(t, m, "ports.corsSection")
	if head.X != toggle.X || head.W != toggle.W || head.H != 1 {
		t.Fatalf("disclosure and switch are misaligned: %+v / %+v", head, toggle)
	}
	targets := slices.Clone(m.targets)
	m, _ = update(m, tea.MouseMotionMsg{X: head.X + head.W/2, Y: head.Y})
	if !slices.Equal(targets, m.targets) || m.ports.focus != toggle.ID {
		t.Fatal("hovering the disclosure moved the controls or keyboard focus")
	}
	cells := themeViewCells(m)
	edgeAt := func(x, y int) string {
		cell := cells.CellAt(x, y)
		if cell.Width == 0 && x > 0 {
			cell = cells.CellAt(x-1, y)
		}
		return cell.Content
	}
	for _, hit := range []layout.Region{toggle, head} {
		want := theme.ModalRowHighlight
		if hit.ID == head.ID {
			want = theme.ModalRowHover
		}
		for _, x := range []int{hit.X - 1, hit.X + hit.W/2, hit.X + hit.W} {
			expectThemeColor(t, hit.ID, cells.CellAt(x, hit.Y).Style.Bg, want)
			if edgeAt(x, hit.Y-1) != "▄" || edgeAt(x, hit.Y+1) != "▀" {
				t.Fatalf("%s is missing a half-row edge at column %d: %q / %q", hit.ID, x, edgeAt(x, hit.Y-1), edgeAt(x, hit.Y+1))
			}
		}
	}
	if cells.CellAt(head.X+head.W-1, head.Y).Content != components.IconDisclosureClosed {
		t.Fatal("collapsed arrow is not at the right edge")
	}
	m, _ = click(m, head)
	expanded := findTarget(t, m, head.ID)
	origins := findTarget(t, m, "ports.origins")
	cells = themeViewCells(m)
	if m.ports.focus != head.ID || cells.CellAt(expanded.X+expanded.W-1, expanded.Y).Content != components.IconDisclosureOpen {
		t.Fatal("the expanded section lost its focus or arrow")
	}
	expectThemeColor(t, "expanded field margin", cells.CellAt(expanded.X-1, origins.Y).Style.Bg, modalBackground)
	m, _ = update(m, tea.MouseMotionMsg{X: 0, Y: 0})
	cells = themeViewCells(m)
	expectThemeColor(t, "clicked section", cells.CellAt(expanded.X, expanded.Y).Style.Bg, modalBackground)
	expectThemeColor(t, "expanded arrow", cells.CellAt(expanded.X+expanded.W-1, expanded.Y).Style.Fg, theme.Accent)
	m, _ = update(m, special(tea.KeyEnter))
	if m.ports.access.sections[head.ID] || hasAction(m.targets, origins.ID) {
		t.Fatal("Enter did not collapse the section")
	}
}

func TestModalPolicySwitchesEditOnlyTheDraft(t *testing.T) {
	for _, id := range []string{"terminal.default", "tun.policy"} {
		t.Run(id, func(t *testing.T) {
			b := hostTUNBackend()
			var m Model
			if id == "terminal.default" {
				m = terminalConfigModel(t, b)
			} else {
				m = focusedPortsEntry(b, 94, 32)
				m.openNetworkConfig("tun")
			}
			defer m.stopRuntime()
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			m.switchGlyphs = switchGlyphs{}
			m.ports.focus, m.ports.reveal = id, true
			m, _ = update(m, tea.WindowSizeMsg{Width: 94, Height: 32})
			hit := findTarget(t, m, id)
			check := func(want string, dirty bool) {
				t.Helper()
				row := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[hit.Y], hit.X, hit.X+hit.W))
				if !hit.Switch || !strings.HasSuffix(row, want) || m.ctrlCHasDraft() != dirty || m.busy || m.ports.step != "edit" {
					t.Fatalf("unexpected switch or draft: %q, dirty=%v", row, m.ctrlCHasDraft())
				}
			}
			check("██░░░", false)
			m, _ = update(m, tea.MouseClickMsg{X: hit.X, Y: hit.Y, Button: tea.MouseLeft})
			m = finishSwitchMotion(t, m)
			check("░░░██", true)
			m, _ = update(m, tea.MouseMotionMsg{X: 0, Y: 0})
			cells := themeViewCells(m)
			expectThemeColor(t, "clicked switch", cells.CellAt(hit.X-1, hit.Y).Style.Bg, modalBackground)
			if cells.CellAt(hit.X+hit.W-7, hit.Y).Content == components.IconFocus {
				t.Fatal("switch kept a keyboard marker after a click")
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeySpace, IsRepeat: true})
			check("░░░██", true)
			m, _ = update(m, special(tea.KeySpace))
			m = finishSwitchMotion(t, m)
			check("██░░░", false)
			cells = themeViewCells(m)
			expectThemeColor(t, "keyboard switch", cells.CellAt(hit.X-1, hit.Y).Style.Bg, theme.ModalRowHighlight)
			m, _ = update(m, special(tea.KeyEnter))
			m, _ = update(m, special(tea.KeyEscape))
			if m.ports.open || m.ctrlCHasDraft() || m.busy || m.snapshot.TUN || m.snapshot.TerminalProxy.State != b.snapshot.TerminalProxy.State {
				t.Fatal("cancel did not discard the switch draft")
			}
		})
	}
}

func TestModalWrappedSummaryIsPartOfHeading(t *testing.T) {
	m := bypassConfigModel(t, hostTUNBackend())
	defer m.stopRuntime()
	m.locale = i18n.New(i18n.English)
	m.noColor = true
	m.ports.focus, m.ports.reveal = terminalBypassSection, true
	m, _ = update(m, tea.WindowSizeMsg{Width: 32, Height: 20})
	hit := findTarget(t, m, terminalBypassSection)
	plain := strings.Split(ansi.Strip(m.View().Content), "\n")
	if hit.H < 2 || !strings.HasSuffix(ansi.Cut(plain[hit.Y], hit.X, hit.X+hit.W), components.IconDisclosureClosed) ||
		!strings.Contains(plain[hit.Y], components.IconFocus) || strings.ContainsAny(strings.Join(plain[hit.Y:hit.Y+hit.H], ""), "▄▀") {
		t.Fatalf("missing focus, arrow or summary in narrow plain mode: %s", strings.Join(plain, "\n"))
	}
	divider := m.ports.bodyBounds.Y + m.ports.bodyBounds.H
	if !strings.Contains(plain[divider], components.IconScrollBoth) || !strings.Contains(plain[divider], "─") {
		t.Fatal("scroll marker should remain on the divider, clear of the wrapped summary")
	}
	m, _ = update(m, tea.MouseClickMsg{X: hit.X + 1, Y: hit.Y + 1, Button: tea.MouseLeft})
	if !m.ports.access.sections[terminalBypassSection] || m.ports.focus != hit.ID {
		t.Fatal("clicking the wrapped summary did not expand its section")
	}
}
