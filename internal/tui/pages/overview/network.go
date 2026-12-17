package overview

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func overviewNetworkCard(o View, width int) cardBlock {
	inner := overviewInnerWidth(width)
	tr, network := o.Locale.T, o.network()
	title, detail := tr("dashboard.overview.network"), ""
	id := "network.configure"
	if !network.CanConfigure() {
		id = ""
	}
	if _, status := o.coreStatus(); status == "OFF" {
		hint := "  " + tr("runtime.status.stopped")
		if ansi.StringWidth(title+hint)+headingLinkSpace <= inner {
			detail = theme.Render(hint, theme.Muted, theme.Panel, o.Dim)
		}
	}
	heading := overviewLinkHeading(o, inner, title, detail, id)
	terminal := network.TerminalStatus()
	rows := []networkRow{
		o.networkRow("terminal.toggle", tr("terminal.title"), terminal),
		o.networkRow("system.toggle", tr("dashboard.field.systemProxy"), network.DesktopStatus()),
		o.networkRow("tun.toggle", network.TUNLabel(), network.TUNStatus()),
	}
	for i, key := range []string{"dashboard.network.terminalShort", "dashboard.network.desktopShort"} {
		if !rows[i].fits(inner) {
			rows[i].name = tr(key)
		}
	}
	if !rows[0].fits(inner) && terminal.Waiting && !terminal.Toggle.Pending && o.Snapshot.TerminalProxy.State == "pending" {
		terminal.Message = tr("dashboard.network.pendingShort")
		rows[0] = o.networkRow("terminal.toggle", rows[0].name, terminal)
	}
	body, areas := overviewNetworkBody(o, rows, inner, o.overviewPairedBodyHeight(heading))
	return overviewPanel(o, width, heading, body, nil, areas...)
}

// An unavailable switch reserves exactly the same cells as a live one,
// without adding a focus stop or a pointer target.
type networkRow struct {
	name, state, slider string
	id, hint            string
	surface             string
}

func (o View) networkRow(id, name string, c components.StatusControl) networkRow {
	o.Focus = o.PointerFocus.Keyboard(o.Focus)
	text, color := c.StatusFace()
	if !c.Waiting && !c.Toggle.Pending {
		text = c.Label()
	}
	// The status already carries the waiting marker. Keep one solid thumb
	// at the last observed position throughout the write.
	track := components.Switch{On: c.Toggle.On, Disabled: !c.Toggle.Enabled()}
	row := networkRow{name: name, surface: theme.Panel}
	if track.Enabled() {
		row.id = id
		if o.Focus == id && !o.Dim && !o.PlainButtons && !o.Monochrome && o.OpenSelect == "" {
			row.surface = theme.SettingsRowHighlight
		}
		if id == "system.toggle" && c.Toggle.On {
			row.hint = "system.disable"
		}
	}
	row.state = theme.Render(text, color, row.surface, o.Dim)
	row.slider = track.View(o.switchOptions(id, row.surface))
	return row
}

func (o View) NetworkFocus() string {
	switch o.Focus {
	case "terminal.toggle", "system.toggle", "tun.toggle":
		if control, ok := o.Switch(o.Focus); ok && control.Enabled() {
			return o.Focus
		}
	case "network.configure":
	default:
		return o.Focus
	}
	if o.network().CanConfigure() {
		return "network.configure"
	}
	return "overview.card.dashboard.overview.network"
}
