package overview

import (
	"image/color"
	"sync"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Skyline caches the last composition of each row, before the sidebar,
// focus outline and overlays. Only changing readings need recomposition.
type Skyline struct {
	left, width int
	rows        []skylineRow
}

type skylineRow struct{ source, painted string }

// Paint anchors the sky to the viewport. As the traffic card scrolls up,
// clip the scenery at its top edge without rescaling the remaining rows.
func (s *Skyline) Paint(rows []string, g frame.Geometry, cards []layout.Region, scroll int) {
	chart, ok := layout.Find(cards, "overview.card.dashboard.traffic.title")
	height := g.Y + min(g.Height, chart.Y)
	if !ok || height < 14 || g.Width < 56 {
		return
	}
	left := 0
	if g.Sidebar {
		left = frame.SidebarWidth
	}
	width := g.X + g.Width + 1 - left
	if s.left != left || s.width != width || len(s.rows) != height {
		s.left, s.width = left, width
		s.rows = make([]skylineRow, height)
	}
	limit := min(height, g.Y+max(0, chart.Y-scroll), len(rows))
	for y, line := range rows[:limit] {
		cache := &s.rows[y]
		if cache.source != line {
			cache.source = line
			cache.painted = s.paintLine(line, y)
		}
		rows[y] = cache.painted
	}
}

var (
	panelInk  = color.RGBAModel.Convert(lipgloss.Color(theme.Panel))
	canvasInk = color.RGBAModel.Convert(lipgloss.Color(theme.Background))
)

func (s *Skyline) paintLine(line string, y int) string {
	lines := uv.NewStyledString(line).Lines(ansi.GraphemeWidth)
	if len(lines) != 1 {
		return line
	}
	cells := lines[0]
	strip := &nightSky()[y*skyRows/len(s.rows)]
	x := -s.left
	for i := range cells {
		cell := &cells[i]
		col := x
		x += cell.Width
		if col < 0 || col >= s.width {
			continue
		}
		pixel := &strip[col*skyCols/s.width]
		// Unstyled spaces between cards get the surrounding canvas colour.
		ink := &pixel.canvas
		if cell.Style.Bg != nil {
			bg := color.RGBAModel.Convert(cell.Style.Bg)
			if bg == panelInk {
				ink = &pixel.panel
			} else if bg != canvasInk {
				continue // Controls and selections keep their own colours.
			}
		}
		// Keep spaces next to text intact, including the extra cell used
		// by some terminal fonts to display an overhanging icon.
		cell.Style.Bg = ink.flat
		if ink.top != ink.bottom && cell.Content == " " && i > 0 && i+1 < len(cells) &&
			(cells[i-1].Content == " " || cells[i-1].Content == "▀") && cells[i+1].Content == " " {
			cell.Content, cell.Style.Fg, cell.Style.Bg = "▀", ink.top, ink.bottom
		}
	}
	return cells.Render()
}

// Each source cell has two vertical pixels. Keep a flat shade for cells
// occupied by text and for smooth portions of the sky.
const (
	skyCols = 155
	skyRows = 33
)

type skyInk struct{ top, bottom, flat color.RGBA }
type skyCell struct{ panel, canvas skyInk }

func skyShades(a, b color.RGBA) skyInk {
	average := func(a, b uint8) uint8 { return uint8((int(a) + int(b) + 1) / 2) }
	delta := func(a, b uint8) uint8 { return max(a, b) - min(a, b) }
	flat := color.RGBA{average(a.R, b.R), average(a.G, b.G), average(a.B, b.B), 255}
	// Don't emit a block and a second colour for imperceptible gradients.
	if max(delta(a.R, b.R), delta(a.G, b.G), delta(a.B, b.B)) <= 4 {
		a, b = flat, flat
	}
	return skyInk{a, b, flat}
}

var nightSky = sync.OnceValue(func() *[skyRows][skyCols]skyCell {
	art := drawSkyline()
	scene := new([skyRows][skyCols]skyCell)
	for y := range scene {
		for x := range scene[y] {
			shade := func(base, offset duskRGB) skyInk {
				pixel := func(v int) color.RGBA {
					fade := min(1.0, float64(x+1)/5, float64(skyCols+1-x)/4, float64(2*skyRows-v)/5)
					return base.mix(art[v][x].add(offset, 1), .68*fade).rgba()
				}
				return skyShades(pixel(2*y), pixel(2*y+1))
			}
			scene[y][x] = skyCell{
				panel:  shade(duskRGB{26, 19, 44}, duskRGB{}),
				canvas: shade(duskRGB{37, 25, 52}, duskRGB{11, 6, 9}),
			}
		}
	}
	return scene
})
