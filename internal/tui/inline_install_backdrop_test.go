package tui

import (
	"image/color"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/nelvko/lazyclash/internal/preferences"
)

func TestInstallSceneModalBackdrop(t *testing.T) {
	const w, h = 133, 36
	for _, mode := range []string{preferences.ThemeDark, preferences.ThemeLight} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			t.Run(mode+"/"+profile.String(), func(t *testing.T) {
				m := freshInstall(t, w, h)
				m.theme, m.colorProfile = mode, profile
				m = arrivalAt(m, m.arrival.duration())
				m.layout()
				button := findTarget(t, m, "setup.install")
				before := uv.NewScreenBuffer(w, h)
				uv.NewStyledString(m.View().Content).Draw(before, before.Bounds())

				m.openNetwork()
				m.layout()
				if m.inputLayer() != layerWizard || m.targetVisible(installCat) || m.targetVisible(button.ID) {
					t.Fatal("dialog left background controls active")
				}
				covered := uv.NewScreenBuffer(w, h)
				uv.NewStyledString(m.View().Content).Draw(covered, covered.Bounds())
				// The unobstructed sky must retain its two-color pixels and
				// gradients. Stripping ANSI leaves a single pair of colors.
				colors := make(map[color.Color]bool)
				changed := false
				for y := range 6 {
					for x := range w {
						a, b := before.CellAt(x, y), covered.CellAt(x, y)
						if a.Content != b.Content {
							t.Fatalf("sky moved at (%d, %d)", x, y)
						}
						changed = changed || !a.Style.Equal(&b.Style)
						colors[b.Style.Fg], colors[b.Style.Bg] = true, true
					}
				}
				if !changed || len(colors) <= 2 {
					t.Fatalf("sky was not shaded in color (changed=%v, colors=%d)", changed, len(colors))
				}

				// Both actions use the same primary fill. Only the one
				// underneath the dialog should change.
				x := button.X + button.W/2
				primary := before.CellAt(x, button.Y).Style.Bg
				fill := covered.CellAt(x, button.Y).Style.Bg
				if fill == primary || fill == covered.CellAt(0, button.Y).Style.Bg {
					t.Fatal("installation button lost its shaded fill")
				}
				save := findTarget(t, m, "save-network")
				if covered.CellAt(save.X+save.W/2, save.Y).Style.Bg != primary {
					t.Fatal("backdrop shading reached the dialog")
				}
			})
		}
	}
}

func TestInstallScenePauseAcrossMethodMenuAndDialog(t *testing.T) {
	m := freshInstall(t, 133, 36)
	m = arrivalAt(m, m.arrival.duration())
	m, _ = update(m, key("S"))
	m, _ = update(m, key("Z"))
	m, _ = update(m, installSceneTick(m.scene.generation))
	frame := m.scene.cache
	stale := installSceneTick(m.scene.generation)
	if !m.scene.armed || m.scene.pet == 0 || m.scene.transition == 0 {
		t.Fatal("gestures did not start")
	}
	m, _ = click(m, findTarget(t, m, "setup.method"))
	if m.inputLayer() != layerMenu || m.scene.armed || m.scene.cache != frame {
		t.Fatal("opening the menu did not pause the current frame")
	}
	m, _ = update(m, special(tea.KeyEnd))
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, stale)
	if m.inputLayer() != layerWizard || m.scene.armed || m.scene.cache != frame {
		t.Fatal("opening the dialog or receiving a late tick changed the paused frame")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if !m.scene.armed || m.scene.cache != frame || m.inputLayer() != layerPage {
		t.Fatal("closing the dialog did not resume the paused frame")
	}
	m, _ = update(m, installSceneTick(m.scene.generation))
	if m.scene.pet <= frame.options.Pet || m.scene.transition <= frame.options.Transition {
		t.Fatal("the next tick did not continue both gestures")
	}
}

func TestInstallSceneResizeWhilePaused(t *testing.T) {
	m := freshInstall(t, 133, 36)
	m = arrivalAt(m, m.arrival.duration())
	m, _ = update(m, key("Z"))
	m.openNetwork()
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	if m.scene.armed || m.scene.cache == nil || m.scene.cache.options.Width != 160 || m.scene.pet == 0 {
		t.Fatal("resize did not repaint the paused scene at the new size")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	if m.scene.cache != nil || m.scene.armed || m.scene.pet != 0 {
		t.Fatal("switching to the text layout left an invisible gesture pending")
	}
}
