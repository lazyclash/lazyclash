package document

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Bubbles textarea v2.2.2 bounds loaded and pasted text to this many lines.
const MaxLines = 10000

// Editor exposes full-document positions and values. The embedded textarea
// owns local editing, focus and drag operations in the current window.
type Editor struct {
	*textarea.Model
	*editorState
}

// Copies of the workspace share the textarea. Keep its window and the
// unchanged text on either side with that same buffer.
type editorState struct {
	window         editorWindow
	index          *rowIndex
	preview        *Editor
	frameWidth     int
	preferred      int
	dragging       bool
	wholeSelection bool
	lineAnchor     *textarea.Position // fixed endpoint outside the loaded text, in document coordinates
	source         string
	styled         []string
	restart        blockRestart
	lexer          editorLexer
	painted        editorPaint
	lines          []string
	lineKeys       []editorLineKey
	browsing       bool
	browseTop      int
	formatUndo     *formatUndo
}

func NewEditor(text string) Editor {
	w := initialWindow(text)
	return Editor{Model: newEditorArea(w.local, 5), editorState: &editorState{window: w}}
}

func newEditorArea(text string, rows int) *textarea.Model {
	area := widget.NewTextarea("", "", rows)
	area.ShowLineNumbers = true
	// A position above the new viewport resolves to the buffer start
	// without wrapping even the first line at the default width.
	area.InsertString(text)
	area.BeginSelection(0, -1)
	area.EndSelection()
	return area
}

func (e *Editor) SetValue(text string) {
	*e.editorState = editorState{}
	e.Model.Reset()
	e.Model.InsertString(text)
}

func (e *Editor) Scroll(delta int) bool {
	before := e.ScrollYOffset()
	if e.window.clipped() {
		return e.scrollWindow(delta)
	}
	e.scrollTo(before + delta)
	top := e.ScrollYOffset()
	if top == before {
		return false
	}
	e.browsing, e.browseTop = true, top
	return true
}

func (e *Editor) scrollTo(top int) {
	row := top - e.window.visual - e.Model.ScrollYOffset()
	if row == 0 {
		return
	}
	if row > 0 {
		row += e.Height() - 1
	}
	// Bubbles v2.2.2 keeps the caret in view after a direct wheel event.
	// A model copy shares its viewport. Reveal a temporary position on
	// the copy without changing the actual caret or selection.
	view := *e.Model
	view.BeginSelection(0, row)
	view.SetHeight(view.Height())
}

func (e *Editor) clampScrollEnd() {
	top := e.ScrollYOffset()
	if top == 0 {
		return
	}
	// PositionAt resolves a filler row to EOF. Use that row to keep the
	// viewport full after deleting text or growing the visible area.
	view := *e.Model
	bottom := view.Height() - 1
	view.BeginSelection(0, bottom)
	if view.Line() != view.LineCount()-1 {
		return
	}
	view.SetVirtualCursor(false)
	view.Focus()
	end := view.Cursor().Position.Y
	if end < bottom {
		e.scrollTo(max(0, top+end-bottom))
	}
}

func (e *Editor) onFinalGrapheme() bool {
	if e.Model.Line()+1 == e.Model.LineCount() {
		return false
	}
	// SetCursorColumn snaps to the start of the cluster, including emoji
	// and combining marks. Move a copy so the actual caret stays in place.
	last := *e.Model
	last.CursorEnd()
	if last.Column() <= e.Model.Column() {
		return false
	}
	last.SetCursorColumn(last.Column() - 1)
	return last.Column() == e.Model.Column()
}

