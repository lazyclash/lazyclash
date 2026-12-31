package settings

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type GeoView struct {
	Locale                               i18n.Localizer
	Files                                []app.GeoFile
	Running, Busy, Auto, Failed, Reading bool
	Method, Interval, Message, Spinner   string
	Progress                             map[string]download.Progress
}

func (v GeoView) Summary() string {
	if v.Reading {
		return v.Locale.T("geo.reading")
	}
	if len(v.Files) == 0 {
		return ""
	}
	ready := 0
	for _, file := range v.Files {
		if file.State == app.GeoReady {
			ready++
		}
	}
	return v.Locale.T("geo.ready", ready, len(v.Files))
}

func geoText(value, color string) string {
	return theme.Render(value, color, theme.ModalBackground, false)
}

func (v GeoView) status(file app.GeoFile) (string, string) {
	tr := v.Locale.T
	if p, ok := v.Progress[file.Filename]; ok && (v.Busy || file.State != app.GeoReady) {
		switch p.FileStatus {
		case download.FileFailed:
			return tr("geo.state.failed"), theme.Error
		case download.FileTimedOut:
			return tr("geo.state.timeout"), theme.Error
		case download.FileStaged:
			if v.Busy {
				return tr("geo.state.staged"), theme.Accent
			}
		case download.FileComplete:
			if v.Busy {
				return tr("geo.state.ready"), theme.Success
			}
		case "":
			if v.Busy {
				if p.Total > 0 {
					return fmt.Sprintf("%.0f%%", 100*float64(p.Downloaded)/float64(p.Total)), theme.Accent
				}
				return v.Spinner + " " + tr("geo.state.downloading"), theme.Accent
			}
		}
	}
	switch file.State {
	case app.GeoReady:
		return tr("geo.state.ready"), theme.Success
	case app.GeoInvalid:
		return tr("geo.state.invalid"), theme.Error
	case app.GeoUntracked:
		return tr("geo.state.untracked"), theme.Warning
	default:
		return tr("geo.state.missing"), theme.Muted
	}
}

func (v GeoView) Body(width, height int) layout.Block {
	var b layout.Block
	tr := v.Locale.T
	add := func(row string) { b.Lines = append(b.Lines, layout.Crop(row, width)) }
	wide := width >= 54
	gap := wide && height >= 15 || !wide && height >= 19
	route := tr("wizard.method." + v.Method)
	if v.Running {
		route = tr("geo.method.core")
	}
	schedule := tr("dashboard.control.off")
	if v.Auto {
		schedule = tr("settings.hours", v.Interval)
	}
	if gap {
		b.Blank()
	}
	if height >= 7 {
		add(layout.Pair(geoText(tr("geo.method"), theme.Muted), geoText(route, theme.Foreground), width))
	}
	if height >= 9 {
		add(layout.Pair(geoText(tr("settings.geoAutoUpdate"), theme.Muted), geoText(schedule, theme.Foreground), width))
		b.Blank()
	}
	table := func(name, source, size, status string) string {
		return layout.Pad(name, 17) + layout.Pad(source, 15) + layout.Pair(size, status, width-32)
	}
	if wide && height >= 10 {
		add(geoText(table(tr("geo.file"), tr("geo.source"), tr("geo.size"), tr("geo.status")), theme.Muted))
	}
	// The catalog is fixed. Render its rows immediately, without implying
	// that an unchecked database is missing or has a particular source.
	pending := v.Reading && len(v.Files) == 0
	if pending {
		for _, name := range app.DefaultGeoFiles() {
			v.Files = append(v.Files, app.GeoFile{Filename: name})
		}
	}
	for _, file := range v.Files {
		if gap {
			b.Blank()
		}
		source := tr("geo.source.custom")
		if file.DefaultSource {
			source = tr("geo.source.default")
		}
		size := "—"
		if file.Size > 0 {
			size = termtext.Bytes(file.Size)
		}
		state, color := v.status(file)
		if pending {
			source, state, color = "—", "—", theme.Muted
		}
		p := v.Progress[file.Filename]
		if v.Busy && p.Detail != "" && p.Downloaded > 0 {
			size = termtext.Bytes(p.Downloaded)
			if p.FileStatus == "" {
				rate := termtext.Rate(int64(p.BytesPerSecond))
				if wide && width >= 32+ansi.StringWidth(size+rate+state)+3 {
					state = rate + "  " + state
				} else if !wide && height >= 13 {
					size += "  " + rate
				}
			}
		}
		status := geoText(state, color)
		name := geoText(file.Filename, theme.Foreground)
		if wide {
			add(table(name, geoText(source, theme.Muted), size, status))
		} else if height >= 13 {
			add(layout.Pair(name, status, width))
			add(geoText(layout.Pair("  "+source, size, width), theme.Muted))
		} else {
			// Keep provenance visible on short terminals, even if there
			// isn't room for both the file size and a long error label.
			left := layout.Pad(name, 13) + geoText(source, theme.Muted)
			if ansi.StringWidth(left+size+status)+2 <= width {
				left += " " + size
			}
			add(layout.Pair(left, status, width))
		}
	}
	if len(v.Files) == 0 && height >= 9 {
		for range 4 {
			b.Blank()
		}
	}
	message, color := v.Message, theme.Muted
	switch {
	case v.Busy:
		message = v.Spinner + " " + tr(GeoAction(v.Running, false))
		color = theme.Accent
	case v.Failed:
		color = theme.Error
	case message == "" && v.Running:
		message = tr("geo.hint.running")
	case message == "":
		message = tr("geo.hint.stopped")
	}
	if height-len(b.Lines) >= 3 {
		b.Blank()
	}
	lines := strings.Split(layout.Wrap(message, width), "\n")
	room := height - len(b.Lines)
	for i, line := range lines {
		if i >= room {
			break
		}
		if i == room-1 && len(lines) > room {
			line = layout.Crop(line, max(0, width-1)) + "…"
		}
		add(geoText(line, color))
	}
	if len(b.Lines) > height {
		b.Lines = b.Lines[:height]
	}
	return b
}
