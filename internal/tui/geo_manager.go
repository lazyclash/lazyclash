package tui

import (
	"context"
	"slices"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const geoForm = "geo-manager"

type geoManager struct {
	focus, result   string
	failed, running bool
	files           []app.GeoFile
	err             error
	readCancel      context.CancelFunc
	progress        *sync.Map
}

type geoInventoryMsg struct {
	owner *geoManager
	files []app.GeoFile
	err   error
}

func (m *Model) openGeoManager() tea.Cmd {
	if !m.snapshot.Installed || m.busy || m.quitting || m.form != "" {
		return nil
	}
	m.tooltip.dismiss()
	m.form, m.hover = geoForm, ""
	m.geo = &geoManager{focus: "geo.run"}
	return m.readGeoInventory()
}

func (m *Model) readGeoInventory() tea.Cmd {
	g, backend := m.geo, m.backend
	ctx, cancel := context.WithCancel(m.ctx)
	g.readCancel = cancel
	return func() tea.Msg {
		defer cancel()
		files, err := backend.GeoInventory(ctx)
		return geoInventoryMsg{g, files, err}
	}
}

func (g *geoManager) accept(v geoInventoryMsg) {
	g.files, g.err, g.readCancel = v.files, v.err, nil
}

// Each operation owns its mailbox. The UI never shares mutable card state
// with the download goroutines.
func (g *geoManager) start() func(download.Progress) {
	progress := new(sync.Map)
	g.progress = progress
	return func(p download.Progress) {
		if p.Detail != "" {
			progress.Store(p.Detail, p)
		}
	}
}

func (m *Model) geoControls() []string {
	if m.busy {
		return []string{"geo.run"}
	}
	ids := []string{"geo.close"}
	if !m.snapshot.Service.Active {
		ids = append(ids, "geo.method")
	}
	if m.snapshot.Installed && !m.snapshotStale {
		ids = append(ids, "geo.schedule")
	}
	if m.geo.readCancel == nil && m.snapshot.Installed {
		ids = append(ids, "geo.run")
	}
	return ids
}

func (m *Model) geoKey(key string) tea.Cmd {
	g := m.geo
	if key == "esc" {
		if m.busy {
			return m.geoAction("geo.run")
		}
		return m.geoAction("geo.close")
	}
	ids := m.geoControls()
	i := slices.Index(ids, g.focus)
	switch key {
	case "tab", "right", "down", "l", "j":
		g.focus = ids[(i+1)%len(ids)]
	case "shift+tab", "left", "up", "h", "k":
		g.focus = ids[(max(i, 0)+len(ids)-1)%len(ids)]
	case "enter", " ", "space":
		if m.targetVisible(g.focus) {
			return m.geoAction(g.focus)
		}
	}
	return nil
}

func (m *Model) geoAction(id string) tea.Cmd {
	g := m.geo
	if m.quitting || !slices.Contains(m.geoControls(), id) {
		return nil
	}
	g.focus = id
	switch id {
	case "geo.close":
		if g.readCancel != nil {
			g.readCancel()
		}
		m.form, m.hover, m.geo = "", "", nil
		m.focus = settings.GeoManagerID
		m.revealContentFocus()
	case "geo.schedule":
		m.network = network.NewCoreEditor(network.GeoScheduleID, m.snapshot, m.locale)
		m.hover = ""
	case "geo.method":
		m.openDownloads()
	case "geo.run":
		if g.err != nil {
			return m.readGeoInventory()
		}
		return m.manageGeo()
	}
	return nil
}

func (m *Model) renderGeoManager(base string) (string, []layout.Region) {
	g := m.geo
	width := min(78, m.width)
	inner := width - 2*widget.DialogPadding
	running := m.snapshot.Service.Active
	if m.busy {
		running = g.running
	}
	view := settings.GeoView{Locale: m.locale, Files: g.files, Running: running, Busy: m.busy,
		Method: m.downloads.Saved.Normalized().Method, Spinner: m.decorations.Spinner(m.spinner.View(), theme.Accent), Message: g.result, Failed: g.failed,
		Auto: m.snapshot.CoreSettings.GeoAutoUpdate == "on", Interval: m.snapshot.CoreSettings.GeoUpdateInterval}
	if g.readCancel != nil {
		view.Reading, view.Failed = true, false
	} else if g.err != nil {
		view.Message, view.Failed = m.localizeError(g.err), true
	}
	if g.progress != nil {
		view.Progress = make(map[string]download.Progress)
		for _, file := range g.files {
			if p, ok := g.progress.Load(file.Filename); ok {
				view.Progress[file.Filename] = p.(download.Progress)
			}
		}
	}
	run := m.tr(settings.GeoAction(running, m.busy))
	if g.err != nil && !m.busy {
		run = m.tr("profiles.retry")
	}
	ids := m.geoControls()
	if !slices.Contains(ids, g.focus) && g.readCancel == nil {
		g.focus = ids[0]
	}
	var buttons []widget.ButtonSpec
	if g.readCancel != nil && !m.busy && m.snapshot.Installed {
		// Keep the footer in place without allowing an unverified operation.
		ids = append(ids, "geo.run")
	}
	for _, id := range ids {
		switch id {
		case "geo.close":
			buttons = append(buttons, m.modalButton(id, m.tr("profiles.close"), widget.ButtonSecondary, g.focus))
		case "geo.method":
			buttons = append(buttons, m.modalButton(id, m.tr("geo.method"), widget.ButtonSecondary, g.focus))
		case "geo.schedule":
			buttons = append(buttons, m.modalButton(id, m.tr(id), widget.ButtonSecondary, g.focus))
		case "geo.run":
			button := m.modalButton(id, run, widget.ButtonPrimary, g.focus)
			button.Options.Disabled = g.readCancel != nil
			buttons = append(buttons, button)
		}
	}
	footer := widget.FooterButtons(inner, buttons...)
	space := m.modalHeight() - 5 - len(footer.Lines)
	if inner < 31 || space < 5 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	body := view.Body(inner, space)
	height := len(body.Lines) + 5 + len(footer.Lines)
	surface := m.newModalSurface(width, height)
	modal.Header(surface, m.tr("geo.title"), view.Summary(), widget.DialogPadding)
	surface.PutBlock(widget.DialogPadding, 3, body)
	y := height - 1 - len(footer.Lines)
	surface.Divider(y - 1)
	hits := surface.PutBlock(widget.DialogPadding, y, footer)
	return surface.Render(base), hits
}