func (e *Editor) Handle(msg tea.Msg, before string) (tea.Cmd, string) {
	// Terminals that report key releases send one after each press. A
	// release neither edits the draft nor moves the caret or viewport.
	if _, released := msg.(tea.KeyReleaseMsg); released {
		return nil, ""
	}
	// Only key presses can require the hidden parts of a long line.
	k, pressed := msg.(tea.KeyPressMsg)
	if pressed && (e.window.partial() || e.lineAnchor != nil) && !e.prepareLocalEdit(k) {
		if e.handleClippedLine(k) {
			msg, pressed = nil, false
		} else {
			e.completeLine()
		}
	}
	if pressed && e.formatUndo != nil && k.String() == "ctrl+z" {
		undo := e.formatUndo
		e.SetValue(undo.original)
		e.placeCaret(undo.original, undo.caret.Row, undo.caret.Col)
		return nil, ""
	}
	// Replacing a clipped selection is one edit. Choose the new scroll
	// position after the insertion, not at the intermediate deletion.
	replaceTop := -1
	if paste, ok := msg.(tea.PasteMsg); ok {
		// Stripping NUL, NEL or malformed UTF-8 can join lines and turn
		// edits into a comment. Reject the paste before touching the selection.
		if strings.IndexByte(paste.Content, 0) >= 0 || strings.ContainsRune(paste.Content, '\u0085') || !utf8.ValidString(paste.Content) {
			return nil, "yaml_editor.paste_invalid"
		}
		paste.Content = strings.ReplaceAll(strings.ReplaceAll(paste.Content, "\r\n", "\n"), "\r", "\n")
		selected := e.SelectedText()
		// Bubbles expands every tab to four spaces when inserting.
		breaks := strings.Count(paste.Content, "\n")
		if len(before)-len(selected)+len(paste.Content)+3*strings.Count(paste.Content, "\t") > profile.MaxDocumentSize ||
			e.LineCount()-strings.Count(selected, "\n")+breaks > MaxLines {
			return nil, "profile_editor.inline_paste_limit"
		}
		// Native bracketed paste can be empty, including after Bubbles
		// strips control characters. Don't turn it into a deletion.
		if strings.IndexFunc(paste.Content, func(r rune) bool {
			return r == '\n' || r == '\t' || r != utf8.RuneError && !unicode.IsControl(r)
		}) < 0 {
			return nil, ""
		}
		msg = paste
		if e.wholeSelection && e.Focused() {
			// A paste can replace the file with text identical to the
			// local block. Remove the hidden parts even in that case.
			e.DeleteSelection()
		}
		if e.Focused() && !e.dragging && (e.HasSelection() || len(paste.Content) >= longLineSize || breaks > windowMargin(e.Height())) {
			if e.HasSelection() {
				replaceTop = e.ScrollYOffset()
			}
			e.pasteBlock(paste.Content)
			msg = nil
		}
	}
	if pressed && e.Focused() {
		if key.Matches(k, e.KeyMap.SelectAll) {
			e.SelectAll()
			return nil, ""
		}
		// The local buffer might still have space when the complete draft
		// reaches Bubbles' line limit.
		newline := key.Matches(k, e.KeyMap.InsertNewline)
		if newline {
			if e.LineCount() >= MaxLines && !strings.Contains(e.SelectedText(), "\n") {
				return nil, ""
			}
		} else if k.Text != "" {
			if added := strings.Count(k.Text, "\n"); added > 0 && e.LineCount()+added-strings.Count(e.SelectedText(), "\n") > MaxLines {
				return nil, "profile_editor.inline_paste_limit"
			}
			// A single text event can replace the selection with exactly
			// the visible part of a long scalar, just like a paste.
			if e.wholeSelection {
				e.DeleteSelection()
			}
		}
		if !e.wholeSelection && !e.dragging && e.HasSelection() && (newline || k.Text != "" && k.Mod&^tea.ModShift == 0) {
			text := k.Text
			if newline {
				text = "\n"
			}
			replaceTop = e.ScrollYOffset()
			e.pasteBlock(text)
			msg, pressed = nil, false
		} else if e.lineAnchor != nil {
			switch {
			case key.Matches(k, e.KeyMap.DeleteAfterCursor, e.KeyMap.DeleteBeforeCursor,
				e.KeyMap.DeleteWordForward, e.KeyMap.DeleteWordBackward,
				e.KeyMap.DeleteCharacterBackward, e.KeyMap.DeleteCharacterForward):
				e.DeleteSelection()
				msg, pressed = nil, false
			case k.Text != "" || newline || key.Matches(k, e.KeyMap.Paste):
				replaceTop = e.ScrollYOffset()
				e.DeleteSelection()
			}
		}
		e.prepareKey(k)
	}
	restoreColumn := e.prepareVertical(msg)
	row, col, hadSelection := e.Line(), e.Column(), e.HasSelection()
	previousTop := e.ScrollYOffset()
	var cmd tea.Cmd
	if pressed && e.Focused() && e.handleLongWord(k) {
		// The edit is complete. Still let Bubbles refresh the viewport.
		msg = nil
	}
	if pressed && e.Focused() && !hadSelection && key.Matches(k, e.KeyMap.DeleteCharacterForward) && e.onFinalGrapheme() {
		// Bubbles v2.2.2 also joins the next line after deleting the last
		// grapheme. Ctrl+K removes just that grapheme and keeps the newline.
		msg = tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl}
	}
	*e.Model, cmd = e.Model.Update(msg)
	if replaceTop >= 0 {
		e.revealCaret(replaceTop)
	}
	// Shift at a boundary can leave a zero-width keyboard anchor. Joining
	// lines afterwards would let a later selection refer to a deleted row.
	if !e.dragging && !e.Model.HasSelection() {
		e.lineAnchor = nil
		e.Model.ClearSelection()
	}
	if e.wholeSelection && !e.Model.HasSelection() {
		// A movement key simply cancels the selection. When Bubbles
		// consumed it for an edit, the replacement is the entire draft.
		e.wholeSelection = false
		if e.Model.Value() != e.window.local {
			e.window = editorWindow{}
		}
	}
	changed := e.Value() != before
	if changed {
		// Deleting across wraps can expose the first, unnumbered
		// continuation of a clipped line. Rebuild its margins before paint.
		if hadSelection && e.window.partial() && !e.HasSelection() && !e.moveFits(false) {
			// A short remainder can temporarily fit inside the local
			// viewport. Keep the original top when restoring its margins.
			e.recenterMove()
			e.revealCaret(previousTop)
		}
		e.formatUndo = nil
		e.preferred = 0
		if pressed && key.Matches(k, e.KeyMap.InsertNewline) {
			// Bubbles keeps the previous vertical column when splitting
			// a line. Down and Shift+Down now start in column zero.
			e.Model.CursorStart()
		}
	} else if restoreColumn {
		e.restoreVertical(msg)
	}

	if (e.browsing || e.preview != nil) && (e.Line() != row || e.Column() != col || changed || !hadSelection && e.HasSelection()) {
		if e.preview != nil {
			// The new caret may have moved into the preview itself.
			// Keep that page in place whenever the caret is visible.
			top := e.preview.ScrollYOffset()
			e.preview = nil
			e.revealCaret(top)
		}
		e.browsing = false
	}
	return cmd, ""
}

