package tui

import (
	"image"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) overlayBounds(yield func(image.Rectangle) bool) {
	if b := regionBox(m.tooltip.bounds); !b.Empty() && !yield(b) {
		return
	}
	if m.menu.IsOpen() && !yield(menuBox(m.menu.Frame())) {
		return
	}
	if m.notification.Panel.Open && !yield(regionBox(m.notification.Panel.Bounds)) {
		return
	}
	for _, n := range m.notification.Overlays {
		if !yield(regionBox(n.Bounds)) {
			return
		}
	}
}

// The paint pass only owns margins, borders and rails. Inspect the final
// cells before painting, so clipped content and overlays keep their text.
type surfacePainter struct {
	m         *Model
	cell      image.Point
	light     bool
	drawer    bool
	behind    bool
	covers    []image.Rectangle
	corners   widget.CornerPixels
	underlays []tea.Image
	rows      []string
	images    []tea.Image
}

func (p *surfacePainter) profile() colorprofile.Profile {
	if p.behind {
		return p.m.pageImageProfile()
	}
	return p.m.colorProfile
}

func (m *Model) surfaceImages(g frame.Geometry, cards []layout.Region, base, underTooltip string, behind pageBackdrop) []tea.Image {
	if m.lowColor() || !m.capabilities.CanRenderImages() {
		return nil
	}
	p := surfacePainter{m: m, cell: m.capabilities.CellSize(), light: m.effectiveTheme() == prefs.ThemeLight,
		drawer: m.sidebarOpen && !g.Sidebar, rows: strings.Split(m.screen, "\n"), covers: slices.Collect(m.overlayBounds)}
	screen := image.Rect(0, 0, m.width, m.height)
	outer := theme.Background
	if !m.dialogLayerOpen() {
		outer = p.page(g, cards, m.painted, m.targets)
	} else if m.showsBackdrop() || behind.parent != nil {
		back := p
		back.behind = true
		if m.about != nil {
			back.images = behind.images
		} else {
			back.rows = strings.Split(behind.screen, "\n")
			back.page(g, cards, behind.controls, behind.targets)
			back.fields(behind.controls, screen)
		}
		p.images = back.backdrop(behind)
		p.corners = back.corners
	}
	d := m.dialogBounds
	if parent := behind.parent; parent != nil {
		d = parent.front
		editor := p
		editor.behind = true
		editor.rows = strings.Split(parent.screen, "\n")
		editor.dialog(parent.bounds, behind.screen, screen)
		editor.fields(parent.controls, screen)
		p.images = editor.underDialog(parent.controls, d, behind.shade)
		p.corners = editor.corners
	}
	p.clipUnderlays()
	if p.dialog(d, base, screen) {
		outer = modalBackground
	}
	p.fields(m.painted, screen)
	if popup := m.menu.Frame(); m.menu.IsOpen() && popup.Edge != "" {
		p.panel(panelSpec{box: menuBox(popup), surface: theme.Raised, outer: outer, edge: popup.Edge, menu: &popup}, screen)
	}
	tip := regionBox(m.tooltip.bounds)
	for _, n := range m.notification.Overlays {
		box := regionBox(n.Bounds)
		if n.Face.Style != widget.NotificationRail || m.notification.Panel.Open ||
			m.menu.IsOpen() && box.Overlaps(menuBox(m.menu.Frame())) || box.Overlaps(tip) {
			continue
		}
		p.floating(box, n.Face.Background, n.Face.Signal, n.Underlay)
	}
	if !tip.Empty() {
		p.floating(tip, theme.TooltipBackground, "", cornerBackgrounds(strings.Split(underTooltip, "\n"), m.width, tip))
	}
	return p.images
}

// Keep the visible backdrop until the final overlay pass. A notification
// may straddle a shaded plot and a dialog, each with its own pixel origin.
func (p *surfacePainter) clipUnderlays() {
	if len(p.covers) == 0 {
		return
	}
	if p.m.dialogLayerOpen() {
		p.underlays, p.images = p.images, nil
		for _, img := range p.underlays {
			p.images = terminal.AppendVisible(p.images, img, p.covers...)
		}
	} else if r := p.m.chartImage; r.Image != nil && slices.ContainsFunc(p.covers, r.Clip.Overlaps) {
		// Keep the strip identity so a change at the other end of the
		// graph doesn't invalidate an unrelated tooltip.
		p.underlays = p.m.capabilities.AppendRaster(p.underlays, r)
	}
}

