package document

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Bubbles lays out and styles its entire buffer on each Update and View.
// Keep a window around the caret, retaining the other bytes verbatim.
// Edges normally fall on newlines. Inside a very long scalar, column
// counts hidden runes on the first line and visual counts all rows above.
type editorWindow struct {
	prefix, suffix  string
	first, trailing int
	visual, column  int
	local, value    string
}

// The first paint sets the actual width. Keep a block of logical lines
// near the origin or a prefix of a large first line until then. Leave
// input affected by the sanitizer or the line limit to Bubbles.
func initialWindow(text string) editorWindow {
	w := editorWindow{value: text, local: text}
	if len(text) < largeScalarSize {
		return w
	}
	cut, newlines := 0, 0
	for i, r := range text {
		if r == '\n' {
			newlines++
			if newlines >= MaxLines {
				return w
			}
			if newlines == windowMargin(0)+1 {
				cut = i
			}
		} else if r == utf8.RuneError || unicode.IsControl(r) {
			return w
		}
	}
	if strings.IndexByte(text[:longLineSize+1], '\n') < 0 {
		cut = longLineSize
		for !utf8.RuneStart(text[cut]) {
			cut--
		}
	}
	if cut != 0 {
		w.local, w.suffix = text[:cut], text[cut:]
		w.trailing = strings.Count(w.suffix, "\n")
	}
	return w
}

func (w editorWindow) clipped() bool { return w.prefix != "" || w.suffix != "" }

func (e *Editor) Line() int { return e.window.first + e.Model.Line() }

func (e *Editor) Column() int {
	col := e.Model.Column()
	if e.Model.Line() == 0 {
		col += e.window.column
	}
	return col
}

func (e *Editor) LineCount() int { return e.window.first + e.Model.LineCount() + e.window.trailing }

func (e *Editor) ScrollYOffset() int {
	if e.preview != nil {
		return e.preview.ScrollYOffset()
	}
	return e.window.visual + e.Model.ScrollYOffset()
}

func (e *Editor) Cursor() *tea.Cursor {
	c := e.Model.Cursor()
	if c != nil && e.preview != nil {
		c.Position.Y += e.window.visual + e.Model.ScrollYOffset() - e.preview.ScrollYOffset()
	}
	return c
}

// A click in a distant, read-only window moves editing there. Retain the
// model address for outstanding clipboard requests and pointer drags.
func (e *Editor) BeginSelection(x, y int) {
	e.dragging = true
	e.lineAnchor = nil
	e.wholeSelection = false
	e.activatePreview()
	e.Model.BeginSelection(x, y)
	// BeginSelection moves the caret but leaves Bubbles' preferred column
	// from the previous vertical movement. Reset both column hints so the
	// next Up or Down follows the pointer, including after a drag.
	e.preferred = 0
	e.Model.SetCursorColumn(e.Model.Column())
}

func (e *Editor) activatePreview() {
	if p := e.preview; p != nil {
		p.SetVirtualCursor(e.VirtualCursor())
		if e.Focused() {
			p.Focus()
		}
		*e.Model = *p.Model
		e.window = p.window
		e.preview = nil
	}
	e.browsing = false
}

func (e *Editor) EndSelection() {
	e.dragging = false
	e.Model.EndSelection()
}

func (e *Editor) PositionAt(x, y int) textarea.Position {
	if e.preview != nil {
		return e.preview.PositionAt(x, y)
	}
	pos := e.Model.PositionAt(x, y)
	if pos.Row == 0 {
		pos.Col += e.window.column
	}
	pos.Row += e.window.first
	return pos
}

func (e *Editor) Value() string {
	w := &e.window
	local := e.Model.Value()
	if w.local != local {
		w.local = local
		w.value = w.prefix + local + w.suffix
	}
	return w.value
}

func (e *Editor) MoveToBegin() {
	e.jump(false)
	e.Model.MoveToBegin()
}

func (e *Editor) MoveToEnd() {
	e.jump(true)
	e.Model.MoveToEnd()
}

func (e *Editor) SelectAll() {
	// Selecting the whole draft leaves the caret and the view in place.
	if e.preview != nil {
		e.preview.Model.SelectAll()
	}
	e.preferred = 0
	e.lineAnchor = nil
	e.wholeSelection = e.window.clipped()
	e.Model.SelectAll()
}

func (e *Editor) SelectedText() string {
	if e.wholeSelection {
		return e.Value()
	}
	if e.lineAnchor != nil {
		a, b, _ := e.Selection()
		lo, hi := e.rangeBounds(a, b)
		return e.Value()[lo:hi]
	}
	return e.Model.SelectedText()
}

