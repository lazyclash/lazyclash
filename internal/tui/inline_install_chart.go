package tui

import (
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Keep the last eight seconds of the current archive attempt. Progress is
// normally reported at 10 Hz. An interrupted transfer freezes this trace.
const (
	installRateWindow = 8 * time.Second
	installRateGap    = 2 * time.Second
)

type installRate struct {
	at    time.Time
	bytes int64
	rate  float64
}

type installRates []installRate

func (h installRates) observe(p download.Progress, now time.Time) installRates {
	next := installRate{at: now, bytes: p.Downloaded, rate: p.BytesPerSecond}
	if next.rate < 0 || math.IsInf(next.rate, 0) || math.IsNaN(next.rate) {
		next.rate = 0
	}
	if len(h) > 0 {
		last := h[len(h)-1]
		delta := now.Sub(last.at)
		switch {
		case p.Downloaded < last.bytes:
			h = nil // The server restarted the download.
		case delta < 50*time.Millisecond || p.Downloaded == last.bytes:
			return h
		case delta > installRateGap:
			next.rate = 0 // Resume sampling after the gap.
		default:
			next.rate = float64(p.Downloaded-last.bytes) / delta.Seconds()
		}
	}
	for len(h) != 0 && now.Sub(h[0].at) > installRateWindow {
		h = h[1:]
	}
	// Earlier progress messages can still be on screen or in the queue.
	return append(h[:len(h):len(h)], next)
}

// Map timestamps to horizontal distance. A resumed byte offset is only a
// baseline. Draw neither an initial spike nor a line across missing samples.
func (h installRates) plot(width, height int) (cells []byte, tip int) {
	cells = make([]byte, width*height)
	tip = -1
	if len(h) == 0 || width == 0 || height == 0 {
		return
	}
	var peak float64
	for _, p := range h {
		peak = max(peak, p.rate)
	}
	if peak <= 0 {
		return
	}
	end := h[len(h)-1].at
	span := max(time.Second, end.Sub(h[0].at))
	plot := func(x, y int) {
		cells[y/4*width+x/2] |= layout.BrailleBit(x, y)
	}
	var prevX, prevY int
	for i, p := range h {
		if p.rate <= 0 {
			tip = -1
			continue
		}
		x := int(math.Round((1 - float64(end.Sub(p.at))/float64(span)) * float64(width*2-1)))
		y := int(math.Round((1 - 0.92*p.rate/peak) * float64(height*4-1)))
		if i > 0 && tip >= 0 {
			layout.RasterLine(prevX, prevY, x, y, plot)
		} else {
			plot(x, y)
		}
		prevX, prevY, tip = x, y, y/4
	}
	return
}

// The chart and label share the sky's row colours. Group adjacent glyphs
// with the same ink to keep the amount of terminal output small.
func (m *Model) installChart(h installRates, width int, sky []string, day, frozen bool) string {
	if width < 3 || len(sky) < 2 {
		return ""
	}
	ink, grid, marker := "#c4cfff", "#526c97", "#56e4ff"
	if day {
		ink, grid, marker = "#0a438d", "#78accb", "#005f9b"
	}
	label := m.tr("dashboard.setup.speed")
	if len(h) > 1 && !frozen {
		elapsed := h[len(h)-1].at.Sub(h[0].at)
		full := label + "  ·  " + m.tr("dashboard.setup.speedWindow", elapsed.Seconds())
		if ansi.StringWidth(full) <= width {
			label = full
		}
	}
	var chart strings.Builder
	chart.WriteString(theme.Render(layout.Pad(label, width), ink, sky[0], false))
	cols, rows := width-1, len(sky)-1
	cells, tip := h.plot(cols, rows)
	for y, bg := range sky[1:] {
		chart.WriteByte('\n')
		var line strings.Builder
		color := ink
		flush := func() {
			if line.Len() > 0 {
				chart.WriteString(theme.Render(line.String(), color, bg, false))
				line.Reset()
			}
		}
		for x, bits := range cells[y*cols : (y+1)*cols] {
			if bits == 0 && (y == rows-1 || y == rows/2 && x%2 == 0) {
				bits = 0xc0
				if color != grid {
					flush()
					color = grid
				}
			} else if bits != 0 && color != ink {
				flush()
				color = ink
			}
			if bits == 0 {
				line.WriteByte(' ')
			} else {
				line.WriteRune(0x2800 + rune(bits))
			}
		}
		flush()
		z := " "
		if y == tip && !frozen {
			z = "Z"
		}
		chart.WriteString(theme.Render(z, marker, bg, false))
	}
	return chart.String()
}
