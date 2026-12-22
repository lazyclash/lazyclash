package tui

import (
	"time"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/sleepcat"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) profileView() profiles.View {
	viewport := m.viewport()
	focus := m.pagePointer.Keyboard(m.focus)
	if m.focus == "profiles.url" {
		focus = m.focus // The live input always shows its cursor.
	}
	return profiles.View{
		Icons: m.icons(),
		Model: &m.profilesUI, Snapshot: m.snapshot, Locale: m.locale,
		Focus: focus, Hover: m.hover, Spinner: m.spinner.View(),
		Height: m.height, ViewportHeight: viewport.Height, BodyWidth: viewport.Width,
		Ready: m.snapshotReady, NeedsCore: m.profilesNeedCore(), Busy: m.busy, Quitting: m.quitting,
		Plain: m.lowColor(), Dim: m.dashboardDimmed(), DragAvailable: m.profileDragAvailable(),
		ImportActive: m.importingProfile(), Initial: m.initialSnapshotState(), Checking: m.checkingProfile,
	}
}

// Only the handoff from the install result uses this space. The toolbar and
// any saved cards keep their normal coordinates and keyboard traversal.
func (m *Model) firstImportScene(g frame.Geometry, grid profiles.Grid, body *layout.Block, now time.Time) {
	if !m.scene.firstImport || m.scene.simple || m.snapshotStale || !m.snapshotReady || !m.snapshot.Installed ||
		m.snapshot.HasRun || m.snapshot.Service.Active || !m.installSceneAvailable() || len(grid.Names) > 1 {
		return
	}
	top := len(grid.Intro.Lines)
	if len(grid.Names) != 0 {
		top = grid.Total + 1
	}
	const footer = 4
	height := g.Height - top - footer
	if height < 5 {
		return
	}
	inset := core.PanelInset(g.Width)
	width := g.Width - 2*inset
	hint := m.tr("dashboard.setup.profileGuide")
	phase := sleepcat.Idle
	if m.importingProfile() {
		hint = m.tr("profiles.importing")
	} else if len(grid.Names) != 0 {
		hint = m.tr("dashboard.setup.startGuide")
		phase = sleepcat.Installed
	}
	art := m.landscape(g.Width, height, 0, phase, nil, now)
	guide := []string{m.installStatus().Steps(width, true), theme.Render(layout.Crop(hint, width), theme.Muted, theme.Panel, false)}
	if top > len(body.Lines) {
		body.Blank()
	}
	body.Lines = body.Lines[:top]
	body.Append(art)
	body.Lines = append(body.Lines, widget.Panel(guide, g.Width, footer, inset, false)...)
}