func (p *surfacePainter) overlayCorners(box image.Rectangle) (pixels widget.CornerPixels) {
	for _, img := range p.underlays {
		p.sampleCorners(&pixels, box, img)
	}
	return pixels
}

func (p *surfacePainter) dialog(d layout.Region, base string, screen image.Rectangle) bool {
	if d.W <= 0 || d.H <= 0 || d.W >= p.m.width || d.H >= p.m.height {
		return false
	}
	edge := ""
	if p.light {
		edge = theme.Border
	}
	p.panel(panelSpec{box: regionBox(d), surface: modalBackground, outer: theme.BackdropBackground, edge: edge, backdrop: base}, screen)
	return true
}

func (p *surfacePainter) page(g frame.Geometry, cards []layout.Region, controls widget.Painted, targets []layout.Region) string {
	m := p.m
	outer := theme.Background
	bounds := image.Rect(g.X, g.Y, g.X+g.Width, g.Y+g.Height)
	widthAt := make(map[image.Point]int, len(cards))
	for _, card := range cards {
		widthAt[image.Pt(card.X, card.Y)] = card.W
	}
	for _, card := range cards {
		edge := ""
		if m.inputLayer() == layerPage && m.page == "overview" && card.ID != "" && card.ID == m.pagePointer.Keyboard(m.focus) {
			edge = theme.Focus
		}
		box := image.Rect(0, 0, card.W, card.H).Add(image.Pt(g.X+card.X, g.Y+card.Y-m.scroll))
		adjacent := widthAt[image.Pt(card.X, card.Y+card.H)] == card.W
		p.panel(panelSpec{box: box, surface: theme.Panel, outer: theme.Background, edge: edge, adjacent: adjacent}, bounds)
		if m.menu.IsOpen() && menuBox(m.menu.Frame()).In(box) {
			outer = theme.Panel
		}
	}
	if g.Sidebar {
		p.navigation(targets)
	}
	p.scrollbars(targets)
	for _, corner := range controls.Corners {
		box := image.Rect(corner.X, corner.Y, corner.X+corner.Width, corner.Y+1)
		if box.In(bounds) && (!p.drawer || box.Min.X >= frame.SidebarWidth) {
			p.put(corner.Image(p.cell, p.profile(), p.light), box, "", false)
		}
	}
	return outer
}

func (p *surfacePainter) navigation(targets []layout.Region) {
	nav, ok := layout.Find(targets, "nav."+p.m.page)
	if !ok {
		return
	}
	if _, scrolling := layout.Find(targets, sidebarScrollRailID); scrolling {
		return // The rail owns the rightmost column.
	}
	x, top := nav.X+nav.W-1, nav.Y-1
	if nav.H == 2 {
		top++ // The selection begins halfway through its first row.
	}
	corner := func(y int, above bool, spacer string) {
		box := image.Rect(x, y, x+1, y+1)
		// The footer can use the last spacer for rates instead.
		shared := nav.H == 2 && p.matches(box, spacer)
		if !shared {
			spacer = " "
		}
		p.put(widget.NavigationCorner(p.cell, above, shared, p.profile(), p.light), box, spacer, false)
	}
	corner(top, true, "▄")
	corner(nav.Y+nav.H, false, "▀")
}

func (p *surfacePainter) fields(controls widget.Painted, screen image.Rectangle) {
	for _, f := range controls.Frames {
		box := image.Rect(f.X, f.Y, f.X+f.Width, f.Y+f.Height)
		if box.In(screen) {
			p.panel(panelSpec{box: box, surface: f.Surface, outer: f.Surface, edge: f.Edge, inset: true}, screen)
		}
	}
}

func menuBox(popup widget.MenuFrame) image.Rectangle {
	return regionBox(popup.Bounds)
}

func regionBox(b layout.Region) image.Rectangle {
	return image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H)
}

type panelSpec struct {
	box                  image.Rectangle
	surface, outer, edge string
	backdrop             string
	inset, adjacent      bool
	menu                 *widget.MenuFrame
}