func (e *Editor) ClearSelection() {
	e.lineAnchor = nil
	e.wholeSelection = false
	e.Model.ClearSelection()
	if e.preview != nil {
		e.preview.Model.ClearSelection()
	}
}

func (e *Editor) DeleteSelection() {
	if e.wholeSelection {
		e.SetValue("")
		return
	}
	if e.lineAnchor != nil || e.window.partial() && e.HasSelection() {
		a, b, _ := e.Selection()
		e.removeRange(a, b)
		return
	}
	e.Model.DeleteSelection()
}

// Update would paint the entire paste before Lines can shrink the window.
// Let Bubbles edit and sanitize the text, then paint only the destination.
func (e *Editor) pasteBlock(text string) {
	e.preview, e.browsing = nil, false
	if a, b, selected := e.Selection(); selected {
		// Removing the selection first can join its neighbors into a single
		// grapheme (e.g. two regional indicators). Keep both sides outside
		// the textarea until it has inserted and sanitized the replacement.
		lo, hi := e.rangeBounds(a, b)
		source := e.Value()
		e.window = editorWindow{
			value: source, local: source[lo:hi], prefix: source[:lo], suffix: source[hi:],
			first: a.Row, column: a.Col, trailing: e.LineCount() - b.Row - 1,
		}
		e.lineAnchor = nil
		e.Model.Reset()
	}
	if len(text) >= largeScalarSize && !e.window.clipped() && e.Model.Value() == "" {
		// Opening a document and replacing an empty draft have the same
		// sanitizer constraints. Only the desired cursor position differs.
		if w := initialWindow(text); w.clipped() {
			e.window = w
			e.Model.InsertString(w.local)
			e.MoveToEnd()
			return
		}
	}
	e.Model.InsertString(text)
	if e.frameWidth > 0 {
		styleTextarea(e.Model, theme.YAMLEditorBackground, e.frameWidth, e.LineCount(), e.window.first)
	}
	e.remount(e.indexRows().caretWindow(e.Line(), e.Column(), e.Height()))
}

// Jump directly to the first or last block, without rendering the
// intervening lines. Keep at least one page of context for Page Up/Down.
func (e *Editor) jump(last bool) {
	e.preferred = 0
	e.preview = nil
	e.browsing = false
	if e.HasSelection() {
		e.expand()
		return
	}
	row, col := 0, 0
	if last {
		row, col = e.LineCount()-1, len(e.Value())
	}
	e.loadWindowAt(e.Value(), row, col)
}

// placeCaret takes document coordinates, even if the first visible line
// starts partway through a long scalar.
func (e *Editor) placeCaret(value string, row, col int) {
	e.loadWindowAt(value, row, col)
	if row == e.window.first {
		col -= e.window.column
	}
	if e.window.clipped() {
		value = e.window.local
	}
	caretAt(e.Model, row-e.window.first, col, value)
	e.SetHeight(e.Height())
}

// After loading, formatting or undoing a large document the widget can
// still contain the entire draft. Bound it before asking Bubbles to move
// the caret, which would otherwise reflow every line at its previous width.
func (e *Editor) loadWindowAt(value string, row, col int) {
	margin := windowMargin(e.Height())
	first, end := max(0, row-margin), min(e.LineCount(), row+margin+1)
	if !e.window.partial() && first >= e.window.first && end <= e.window.first+e.Model.LineCount() &&
		e.Model.LineCount() <= 2*margin+1 && value == e.Value() {
		return
	}
	e.window = e.indexFor(value).caretWindow(row, col, e.Height())
	e.Model.Reset()
	e.Model.InsertString(e.window.local)
	e.Model.View()
}

func (idx *rowIndex) caretWindow(row, col, rows int) editorWindow {
	margin := windowMargin(rows)
	w := idx.part(max(0, row-margin), min(len(idx.starts), row+margin+1))
	return idx.cropLongLines(w, row, col, rows)
}

func (e *Editor) expand() {
	if !e.window.clipped() {
		return
	}
	e.mount(0, e.LineCount())
}