func (e *Editor) Lines(width, rows int) []string {
	resize := width != e.frameWidth || rows != e.Height()
	wasPartial := e.window.partial()
	if !resize && e.preview != nil {
		return e.previewLines(width, rows)
	}
	// A distant preview has its own wrap positions. Recreate it against
	// the resized viewport without moving the actual caret or selection.
	restoreTop := -1
	if resize && (e.preview != nil || e.browsing) {
		restoreTop = e.ScrollYOffset()
		e.preview = nil
		e.browsing = false
	}
	source := e.Value()
	changed := source != e.source
	if !changed && e.lines != nil && e.painted == e.paintState(width, rows) {
		return slices.Clone(e.lines)
	}
	previousWidth, previousTop := e.Width(), e.ScrollYOffset()
	first := e.window.first
	e.frameWidth = width
	styleTextarea(e.Model, theme.YAMLEditorBackground, width, e.LineCount(), first)
	if e.Width() != previousWidth && first != 0 {
		e.window.visual = e.indexRows().top(first)
	}
	e.fitWindow(rows)
	// Crossing a line-number digit boundary changes the wrap width even
	// when the outer frame dimensions stay the same.
	e.trimLongLine(rows, resize || e.Width() != previousWidth)
	if first != e.window.first {
		styleTextarea(e.Model, theme.YAMLEditorBackground, width, e.LineCount(), e.window.first)
	}
	resized := e.Width() != previousWidth || e.Height() != rows
	if resized && (e.Model.Line() > 0 || e.Column() > 0 || e.Model.ScrollYOffset() > 0) {
		// Height changes clamp against the old viewport's content unless
		// Bubbles sees the new wrap positions first.
		e.Model.View()
	}
	if !e.browsing || resized {
		e.SetHeight(rows)
	}
	if resized && (e.window.visual > 0 || wasPartial) && restoreTop < 0 {
		// Rewrapping hidden rows changes the block's origin. Retain the
		// global scroll position as far as the new caret bounds allow.
		e.revealCaret(previousTop)
	}
	if e.browsing {
		e.scrollTo(e.browseTop)
	}
	if resized || changed {
		e.clampScrollEnd()
	}
	if e.browsing {
		e.browseTop = e.ScrollYOffset()
	}
	if changed || len(e.styled) < e.LineCount()-e.window.trailing {
		e.refreshHighlights(source)
	}
	if restoreTop >= 0 {
		e.Scroll(restoreTop - e.ScrollYOffset())
		if e.preview != nil {
			return e.previewLines(width, rows)
		}
		// A resize can clamp the requested position without a scroll
		// event. Continue browsing from that position on the next resize.
		e.browsing, e.browseTop = true, e.ScrollYOffset()
	}
	return e.paintLines(width, rows)
}