// An overlay can straddle a card, a gutter and the sidebar. Sample just
// the two boundary rows before it replaces the cells at its four corners.
func cornerBackgrounds(rows []string, width int, box image.Rectangle) [4]color.Color {
	var colors [4]color.Color
	for i, y := range []int{box.Min.Y, box.Max.Y - 1} {
		if y < 0 || y >= len(rows) {
			continue
		}
		line := uv.NewScreenBuffer(width, 1)
		uv.NewStyledString(rows[y]).Draw(line, line.Bounds())
		for j, x := range []int{box.Min.X, box.Max.X - 1} {
			if c := line.CellAt(x, 0); c != nil && c.Style.Bg != nil {
				colors[i*2+j] = c.Style.Bg
			}
		}
	}
	return colors
}

func (p *surfacePainter) backgrounds(colors [4]color.Color) [4]color.Color {
	for i, c := range colors {
		if c != nil {
			colors[i] = theme.BackgroundForProfile(c, p.profile(), p.light)
		}
	}
	return colors
}

// A hint or notification can be just one line high. Only its padding
// and signal stripe are paintable, never its message or dismiss button.
func (p *surfacePainter) floating(box image.Rectangle, fill, stripe string, colors [4]color.Color) {
	if box.Dx() < 3 || box.Dy() < 1 || !box.In(image.Rect(0, 0, p.m.width, p.m.height)) {
		return
	}
	panel := widget.NewPanelImage(box.Size(), p.cell, fill, theme.Background, "", p.m.colorProfile, p.light).CornerColors(p.backgrounds(colors))
	if stripe != "" {
		panel = panel.WithRail(max(1, (p.cell.X+2)/4), theme.ForegroundForProfile(lipgloss.Color(stripe), p.m.colorProfile, p.light))
	}
	corners := p.overlayCorners(box)
	for _, x := range []int{box.Min.X, box.Max.X - 1} {
		allowed := " "
		if stripe != "" && x == box.Min.X {
			allowed = "▎"
		}
		side := image.Rect(x, box.Min.Y, x+1, box.Max.Y)
		// On compact notices the last cell can be the icon's right padding.
		if stripe != "" && x == box.Max.X-1 && p.iconOverlaps(side) {
			continue
		}
		start := (x - box.Min.X) * p.cell.X
		p.put(panel.Piece(image.Rect(start, 0, start+p.cell.X, box.Dy()*p.cell.Y)).Over(corners), side, allowed, true)
	}
}

func (p *surfacePainter) iconOverlaps(box image.Rectangle) bool {
	for _, icon := range p.m.painted.Icons {
		if box.Overlaps(image.Rect(icon.X, icon.Y, icon.X+icon.Width, icon.Y+icon.Height())) {
			return true
		}
	}
	return false
}

func (p *surfacePainter) put(src image.RGBA64Image, bounds image.Rectangle, allowed string, foreground bool) bool {
	if src == nil || bounds.Empty() || !p.m.capabilities.CanRenderAt(bounds.Min.Y, bounds.Dy(), p.m.height) {
		return false
	}
	// The backdrop is captured before overlays and clipped as one layer.
	// On the active surface check only cells left visible by each overlay.
	var covers []image.Rectangle
	if !foreground && !p.behind {
		covers = p.covers
		if slices.ContainsFunc(covers, bounds.Overlaps) {
			p.underlays = append(p.underlays, tea.Image{
				Image: src, X: bounds.Min.X, Y: bounds.Min.Y, Width: bounds.Dx(), Height: bounds.Dy(),
			})
		}
	}
	start := len(p.images)
	p.images = p.m.capabilities.AppendRaster(p.images, terminal.Raster{Image: src, Bounds: bounds, Clip: bounds}, covers...)
	if allowed != "" {
		pieces := slices.DeleteFunc(p.images[start:], func(img tea.Image) bool {
			return !p.matches(terminal.VisibleBounds(img), allowed)
		})
		p.images = p.images[:start+len(pieces)]
	}
	return len(p.images) > start
}

func (p *surfacePainter) matches(r image.Rectangle, allowed string) bool {
	if r.Empty() || r.Min.X < 0 || r.Max.X > p.m.width || r.Min.Y < 0 || r.Max.Y > len(p.rows) {
		return false
	}
	for _, line := range p.rows[r.Min.Y:r.Max.Y] {
		content := ansi.Strip(ansi.Cut(line, r.Min.X, r.Max.X))
		if ansi.StringWidth(content) != r.Dx() || strings.Trim(content, allowed) != "" {
			return false
		}
	}
	return true
}