// Page keys snap to the edge of the visible page when moving toward it,
// or travel one page from the caret when moving farther away.
func (e *Editor) preparePage(down bool) {
	info := e.LineInfo()
	e.preferred = max(e.preferred, info.CharOffset)
	e.ClearSelection()
	below := e.preview.ScrollYOffset() > e.window.visual+e.Model.ScrollYOffset()
	if below == down {
		e.activatePreview()
		// A position just outside the page makes Bubbles snap to the
		// opposite edge. No intervening lines need to be mounted.
		y := e.Height()
		if down {
			y = -1
		}
		e.Model.BeginSelection(0, y)
		e.Model.EndSelection()
		return
	}
	e.preview = nil
	e.browsing = false
	top := e.caretY()
	if down {
		top -= e.Height() - 1
	}
	e.scrollTo(top)
}

func (e *Editor) extendsSelection(k tea.KeyPressMsg) bool {
	keys := e.KeyMap
	return key.Matches(k, keys.SelectCharacterBackward, keys.SelectCharacterForward,
		keys.SelectWordForward, keys.SelectWordBackward, keys.SelectLineUp, keys.SelectLineDown)
}

func (e *Editor) prepareKey(k tea.KeyPressMsg) {
	keys := e.KeyMap
	if key.Matches(k, keys.InputBegin, keys.InputEnd) {
		e.ClearSelection()
		e.jump(key.Matches(k, keys.InputEnd))
		return
	}
	if key.Matches(k, keys.PageUp, keys.PageDown) {
		if e.preview != nil {
			e.preparePage(key.Matches(k, keys.PageDown))
		}
		e.browsing = false
		return
	}
	if !e.window.clipped() {
		return
	}
	if e.wholeSelection && e.extendsSelection(k) {
		// Shift after Select All keeps its anchor at the start of the file.
		if e.window.first != 0 {
			e.expand()
		}
		e.wholeSelection = false
	}
	// Word navigation and case conversions skip arbitrarily many blank
	// lines. Usually another word is already present in this window.
	back := key.Matches(k, keys.WordBackward, keys.SelectWordBackward)
	forward := key.Matches(k, keys.WordForward, keys.SelectWordForward, keys.LowercaseWordForward,
		keys.UppercaseWordForward, keys.CapitalizeWordForward)
	if back && e.window.first != 0 || forward && e.window.trailing != 0 {
		lines := strings.Split(e.Model.Value(), "\n")
		if back {
			lines = lines[:e.Model.Line()]
		} else {
			lines = lines[e.Model.Line()+1:]
		}
		for _, line := range lines {
			if strings.TrimSpace(line) != "" {
				return
			}
		}
		e.expand()
	}
}

func windowMargin(rows int) int { return max(2*rows, 32) }

// Recenter only near an edge. A page of overscan on each side covers
// paging, line joins and soft wraps before the next paint.
func (e *Editor) fitWindow(rows int) {
	if e.browsing || e.dragging || e.wholeSelection || e.window.partial() {
		return
	}
	count, row := e.LineCount(), e.Line()
	margin := windowMargin(rows)
	if count <= 2*margin+1 {
		e.expand()
		return
	}
	nearTop := e.window.first > 0 && e.Model.Line() <= rows
	nearBottom := e.window.trailing > 0 && e.Model.LineCount()-e.Model.Line() <= rows+1
	if !nearTop && !nearBottom && (e.HasSelection() || e.window.clipped() && e.Model.LineCount() <= 3*margin+1) {
		return
	}
	first, end := max(0, row-margin), min(count, row+margin+1)
	if start, stop, selected := e.Selection(); selected && e.lineAnchor == nil {
		first, end = min(first, start.Row), max(end, stop.Row+1)
	}
	e.mount(first, end)
}

// Bubbles exposes display-to-buffer positions, but no row setter.
// Find the first display line at the requested logical row.
func caretAt(area *textarea.Model, row, col int, text string) {
	top := area.ScrollYOffset()
	// Above the buffer PositionAt returns the origin without reflowing
	// the first line. A long first line can span many screen rows.
	y := -1
	if row > 0 {
		y = sort.Search(len(text)+area.LineCount(), func(y int) bool { return area.PositionAt(0, y-top).Row >= row })
	}
	area.BeginSelection(0, y-top)
	area.EndSelection()
	area.SetCursorColumn(col)
}

func pointAt(area textarea.Model, pos textarea.Position, text string) (int, int) {
	caretAt(&area, pos.Row, pos.Col, text)
	area.SetVirtualCursor(false)
	area.Focus()
	c := area.Cursor().Position
	return c.X - TextareaInset, c.Y
}

func beginRange(area *textarea.Model, anchor, head textarea.Position, text string) {
	x, y := pointAt(*area, anchor, text)
	area.BeginSelection(x, y)
	x, y = pointAt(*area, head, text)
	area.ExtendSelection(x, y)
}