type editorLineKey struct {
	raw, styled string
}

func (e *Editor) paintLines(width, rows int) []string {
	lines := strings.Split(e.Model.View(), "\n")
	keys := make([]editorLineKey, len(lines))
	sameWidth := width == e.painted.width && e.Width() == e.painted.innerWidth
	next := e.PositionAt(0, 0)
	textX := width - e.Width() - TextareaInset
	row, offset := -1, 0
	var colors uv.Line
	var colored bool
	for y, raw := range lines {
		pos := next
		if y+1 < len(lines) {
			next = e.PositionAt(0, y+1)
		}
		// Reuse a complete line only if both Bubbles' presentation (cursor,
		// selection, numbering) and the YAML colors still match. Soft wraps
		// share a color stream. Without a following row we cannot tell
		// whether the final row wraps, so always paint it too.
		if raw != "" && pos.Col == 0 && next.Row != pos.Row {
			keys[y] = editorLineKey{raw, e.styled[pos.Row]}
			if sameWidth && y < len(e.lineKeys) && e.lineKeys[y] == keys[y] {
				lines[y] = e.lines[y]
				continue
			}
		}
		line := textareaLine(raw, theme.YAMLEditorBackground)
		if pos.Row != row {
			row, offset = pos.Row, pos.Col
			colored = strings.ContainsRune(e.styled[row], '\x1b')
			if colored {
				colors = e.visibleColors(row, offset, len(lines))
			}
		}
		if colored {
			// Adjacent soft wraps share the same highlighted source.
			for len(colors) > 0 && offset < pos.Col {
				offset += utf8.RuneCountInString(colors[0].Content)
				colors = colors[1:]
			}
			if offset == pos.Col {
				line = paintYAMLEditorLine(line, colors, textX)
			}
		}
		lines[y] = paintYAMLEditorGutter(line, textX, width)
	}
	e.lines, e.lineKeys, e.painted = lines, keys, e.paintState(width, rows)
	return slices.Clone(lines)
}

// Runtime events can redraw the shell while the document is untouched.
// Include caret, selection and focus because each changes the styled cells.
type editorPaint struct {
	SelectionState
	width, rows, innerWidth, top int
	focused, virtual, browsing   bool
}

func (e *Editor) paintState(width, rows int) editorPaint {
	return editorPaint{e.SelectionState(), width, rows, e.Width(), e.ScrollYOffset(),
		e.Focused(), e.VirtualCursor(), e.browsing}
}

