package core

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/sleepcat"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// SetupView renders first installation inside the overview. It receives
// a single frame's form, service observation and terminal capabilities.
type SetupView struct {
	SetupStatus
	Model                                    *Model
	Form                                     SourceForm
	Controls                                 widget.ControlState
	Now                                      time.Time
	Bar                                      widget.Progress
	Status, StatusColor                      string
	Issue, Preparing, Method                 string
	Busy, CanInstall, RouteChanged           bool
	Compact, Scene, Illustrated, Light, Tall bool
	InstallWidth                             int
}

// InstallCard separates logical controls from the optional animated backdrop.
type InstallCard struct {
	layout.Block
	Panel               layout.Region
	Clock               Clock
	LakeRows, StatusRow int
}

type Clock struct {
	X, Y  int
	Label string
}

type builder struct {
	*SetupView
	InstallCard
	width     int
	roomy     bool
	headerGap layout.Region
}

func (d *InstallCard) Floating() bool { return d.Panel.X > 0 }

// Limit the reading width even when a panel spans the entire viewport.
func PanelInset(width int) int {
	const maxContent = 120
	return max(2, (width-maxContent+1)/2)
}

func (d *builder) line(value, color string) {
	d.Lines = append(d.Lines, strings.Split(layout.Wrap(theme.Render(value, color, theme.Panel, false), d.width), "\n")...)
}

func (d *builder) control(action, label string) {
	id := "setup." + action
	kind := widget.ButtonSecondary
	if action == "details" {
		kind = widget.ButtonText
	}
	value := widget.ButtonWithin(d.width, label, widget.ButtonOptions{Kind: kind, Surface: theme.Panel,
		Focused: d.Controls.KeyboardFocus() == id, Hovered: d.Controls.Hover == id, Plain: d.Controls.Plain})
	row := len(d.Lines)
	d.Lines = append(d.Lines, layout.Crop(value, d.width))
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: row, W: min(d.width, ansi.StringWidth(value)), H: 1})
}

func (d *builder) buttons(buttons ...modal.Action) {
	d.Append(d.buttonGroup(buttons, false))
}

func (d *builder) buttonGroup(buttons []modal.Action, footer bool) layout.Block {
	room := d.width
	row := make([]widget.ButtonSpec, len(buttons))
	for i, button := range buttons {
		id := "setup." + button.ID
		primary := false
		if i == len(buttons)-1 {
			switch button.ID {
			case "install", "retry", "start", "refresh", "import":
				primary = true
			case "resolve":
				// Error recovery uses this group; the ordinary Check again uses control.
				primary = d.Model.Problem != ""
			}
		}
		kind := widget.ButtonSecondary
		if primary {
			kind = widget.ButtonPrimary
		} else if footer {
			kind = widget.ButtonText
		}
		blocked := button.ID == "install" && !d.CanInstall || d.Model.Cancelling && button.ID == "cancel" ||
			(button.ID == "start" || button.ID == "refresh" || button.ID == "import") && d.Busy || button.ID == "done" && d.Starting
		compact := button.ID == "change-route" || button.ID == "choose-file" || button.ID == "resolve"
		options := widget.ButtonOptions{
			Kind: kind, Surface: theme.Panel, Compact: compact, Focused: !blocked && d.Controls.KeyboardFocus() == id, Hovered: d.Controls.Hover == id,
			Disabled: blocked && !d.Busy, Busy: blocked && d.Busy, Plain: d.Controls.Plain,
		}
		if button.ID == "install" && d.Model.Step == Source {
			options.Compact = true
			options.Width = d.InstallWidth
			source, route := d.Model.sourceWidths(d.Form.FileLabelWidth)
			room -= source + route + 2 // Keep both fields and their gaps on the same line.
		}
		row[i] = widget.ButtonSpec{ID: id, Label: button.Label, Options: options}
	}
	var group layout.Block
	line := ""
	for _, button := range widget.FitButtons(room, row...) {
		label := layout.Crop(widget.Button(button.Label, button.Options), d.width)
		width := ansi.StringWidth(label)
		if line != "" && ansi.StringWidth(line)+width > d.width {
			group.Lines = append(group.Lines, line)
			line = ""
		}
		if footer && (button.Options.Kind == widget.ButtonPrimary || button.ID == "setup.details") {
			line += strings.Repeat(" ", d.width-ansi.StringWidth(line)-width)
		}
		if !button.Options.Disabled && !button.Options.Busy {
			group.Targets = append(group.Targets, layout.Region{ID: button.ID, X: ansi.StringWidth(line), Y: len(group.Lines), W: width, H: 1})
		}
		line += label
	}
	if line != "" {
		group.Lines = append(group.Lines, line)
	}
	return group
}