func selectRange(area *textarea.Model, anchor, head textarea.Position, text string) {
	beginRange(area, anchor, head, text)
	area.EndSelection()
}

func (e *Editor) Selection() (start, end textarea.Position, ok bool) {
	if e.wholeSelection {
		value := e.Value()
		last := value[strings.LastIndexByte(value, '\n')+1:]
		return textarea.Position{}, textarea.Position{Row: e.LineCount() - 1, Col: utf8.RuneCountInString(last)}, true
	}
	if e.lineAnchor != nil {
		a, b := *e.lineAnchor, textarea.Position{Row: e.Line(), Col: e.Column()}
		if a.Row > b.Row || a.Row == b.Row && a.Col > b.Col {
			a, b = b, a
		}
		return a, b, true
	}
	start, end, ok = e.Model.Selection()
	if ok {
		if start.Row == 0 {
			start.Col += e.window.column
		}
		if end.Row == 0 {
			end.Col += e.window.column
		}
		start.Row += e.window.first
		end.Row += e.window.first
	}
	return
}

// Replacing the underlying slice resets Bubbles' preferred column. Carry
// it across shorter lines until the next horizontal move or text edit.
func (e *Editor) prepareVertical(msg tea.Msg) bool {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return false
	}
	keys := e.KeyMap
	if key.Matches(k, keys.LinePrevious, keys.LineNext, keys.PageDown, keys.PageUp, keys.SelectLineUp, keys.SelectLineDown) {
		// Bubbles already moves by the current display column. Only
		// compensate for a larger preferred column from an earlier line.
		// A wide glyph may put the caret on the next soft wrap.
		offset := e.LineInfo().CharOffset
		e.preferred = max(e.preferred, offset)
		return e.preferred > offset
	}
	e.preferred = 0
	return false
}

func (e *Editor) restoreVertical(msg tea.Msg) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok || e.preferred == 0 || !e.Focused() || e.dragging {
		return
	}
	info := e.LineInfo()
	if e.preferred <= info.CharOffset || info.CharWidth <= info.CharOffset+1 {
		return
	}
	previous := textarea.Position{Row: e.Model.Line(), Col: e.Model.Column()}
	area := *e.Model
	area.SetVirtualCursor(false)
	area.Focus()
	y := area.Cursor().Position.Y
	x := len(strconv.Itoa(e.MaxHeight)) + 2
	end := e.Model.PositionAt(x+e.preferred, y)
	e.Model.SetCursorColumn(end.Col)
	if i := e.LineInfo(); i.CharOffset < e.preferred && i.CharOffset < i.CharWidth-1 {
		e.Model.SetCursorColumn(e.Model.PositionAt(x+e.preferred+1, y).Col)
	}
	// SetCursorColumn moves only the caret. Shift must also extend the
	// selected text to that column, keeping the original end fixed.
	if key.Matches(k, e.KeyMap.SelectLineUp, e.KeyMap.SelectLineDown) {
		anchor, end, selected := e.Model.Selection()
		if !selected {
			anchor = previous
		} else if anchor == previous {
			anchor = end
		}
		head := textarea.Position{Row: e.Model.Line(), Col: e.Model.Column()}
		selectRange(e.Model, anchor, head, e.window.local)
	}
}

func (e *Editor) mount(first, end int) {
	e.remount(e.indexRows().part(first, end))
}

func (e *Editor) remount(w editorWindow) {
	first := w.first
	row, col, top := e.Line(), e.Column(), e.window.visual+e.Model.ScrollYOffset()
	anchor, head, selected := e.Selection()
	clippedAnchor := e.lineAnchor
	e.lineAnchor = nil
	if e.dragging && !selected {
		// A resize can arrive between mouse down and the first movement.
		anchor = textarea.Position{Row: row, Col: col}
		head = anchor
	}
	caret := textarea.Position{Row: row, Col: col}
	detached := selected && !e.wholeSelection && anchor != caret && head != caret
	reverse := anchor == caret
	if detached {
		// A case change or transposition can move the caret away from both
		// ends of a selection. Preserve its direction and the separate caret.
		_, last, _ := e.Model.Selection()
		reverse = selectionAnchor(*e.Model) == last
	}
	if selected && reverse {
		anchor, head = head, anchor
	}
	if row == first {
		col -= w.column
	}

	e.window = w
	e.Model.Reset()
	e.Model.InsertString(w.local)
	if e.wholeSelection {
		caretAt(e.Model, row-first, col, w.local)
		e.Model.SelectAll()
		e.wholeSelection = w.clipped()
	} else if clippedAnchor != nil {
		if w.projectSelection(e.Model, *clippedAnchor, caret) {
			e.lineAnchor = clippedAnchor
		}
	} else if selected || e.dragging {
		anchor.Row -= first
		head.Row -= first
		if anchor.Row == 0 {
			anchor.Col -= w.column
		}
		if head.Row == 0 {
			head.Col -= w.column
		}
		beginRange(e.Model, anchor, head, w.local)
		if detached {
			moveWithSelection(e.Model, textarea.Position{Row: row - first, Col: col})
		}
		if !e.dragging {
			e.Model.EndSelection()
		}
	} else {
		caretAt(e.Model, row-first, col, w.local)
	}
	if top > w.visual || row > first {
		// Bubbles needs the new content bounds before accepting a scroll.
		e.Model.View()
		e.scrollTo(top)
	}
}

