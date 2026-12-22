package tui

import (
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	sunsetPeriod = 48 // Twelve seconds at four frames per second.
	firstRipple  = 7
)

type sunsetTick struct{ phase int }

type sunsetMotion struct {
	phase              int
	pending            *sunsetTick
	top, first, height int // Visible rows in the dashboard and in the illustration.
}

func (s sunsetMotion) lines(phase int) []string {
	return sunsetFrames()[phase][s.first : s.first+s.height]
}

func (g sidebarLayout) drawSunset(rows []string, o dashboardOptions) {
	s := &sunsetMotion{}
	if o.Sidebar != nil {
		s = &o.Sidebar.sunset
	}
	// Reserve both readings even when stopped, plus a gap above and below.
	space := g.footerHeight - (sidebarStatusAndRates + 2)
	limit := space - 2
	if o.EffectiveTheme != prefs.ThemeGTAVI || limit < 8 || g.width != frame.SidebarWidth || o.PlainButtons || o.Monochrome || o.Dim {
		s.height = 0
		return
	}
	frames := sunsetFrames()
	if len(frames) == 0 {
		s.height = 0
		return
	}
	if h := min(limit, len(frames[0])); h != s.height {
		s.height, s.pending = h, nil // Newly visible ripples may need an earlier tick.
	}
	s.first = (len(frames[0]) - s.height) / 2
	s.top = g.menuY + g.height + (space-s.height)/2
	for i, line := range s.lines(s.phase) {
		layout.PutRows(rows, 0, s.top+i, line, o.Width)
	}
}

func (m *Model) sunsetVisible() bool {
	return m.sidebar.sunset.height > 0 && !m.scene.blurred && m.about == nil &&
		m.contentLayer() == layerPage && m.logoIntroVisible()
}

func (m *Model) syncSunset() tea.Cmd {
	s := &m.sidebar.sunset
	if !m.sunsetVisible() {
		s.pending = nil
		return nil
	}
	if s.pending != nil {
		return nil
	}
	// Short terminals can show just the slowest ripple. Sleep through
	// changes below the crop instead of waking the whole terminal.
	current := s.lines(s.phase)
	for steps := 1; steps < sunsetPeriod; steps++ {
		phase := (s.phase + steps) % sunsetPeriod
		if !slices.Equal(current, s.lines(phase)) {
			tick := &sunsetTick{phase: phase}
			s.pending = tick
			return tea.Tick(time.Duration(steps)*time.Second/4, func(time.Time) tea.Msg { return tick })
		}
	}
	return nil
}

func (m *Model) advanceSunset(tick *sunsetTick) tea.Cmd {
	s := &m.sidebar.sunset
	if tick == nil || tick != s.pending {
		return nil
	}
	s.pending = nil
	if !m.sunsetVisible() {
		return nil
	}
	before := s.lines(s.phase)
	s.phase = tick.phase
	after := s.lines(s.phase)
	// Replace intact prefixes only. A tooltip may cover part of a ripple.
	// Leave the page, including its scroll position and hit boxes, alone.
	rows := strings.Split(m.screen, "\n")
	for i, line := range before {
		y := s.top + i
		if line == after[i] || y >= len(rows) {
			continue
		}
		if tail, ok := strings.CutPrefix(rows[y], line); ok {
			rows[y] = after[i] + tail
		}
	}
	m.screen = strings.Join(rows, "\n")
	return m.syncSunset()
}

func moveSunset(phase, y int, glyphs []rune, fg []byte) {
	// A single star brightens for three ticks. The lower star remains
	// visible even when the outer sky is cropped on short screens.
	if y < 2 {
		stars := [...]struct{ row, col, start int }{{0, 10, 5}, {1, 17, 16}, {0, 10, 30}, {1, 17, 41}}
		for _, star := range stars {
			if t := phase - star.start; y == star.row && t >= 0 && t < 3 {
				fg[star.col] = "sAs"[t]
				if t == 1 {
					glyphs[star.col] = '✦'
				}
			}
		}
		return
	}
	if y < firstRipple {
		return
	}
	// Only the light moves. Keep the water's depth gradient and the
	// shoreline fixed. Near ripples travel faster than distant ones.
	wave := [...]int{0, 1, 1, 0, 0, -1, -1, 0}
	// Each strip completes a whole number of waves in the loop.
	interval := [...]int{6, 3, 2, 1}
	step := phase / interval[y-firstRipple]
	shift := func(left, right, offset int) {
		dx := wave[(step+offset)%len(wave)]
		switch dx {
		case 1:
			copy(fg[left+1:right], fg[left:right-1])
			copy(glyphs[left+1:right], glyphs[left:right-1])
		case -1:
			copy(fg[left:right-1], fg[left+1:right])
			copy(glyphs[left:right-1], glyphs[left+1:right])
		}
	}
	if y == firstRipple {
		shift(9, 16, 2) // Keep the palm's headland still.
		return
	}
	shift(0, 8, 3)
	shift(8, 16, 0)
	shift(16, 20, 7)
}

