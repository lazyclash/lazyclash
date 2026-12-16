package components

import (
	"cmp"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	LatencySamples = 8
	SlowLatencyMS  = 150
)

// The core reports failed probes as zero without a reason. Manual tests
// can additionally identify timeouts.
type LatencySample struct {
	Millis  int
	Timeout bool
}

type LatencyHistory struct {
	values [LatencySamples]LatencySample
	count  int
}

func (h LatencyHistory) Len() int { return h.count }

// Samples returns a snapshot ordered from oldest to newest.
func (h LatencyHistory) Samples() []LatencySample { return h.values[:h.count] }

func (h *LatencyHistory) Add(ms int) {
	h.append(LatencySample{Millis: ms})
}

func (h *LatencyHistory) AddTimeout() {
	h.append(LatencySample{Timeout: true})
}

func (h *LatencyHistory) append(sample LatencySample) {
	if h.count == len(h.values) {
		copy(h.values[:], h.values[1:])
	} else {
		h.count++
	}
	h.values[h.count-1] = sample
}

// Tooltip shows completed samples oldest first. The caller supplies the
// same color rule as its current reading, with zero for unsuccessful probes.
func (h LatencyHistory) Tooltip(title, timeout, failed string, monochrome bool, color func(int) string) string {
	var text strings.Builder
	text.WriteString(title)
	text.WriteByte('\n')
	for i, sample := range h.Samples() {
		if i > 0 {
			text.WriteString("  ")
		}
		label := failed
		if sample.Timeout {
			label = timeout
		} else if sample.Millis > 0 {
			label = strconv.Itoa(sample.Millis)
		}
		if !monochrome {
			label = lipgloss.NewStyle().Foreground(lipgloss.Color(color(sample.Millis))).Render(label)
		}
		text.WriteString(label)
	}
	return text.String()
}

type LatencyStyle uint8

const (
	LatencyValue LatencyStyle = iota
	LatencyTrend
)

// Latency keeps the current label readable even when the history cannot fit.
type Latency struct {
	Style                 LatencyStyle
	History               LatencyHistory
	Label, Color, Surface string
	Fast, Slow, Failed    string
}

// Width includes only visible cells, so the same span can be used for clicks.
func (l Latency) Width(room int) int {
	label := ansi.StringWidth(l.Label)
	if n := min(l.History.count, room-label-1); l.Style == LatencyTrend && n >= 2 {
		return label + 1 + n
	}
	return min(max(0, room), label)
}

func (l Latency) View(room int) string {
	bg := cmp.Or(l.Surface, theme.Background)
	label := theme.Render(layout.Crop(l.Label, max(0, room)), cmp.Or(l.Color, theme.Foreground), bg, false)
	n := l.Width(room) - ansi.StringWidth(l.Label) - 1
	if n < 2 {
		return label
	}
	var trend strings.Builder
	for _, sample := range l.History.values[l.History.count-n : l.History.count] {
		ms := sample.Millis
		glyph, fg := "·", cmp.Or(l.Failed, theme.Error)
		if ms > 0 {
			// Thirty milliseconds per step, capped at six eighths of a row.
			glyph = string(rune('▁' + min(5, ms/30)))
			fg = cmp.Or(l.Fast, theme.Success)
			if ms >= SlowLatencyMS {
				fg = cmp.Or(l.Slow, theme.Warning)
			}
		}
		trend.WriteString(theme.Render(glyph, fg, bg, false))
	}
	return trend.String() + theme.Render(" ", theme.Foreground, bg, false) + label
}
