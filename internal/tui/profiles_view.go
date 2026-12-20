package tui

import (
	"time"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/sleepcat"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) profileFooter(width int, buttons ...profilepage.Button) layout.Block {
	view := m.profileView()
	view.Focus = m.dialogPointer.Keyboard(m.focus)
	var actions []components.FooterButton
	for _, b := range buttons {
		actions = append(actions, components.ModalFooterButton(b.ID, b.Label, view.ButtonOptions(b, modalBackground)))
	}
	return components.FooterButtons(width, actions...)
}

func (m *Model) profileView() profilepage.View {
	viewport := dashboardGeometry(m.dashboardOptions())
	focus := m.pagePointer.Keyboard(m.focus)
	if m.focus == "profiles.url" {
		focus = m.focus // The live input always shows its cursor.
	}
	return profilepage.View{
		Icons: m.icons(),
		Model: &m.profilesUI, Snapshot: m.snapshot, Locale: m.locale,
		Focus: focus, Hover: m.hover, Spinner: m.spinner.View(),
		Height: m.height, ViewportHeight: viewport.height, BodyWidth: viewport.width,
		Ready: m.snapshotReady, NeedsCore: m.profilesNeedCore(), Busy: m.busy, Quitting: m.quitting,
		Plain: m.buttonPlain(), Dim: m.dashboardDimmed(), DragAvailable: m.profileDragAvailable(),
		ImportActive: m.importingProfile(), Initial: m.initialSnapshotState(), Checking: m.checkingProfile,
	}
}

// Only the handoff from the install result uses this space. The toolbar and
// any saved cards keep their normal coordinates and keyboard traversal.
func (m *Model) firstImportScene(g dashboardLayout, grid profilepage.Grid, body *layout.Block, now time.Time) {
	if !m.scene.firstImport || m.scene.simple || m.snapshotStale || !m.snapshotReady || !m.snapshot.Installed ||
		m.snapshot.HasRun || m.snapshot.Service.Active || !m.installSceneAvailable() || len(grid.Names) > 1 {
		return
	}
	top := len(grid.Intro.Lines)
	if len(grid.Names) != 0 {
		top = grid.Total + 1
	}
	const footer = 4
	height := g.height - top - footer
	if height < 5 {
		return
	}
	inset := installPanelInset(g.width)
	width := g.width - 2*inset
	hint := m.tr("dashboard.setup.profileGuide")
	phase := sleepcat.Idle
	if m.importingProfile() {
		hint = m.tr("profiles.importing")
	} else if len(grid.Names) != 0 {
		hint = m.tr("dashboard.setup.startGuide")
		phase = sleepcat.Installed
	}
	art := m.landscape(g.width, height, 0, phase, nil, now)
	guide := []string{m.installSteps(width, true), theme.Render(layout.Crop(hint, width), theme.Muted, theme.Panel, false)}
	if top > len(body.Lines) {
		body.Blank()
	}
	body.Lines = body.Lines[:top]
	body.Append(art)
	body.Lines = append(body.Lines, layout.Panel(guide, g.width, footer, inset, false)...)
}