// Each row is a stencil with a foreground and a background key per cell.
// Partial blocks shape the palm, striped sun and low headland. The four
// water rows taper into the sidebar below the horizon.
var sunsetFrames = sync.OnceValue(func() [][]string {
	type stencil struct{ glyphs, fg, bg string }
	rows := [...]stencil{
		{"          ✦         ", "..........p.........", "...................."},
		{"▁▃▅▃▗▅▇▆▃▁▆▆▆▆▆▆▆·▆▆", "..........3333333p33", "33333333332222222322"},
		{"▃▅▃▙▛▘▃▅▃▄▆▇▇▇▆▄▁▄▆▆", ".........AAAAAAAB555", "44444444444444444444"},
		{"▘▗▛ ▛▀▜▖▄▄▄▄▄▄▄▄▄▆━━", "........CCCCCCCCCC77", "555.555CBBBBBBBBB566"},
		{"▗▛▘▌▝▜▖▄▄▄▄▄▄▄▄▄▄▄▌▄", ".......EEEEEEEEEEED7", "6666666DDDDDDDDDDD66"},
		{"▘ ▗▘ ▝▌▆▆▆▆▆▆▆▆▆▆▆▘▄", ".8..8..eeeeeeeeeeeE8", "788888E5555555555577"},
		{"▅▆▟▅▄▂▁▁▃▅▅▅▅▅▅▅▃▁▂▃", ".......gFFFFFFFFFggg", "88888888555555555788"},
		{"▔▔▔▔▔▔▔━━━━━━━━━━━━━", ".......tqKpFECEFKtqt", "WWWWWTTTT3ig5fg33TTT"},
		{"──▔▔▔▔▔▔━━▔▔▔▔▔━━▔▔▔", "wwwtqtwVKGpFEFpKVqtw", "11TTTTThMM34G43MhTTT"},
		{"──  ▔▔▔▔ ▔▔━━━▔▔▔▔──", "ww..tqtK.gGFPFGgwvww", "...................."},
		{"   ▔▔ ▔  ▔▔▔▔▔  ▔▔  ", "...ww.v..gGpjf..tw..", "...................."},
	}
	ink := map[byte]string{
		'.': theme.SidebarBackground, '1': "#1c1136", '2': "#30194f",
		'3': "#4e246f", '4': "#722d8c", '5': "#9a327e", '6': "#c33f84", '7': "#e85a90", '8': "#fb878a",
		'A': "#fff2b4", 'B': "#ffdd92", 'C': "#ffc580", 'D': theme.Focus,
		'E': theme.PrimaryButtonBackground, 'e': "#ff6e83", 'F': "#ff6aa9",
		'P': "#ffada5", 'G': "#b34085", 'f': "#85306e", 'g': "#532761", 'j': "#e83a8e",
		'T': "#29204d", 'v': "#474384", 'V': "#685194", 'h': "#361d54", 'i': "#492050",
		'W': "#211338", 'M': "#33164f", 'K': "#9959b0", 't': "#438cb1", 'w': "#343269",
		'p': theme.Accent, 'q': theme.TrafficDownloadColor, 's': theme.PageTitleForeground,
	}
	// Share identical scanlines across the loop, including the palm and sun.
	cache := make(map[stencil]string)
	frames := make([][]string, sunsetPeriod)
	for phase := range frames {
		lines := make([]string, len(rows))
		frames[phase] = lines
		for y, row := range rows {
			glyphs, fg := []rune(row.glyphs), []byte(row.fg)
			moveSunset(phase, y, glyphs, fg)
			key := stencil{string(glyphs), string(fg), row.bg}
			if line, ok := cache[key]; ok {
				lines[y] = line
				continue
			}
			// Omit the whole scene if the cells don't line up, e.g. wide blocks.
			if len(glyphs) != len(fg) || len(glyphs) != len(row.bg) || ansi.StringWidth(key.glyphs) != frame.SidebarWidth {
				return nil
			}
			var line strings.Builder
			for x := 0; x < len(glyphs); {
				end := x + 1
				for end < len(glyphs) && fg[end] == fg[x] && row.bg[end] == row.bg[x] {
					end++
				}
				line.WriteString(theme.Render(string(glyphs[x:end]), ink[fg[x]], ink[row.bg[x]], false))
				x = end
			}
			lines[y] = line.String()
			cache[key] = lines[y]
		}
	}
	return frames
})
