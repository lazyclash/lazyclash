package tui

import (
	"image"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func (o dashboardOptions) overviewView(g frame.Geometry) overview.View {
	return o.overview.View(overview.View{
		Icons: o.Icons, EffectiveTheme: o.EffectiveTheme,
		PointerFocus: o.pointerFocus, PlainSwitches: o.PlainSwitches, SwitchPosition: o.switchPosition(),
		Snapshot: o.Snapshot, Runtime: o.Runtime, RuntimeReceived: o.RuntimeReceived, RuntimePending: o.RuntimePending,
		Locale: o.Locale, Initial: o.initialSnapshot, SelectedGroup: o.SelectedGroup, Focus: o.Focus, Hover: o.Hover,
		Shape: o.controlShape(), OpenSelect: o.OpenSelect, Busy: o.Busy, Dim: o.Dim, PlainButtons: o.PlainButtons, Monochrome: o.Monochrome,
		PendingOperation: o.PendingOperation, CoreAction: o.CoreAction, StateUnavailable: o.StateUnavailable, Spinner: o.Spinner,
		SidebarRates: g.Sidebar && sidebarGeometry(o, false).hasRates(),
		Now:          o.Now, Height: o.Height, ViewportHeight: g.Height, TrafficHistory: o.TrafficHistory, TrafficNow: o.TrafficNow, Tooltips: o.tooltips != nil,
	}, o.probeSpinnerFrame)
}

func (o dashboardOptions) networkView() networkview.State {
	return networkview.State{
		Snapshot: o.Snapshot, Locale: o.Locale, PendingOperation: o.PendingOperation, Busy: o.Busy, StateUnavailable: o.StateUnavailable,
	}
}

func (m *Model) syncIPInfo(force bool) tea.Cmd {
	m.overview.ObserveProbeSource(m.snapshot.Source, m.runtime.source, m.runtime.listsStale, m.snapshotReadError != nil)
	active := m.page == "overview" && !m.quitting && !m.inlineInstallVisible()
	return m.overview.SyncIP(m.ctx, m.backend.LookupIPInfo, m.snapshot, m.snapshotReady, active, m.busy, force)
}

func (m *Model) websiteCardInnerWidth() int {
	return overview.WebsiteInnerWidth(m.viewport().Width)
}

func (m *Model) testWebsites(target string) tea.Cmd {
	if m.page != "overview" || m.busy || m.quitting || !m.snapshotReady || m.snapshotStale || !overview.ProxyAvailable(m.snapshot) {
		return nil
	}
	cmd, all := m.overview.TestWebsites(m.ctx, m.backend.TestWebsite, target)
	if all && m.form == "" {
		m.revealWebsiteCard()
	}
	return cmd
}

func (m *Model) revealWebsiteCard() {
	for _, card := range m.overviewCards() {
		if card.ID == "overview.card.dashboard.website.title" {
			card.H = min(card.H, max(1, m.viewport().Height))
			m.revealBodyTarget(card)
			return
		}
	}
}

func (m *Model) overviewFrame() overview.View {
	o := m.navigationOptions()
	return o.overviewView(dashboardGeometry(o))
}

// Both charts are anchored to the scrolling body. Keep a single source for
// the visible fragments, including when part of the plot is behind a dialog.
func (m *Model) placeChart(traffic *overview.TrafficPlot, download layout.Region, g frame.Geometry) terminal.Raster {
	if m.page != "overview" || m.about != nil || m.lowColor() || !m.capabilities.CanRenderImages() {
		return terminal.Raster{}
	}
	layer := m.contentLayer()
	if layer != layerPage && layer != layerDrawer && !m.showsBackdrop() {
		return terminal.Raster{}
	}
	var box image.Rectangle
	switch {
	case download.W > 0 && download.H > 0:
		box = image.Rect(download.X, download.Y, download.X+download.W, download.Y+download.H)
	case traffic != nil:
		box = traffic.Bounds
	default:
		return terminal.Raster{}
	}
	box = box.Add(image.Pt(g.X, g.Y-m.scroll))
	clip := box.Intersect(image.Rect(g.X, g.Y, g.X+g.Width, g.Y+g.Height))
	if layer == layerDrawer {
		// Only the leading columns are covered. Keep the same pixel
		// coordinates, so closing the drawer just reveals the hidden end.
		clip.Min.X = max(clip.Min.X, frame.SidebarWidth)
	}
	if clip.Empty() || !m.capabilities.CanRenderAt(clip.Min.Y, clip.Dy(), m.height) ||
		m.dialogLayerOpen() && clip.In(regionBox(m.dialogBounds)) {
		return terminal.Raster{}
	}
	last, cell, light := m.chartImage.Image, m.capabilities.CellSize(), m.effectiveTheme() == prefs.ThemeLight
	var img image.RGBA64Image
	if download.W > 0 && download.H > 0 {
		img = m.inlineInstallState().Transfers.Rates.Raster(last, box.Size(), cell, m.pageImageProfile(), light)
	} else {
		img = traffic.Raster(last, cell, m.pageImageProfile(), light)
	}
	return m.capabilities.Plot(terminal.Raster{Image: img, Bounds: box, Clip: clip}, m.chartImage)
}