func (v SetupView) Card(width, height, top int, full bool) InstallCard {
	d := builder{SetupView: &v}
	d.Illustrated = width >= 46 && v.Illustrated && v.Issue == ""
	// Leave at least eight columns of water on each side. Measure the
	// actual form first: extra inputs and diagnostics can need more rows.
	// A panel that fits can also use the row reserved for a pinned clock.
	available := height + top
	if d.Illustrated && full && width >= 96 && available >= 30 {
		cols := min(96, max(80, width*2/3))
		floating := d
		floating.roomy = available >= 38
		floating.Panel.X = (width - cols) / 2
		floating.buildPanel(cols)
		if available-floating.Panel.H >= 15 { // Stacked wordmark and cat, plus water above and below.
			d = floating
		}
	}
	if !d.Floating() {
		d.roomy = d.Illustrated && full && width >= 96 && height >= 38
		d.buildPanel(width)
	}
	if d.Illustrated {
		d.reserveLandscape(width, height)
	}
	return d.InstallCard
}

func (d *builder) buildPanel(width int) {
	w := d.Model
	title := d.Locale.T("dashboard.overview.service")
	inset := 2
	if w.Step == Source {
		title = d.Locale.T("dashboard.setup.coreTitle")
	}
	if d.Illustrated {
		inset = PanelInset(width)
	} else if w.Step == Source {
		width = min(width, 72)
		if width == 72 {
			inset = 3
		}
	}
	d.width = width
	if d.Compact {
		if reason := d.Issue; w.Step == Source && reason != "" {
			d.heading(layout.Crop(title, width), "", theme.Background)
			d.line(reason, theme.Warning)
			return
		}
		status, color := d.Status, d.StatusColor
		if w.Installed() {
			d.installHeader(title, theme.Background)
			row := d.TransferView.Row(w, "Mihomo", d.Now)
			status, color = row.State, row.StateColor
		} else {
			d.heading(layout.Crop(title, width), "", theme.Background)
		}
		d.Lines = append(d.Lines,
			layout.Crop(theme.Render("Mihomo   ", theme.Foreground, theme.Background, false)+theme.Render(status, color, theme.Background, false), width),
			theme.Render(layout.Crop(d.Locale.T("wizard.enlarge"), width), theme.Foreground, theme.Background, false),
		)
		if w.ReadingStatus() {
			d.Lines = append(d.Lines, theme.Render(layout.Crop(d.Locale.T("dashboard.setup.readingStatus"), width), theme.Muted, theme.Background, false))
		} else if w.Step == Installing && !w.Installed() {
			d.Lines = append(d.Lines, theme.Render(layout.Crop(d.TransferView.Phase(w), width), theme.Muted, theme.Background, false))
		}
		return
	}
	d.width = max(1, width-2*inset)
	if d.roomy {
		d.Blank()
	}
	if d.Illustrated {
		if steps := d.Steps(d.width, w.Installed()); steps != "" {
			d.Lines = append(d.Lines, steps, "")
			if d.roomy {
				d.Blank()
			}
		}
	}
	d.StatusRow = len(d.Lines)
	if w.Step != Source {
		d.installHeader(title, theme.Panel)
		resultGap := w.Step == Result && (w.Problem != "" || w.Result.GeoData == nil && !d.Floating())
		if d.roomy || !d.Illustrated || resultGap {
			d.Blank()
		}
	}
	switch w.Step {
	case Installing, Result:
		d.installJob()
	case Confirm:
		// An external installation can appear after the initial snapshot. Its
		// replacement still requires the same reviewed plan as core management.
		buttons := []modal.Action{{ID: "back", Label: d.Locale.T("wizard.back")}}
		if w.Plan.BlockedReason != "" {
			d.line(layout.Clean(d.Locale.Diagnostic(w.Plan.BlockedReason, w.Plan.BlockedDiagnostic)), theme.Error)
		} else {
			if w.Plan.ExistingVersion != "" {
				d.line(d.Locale.T("wizard.replace_summary"), theme.Warning)
				d.line(w.Plan.ExistingVersion+" → "+w.Plan.Release.Version, theme.Foreground)
			}
			buttons = append(buttons, modal.Action{ID: "install", Label: d.Locale.T("wizard.install")})
		}
		d.buttons(buttons...)
	case Source:
		d.installOptions(title)
	}
	if d.roomy {
		d.Blank()
	}
	d.Lines = widget.Panel(d.Lines, width, len(d.Lines)+2, inset, d.Controls.Dim)
	d.Panel.W, d.Panel.H = width, len(d.Lines)
	d.offsetControls(d.Panel.X+inset, 1)
}

func (d *builder) offsetControls(x, y int) {
	d.StatusRow += y
	if d.Clock.Label != "" {
		d.Clock.X += x
		d.Clock.Y += y
	}
	for i := range d.Targets {
		d.Targets[i].X += x
		d.Targets[i].Y += y
	}
}

func (d *builder) reserveLandscape(width, height int) {
	free := height - d.Panel.H
	if free < 5 {
		return
	}
	d.Panel.Y = free
	if d.Floating() {
		// Reserve at least one row on either side of the card. Give extra
		// rows to the lake only if the artwork keeps its integer scale.
		water := 2
		if d.roomy {
			water += min(3, sleepcat.SpareRows(width, free-2))
		}
		d.LakeRows = water / 2
		d.Panel.Y -= water - d.LakeRows
	} else if d.roomy && free >= 20 {
		d.LakeRows = 2
	}
	rows := make([]string, height)
	copy(rows[d.Panel.Y:], d.Lines)
	d.Lines = rows
	d.offsetControls(0, d.Panel.Y)
}
