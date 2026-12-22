package frame

import (
	"image/color"
	"sync"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Skyline caches the last composition of each row, before the sidebar,
// focus outline and overlays. Only changing readings need recomposition.
type Skyline struct {
	left, width int
	scene       *skyScene
	rows        []skylineRow
}

type skylineRow struct{ source, painted string }

// Paint anchors the sky to the viewport. Only the overview clips the
// scenery as its traffic chart scrolls up. Lists scroll over a fixed sky.
func (s *Skyline) Paint(rows []string, g Geometry, page string, cards []layout.Region, scroll int) {
	// Reserve the gutter beside the sidebar. Use the entire canvas,
	// including any optional range label, when groups expand or collapse.
	left := g.X - 1
	height, limit := len(rows), len(rows)
	var load func() *skyScene
	switch page {
	case "overview":
		chart, ok := layout.Find(cards, "overview.card.dashboard.traffic.title")
		if !ok {
			return
		}
		load = nightSky
		left = g.X - 2
		height = min(height, g.Y+chart.Y)
		limit = min(limit, g.Y+max(0, chart.Y-scroll))
	case "profiles":
		load = profileSky
	case "proxies", "settings":
		load = quietSky
	case "connections", "rules":
		load = tableSky
	case "logs":
		load = logSky
	default:
		return
	}
	if height < 14 || g.Width < 56 {
		return
	}
	width := g.X + g.Width + 1 - left
	scene := load()
	if s.left != left || s.width != width || len(s.rows) != height || s.scene != scene {
		s.left, s.width, s.scene = left, width, scene
		s.rows = make([]skylineRow, height)
	}
	for y, line := range rows[:min(height, limit)] {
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
	strip := &s.scene.rows[y*skyRows/len(s.rows)]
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
			// Compact connections and focused rules use Panel as a
			// selection colour. Keep those rows and table headings solid.
			if s.scene.city && bg == panelInk {
				ink = &pixel.panel
			} else if bg != canvasInk {
				continue // Controls and selections keep their own colours.
			}
		}
		// Keep spaces next to text intact, including the extra cell used
		// by some terminal fonts to display an overhanging icon.
		cell.Style.Bg = ink.flat
		if s.scene.city && ink.top != ink.bottom && cell.Content == " " && i > 0 && i+1 < len(cells) &&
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
type skyScene struct {
	city bool
	rows [skyRows][skyCols]skyCell
}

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

// Strength is relative to the overview. Tables and logs use background
// colours only, so copying a row never picks up decorative characters.
var (
	nightSky   = sync.OnceValue(func() *skyScene { return buildSky(cityLights, 1) })
	profileSky = sync.OnceValue(func() *skyScene { return buildSky(cityLights, .8) })
	quietSky   = sync.OnceValue(func() *skyScene { return buildSky(insetTowers, .6) })
	tableSky   = sync.OnceValue(func() *skyScene { return buildSky(starsOnly, .3) })
	logSky     = sync.OnceValue(func() *skyScene { return buildSky(gradientOnly, .15) })
)

func buildSky(detail skyDetail, strength float64) *skyScene {
	art := drawSkyline(detail)
	scene := &skyScene{city: detail == cityLights || detail == insetTowers}
	for y := range scene.rows {
		for x := range scene.rows[y] {
			shade := func(base, offset duskRGB) skyInk {
				pixel := func(v int) color.RGBA {
					fade := 1.0
					if detail != gradientOnly {
						fade = min(fade, float64(x+1)/5, float64(skyCols+1-x)/4, float64(2*skyRows-v)/5)
					}
					return base.mix(art[v][x].add(offset, 1), .68*strength*fade).rgba()
				}
				return skyShades(pixel(2*y), pixel(2*y+1))
			}
			cell := &scene.rows[y][x]
			cell.canvas = shade(duskRGB{37, 25, 52}, duskRGB{11, 6, 9})
			if scene.city {
				cell.panel = shade(duskRGB{26, 19, 44}, duskRGB{})
			}
		}
	}
	return scene
}