func yamlGutterDivider(surface string) string {
	return theme.Render("│ ", theme.Divider, surface, false)
}

func paintYAMLEditorGutter(line string, textX, width int) string {
	const start = TextareaInset
	if textX <= start+2 || textX >= width {
		return line
	}
	// Bubbles reserves one blank on either side of its right-aligned
	// number. Reuse those cells for a rule and a gap after the number.
	// The first text cell, native cursor and mouse offset do not move.
	return layout.Slice(line, 0, start) +
		layout.Slice(line, start+1, textX-1) +
		yamlGutterDivider(theme.YAMLEditorBackground) +
		layout.Slice(line, textX, width)
}

// A single logical line can span thousands of display rows. Only convert
// the visible part to cells. Highlight emits a foreground or full reset at
// each style change, so the last control before the viewport is sufficient.
func (e *Editor) visibleColors(row, start, height int) uv.Line {
	styled := e.styled[row]
	if start != 0 || len(styled) > 4*e.Width()*height {
		end := e.PositionAt(0, height)
		// A cropped first line can start millions of runes into a scalar.
		// Its prefix is already indexed in bytes. Skip those text bytes while
		// tracking colors, then count columns within the window.
		prefixBytes := 0
		if w := e.window; row == w.first && w.column > 0 && start >= w.column {
			prefixBytes = len(w.prefix) - e.indexFor(w.value).starts[row]
			start -= w.column
			end.Col -= w.column
		}
		styled = styledRunes(styled, prefixBytes, start, end.Col, end.Row == row)
		if styled == "" {
			return nil
		}
	}
	lines := uv.NewStyledString(styled).Lines(ansi.GraphemeWidth)
	// A wrapped end-of-line cursor may have only a reset and no glyph.
	if len(lines) == 0 {
		return nil
	}
	return lines[0]
}

func styledRunes(s string, prefixBytes, start, end int, clipEnd bool) string {
	var style string
	advance := func(skip, count int) {
		for (skip > 0 || count > 0) && len(s) > 0 {
			if s[0] == ansi.ESC {
				control, _, n, _ := ansi.DecodeSequence(s, 0, nil)
				style, s = control, s[max(1, n):]
				continue
			}
			if skip > 0 {
				// Retain the last color or reset before the visible text.
				n := min(skip, len(s))
				if esc := strings.IndexByte(s[:n], ansi.ESC); esc >= 0 {
					n = esc
				}
				s, skip = s[n:], skip-n
				continue
			}
			_, n := utf8.DecodeRuneInString(s)
			s = s[n:]
			count--
		}
	}
	advance(prefixBytes, start)
	if !clipEnd {
		return style + s
	}
	if end <= start {
		return ""
	}
	open, rest := style, s
	advance(0, end-start)
	return open + rest[:len(rest)-len(s)]
}

// Color the cells already laid out by Bubbles. Keep its gutter, wrapping,
// cursor, and selection styles so display and mouse positions stay in sync.
func paintYAMLEditorLine(visible string, source uv.Line, x int) string {
	line := uv.NewStyledString(visible).Lines(ansi.GraphemeWidth)[0]
	foreground := lipgloss.Color(theme.Foreground)
	background := lipgloss.Color(theme.YAMLEditorBackground)
	column := 0
	for i := range line {
		cell := &line[i]
		if column >= x {
			if len(source) == 0 || cell.Content != source[0].Content || cell.Width != source[0].Width {
				break
			}
			if cell.Style.Fg == foreground && cell.Style.Bg == background && source[0].Style.Fg != nil {
				cell.Style.Fg = source[0].Style.Fg
			}
			source = source[1:]
		}
		column += cell.Width
	}
	return line.Render()
}

type SelectionState struct {
	caret      textarea.Position
	start, end textarea.Position
	selected   bool
}

func (e *Editor) SelectionState() SelectionState {
	start, end, selected := e.Selection()

	return SelectionState{caret: textarea.Position{Row: e.Line(), Col: e.Column()}, start: start, end: end, selected: selected}
}