// A continuation of the caret line still uses its active gutter style.
func (e *Editor) previewLines(width, rows int) []string {
	p := e.preview
	active := e.Focused() && e.Line() == p.Line()
	if active != p.Focused() {
		if active {
			p.Focus()
		} else {
			p.Blur()
		}
	}
	return p.Lines(width, rows)
}

// Wheel browsing does not move the caret. When it scrolls out of the
// active block, use a second bounded textarea without a visible cursor.
func (e *Editor) scrollWindow(delta int) bool {
	rows, before := e.Height(), e.ScrollYOffset()
	idx := e.indexRows()
	count := len(idx.starts)
	top := max(0, before+delta)
	if top+rows > count {
		top = max(0, min(top, idx.top(count)-rows))
	}
	if top == before {
		return false
	}
	fits := func(w editorWindow) bool { return w.covers(idx, top, rows) }
	// If the new viewport straddles a window edge and still intersects
	// the caret or selection, extend the editable block to cover both.
	// A remote anchor has full coordinates and can be painted in a preview.
	onScreen := fits(e.window)
	if !onScreen && !e.wholeSelection && e.lineAnchor == nil {
		first, last := e.Line(), e.Line()
		if start, end, ok := e.Selection(); ok {
			first, last = start.Row, end.Row
		}
		overlaps := top < idx.top(last+1) && top+rows > idx.top(first)
		if e.window.partial() {
			firstY := e.caretY()
			lastY := firstY
			if a, b, selected := e.Model.Selection(); selected {
				// A selection can leave the screen while scrolling inside
				// one long line. A distant preview must not paint over it.
				_, from := pointAt(*e.Model, a, e.window.local)
				_, to := pointAt(*e.Model, b, e.window.local)
				origin := e.window.visual + e.Model.ScrollYOffset()
				firstY, lastY = origin+from, origin+to
			}
			overlaps = e.dragging || top <= lastY && top+rows > firstY
		}
		if overlaps {
			margin := windowMargin(rows)
			e.mount(max(0, first-margin), min(count, last+margin+1))
			onScreen = fits(e.window)
		}
	}
	if onScreen {
		e.preview = nil
		e.scrollTo(top)
		e.browsing = true
		e.browseTop = e.ScrollYOffset()
		return true
	}
	if e.preview == nil || !fits(e.preview.window) {
		row := idx.rowAt(top)
		margin := windowMargin(rows)
		w := idx.part(max(0, row-margin), min(count, row+margin+1))
		// Use the soft wrap directly. Going via a rune column would
		// rescan a hidden prefix twice on every new preview.
		if smaller := idx.cropAroundWrap(w, row, top-idx.top(row), rows); smaller.partial() && fits(smaller) {
			w = smaller
		}
		area := newEditorArea(w.local, rows)
		area.SetVirtualCursor(false)
		styleTextarea(area, theme.YAMLEditorBackground, e.frameWidth, count, w.first)
		if e.Line() > w.first && e.Line() < count-w.trailing {
			caretAt(area, e.Line()-w.first, 0, w.local)
		}
		if e.wholeSelection {
			area.SelectAll()
		} else if e.lineAnchor != nil {
			w.projectSelection(area, *e.lineAnchor, textarea.Position{Row: e.Line(), Col: e.Column()})
		}
		area.View()
		e.preview = &Editor{Model: area, editorState: &editorState{
			window: w, index: idx, source: e.source, styled: e.styled, browsing: true, frameWidth: e.frameWidth,
		}}
	}
	p := e.preview
	p.scrollTo(top)
	p.browseTop = p.ScrollYOffset()
	return true
}
