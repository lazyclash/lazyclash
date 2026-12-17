package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

// One call to layout owns the frame. Snapshot, geometry and local page state
// stay fixed during that call, but focus repair may select a new control.
type dashboardFrame struct {
	page, focus string
	overview    overview.PageLayout
	settings    settingspage.Page
}

func (f *dashboardFrame) cardBody(o dashboardOptions, g dashboardLayout) layout.Block {
	if f.page != o.Page || f.focus != o.Focus {
		*f = dashboardFrame{page: o.Page, focus: o.Focus}
		switch o.Page {
		case "overview":
			f.overview = o.overviewView(g).Page(g.width)
		case "settings":
			f.settings = o.settingsView().Layout(g.width)
		}
	}
	if o.Page == "settings" {
		return f.settings.Block
	}
	return f.overview.Block
}

func (f *dashboardFrame) keyboardTargets(o dashboardOptions, g dashboardLayout) []layout.Region {
	f.cardBody(o, g)
	if o.Page == "settings" {
		return o.settingsView().KeyboardTargets(f.settings.Targets)
	}
	return f.overview.FocusTargets()
}