func (p *surfacePainter) panel(s panelSpec, view image.Rectangle) {
	box := s.box
	visible := box.Intersect(view)
	if visible.Empty() || box.Dx() < 4 || box.Dy() < 3 || visible.Dx() != box.Dx() {
		return
	}
	cell := p.cell
	shape := widget.NewPanelImage(box.Size(), cell, s.surface, s.outer, s.edge, p.profile(), p.light)
	var corners widget.CornerPixels
	if s.backdrop != "" {
		shape = shape.CornerColors(p.backgrounds(cornerBackgrounds(strings.Split(s.backdrop, "\n"), p.m.width, box)))
		corners = p.corners
	}
	if s.inset {
		shape = shape.Inset(cell)
	}
	if s.menu != nil {
		shape = shape.Divider(s.menu.Divider, cell)
		corners = p.overlayCorners(box)
	}
	piece := func(r image.Rectangle, allowed string) bool {
		r = r.Intersect(visible)
		if p.drawer && s.menu == nil {
			r.Min.X = max(r.Min.X, frame.SidebarWidth)
		}
		if r.Empty() {
			return false
		}
		local := r.Sub(box.Min)
		pixels := image.Rect(local.Min.X*cell.X, local.Min.Y*cell.Y, local.Max.X*cell.X, local.Max.Y*cell.Y)
		return p.put(shape.Piece(pixels).Over(corners), r, allowed, s.menu != nil)
	}
	x, y, r, b := box.Min.X, box.Min.Y, box.Max.X, box.Max.Y
	if s.adjacent {
		shape = shape.BottomGap(cell)
	}
	if s.edge == "" {
		piece(image.Rect(x, y, x+1, y+1), " ")
		piece(image.Rect(r-1, y, r, y+1), " ")
		if s.adjacent && piece(image.Rect(x, b-1, r, b), " ") {
			return
		}
		for _, u := range []int{x, r - 1} {
			piece(image.Rect(u, b-1, u+1, b), " ")
		}
		return
	}
	piece(image.Rect(x, y, r, y+1), "┌─┐╭╮")
	piece(image.Rect(x, b-1, r, b), "└─┘╰╯")
	piece(image.Rect(x, y+1, x+1, b-1), "│├")
	if menu := s.menu; menu != nil && menu.Divider != 0 {
		row := y + menu.Divider
		piece(image.Rect(x+1, row, r-1, row+1), "─")
	}
	if menu := s.menu; menu != nil && menu.Visible > 0 {
		start, end := menu.ScrollY, menu.ScrollY+menu.Visible
		if start > y+1 {
			piece(image.Rect(r-1, y+1, r, start), "│┤")
		}
		if end < b-1 {
			piece(image.Rect(r-1, end, r, b-1), "│┤")
		}
		p.rail(image.Rect(r-1, start, r, end), menu.Offset, menu.Visible, menu.Total, theme.Raised, false, true)
	} else {
		piece(image.Rect(r-1, y+1, r, b-1), "│┤")
	}
}

func (p *surfacePainter) rail(box image.Rectangle, top, visible, total int, surface string, hover, menu bool) {
	if !box.Empty() {
		size := image.Pt(p.cell.X, box.Dy()*p.cell.Y)
		p.put(widget.ScrollbarImage(size, top, visible, total, surface, hover, p.profile(), p.light), box, "│┃", menu)
	}
}

func (p *surfacePainter) scrollbars(targets []layout.Region) {
	m := p.m
	for _, hit := range targets {
		top, total, surface := m.scroll, m.total, theme.Background
		first, last := hit.Y, hit.Y+hit.H
		switch hit.ID {
		case sidebarScrollRailID:
			top, total, surface = m.sidebar.viewport.YOffset(), m.sidebar.viewport.TotalLineCount(), theme.SidebarBackground
		case contentScrollRailID:
			// The lower arrow is permanent. The upper one appears on hover.
			last--
			if m.hover == contentScrollUpID && top > 0 {
				first++
			}
		default:
			continue
		}
		if first < last {
			p.rail(image.Rect(hit.X, first, hit.X+1, last), top, hit.H, total, surface, hit.ID == m.hover, false)
		}
	}
}
