package widget

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestFieldLayoutStates(t *testing.T) {
	for _, icons := range []Icons{BasicIcons, NerdIcons} {
		input := NewTextInput("45")
		options := InputOptions{ID: "timeout", ClearID: "timeout.clear"}
		label := InputLabel{Text: "超时", Required: true, Unit: "秒", Tooltip: layout.Tooltip{Text: "Time limit"}}
		long := InputLabel{Text: "下载超时", Tooltip: layout.Tooltip{Text: "Download time limit"}}
		fields := NewFieldLayout(56, 20, icons, label, long)
		render := func(ink string) layout.Block {
			t.Helper()
			b := fields.Input(&input, options, label)
			top, row := ansi.Strip(b.Lines[0]), ansi.Strip(b.Lines[1])
			wantTop := strings.Repeat(" ", fields.Offset) + "╭" + strings.Repeat("─", fields.Width-2) + "╮"
			if len(b.Lines) != 3 || top != wantTop || !strings.HasSuffix(row, "秒 │") || !strings.HasPrefix(row, "* 超时 ") {
				t.Fatalf("wrong frame, caption or unit: %q / %q", top, row)
			}
			editor, ok := layout.Find(b.Targets, options.ID)
			if !ok || editor.X != fields.Offset || editor.Y != 0 || editor.H != 3 || editor.InputWidth != input.Width() || editor.InputWidth != InputTextWidth(fields.Width, 2, true) {
				t.Fatalf("lost editor geometry: %+v", editor)
			}
			icon, ok := layout.Find(b.Targets, layout.TooltipPrefix+editor.ID)
			if !ok || icon.Y != 1 || icon.X != ansi.StringWidth("* 超时 ") || ansi.Cut(row, icon.X, icon.X+icon.W) != icons.Slot(TooltipIcon) {
				t.Fatalf("help must follow the required label by one cell: %+v / %q", b.Targets, row)
			}
			if !editor.Contains(2, 1) || editor.Contains(icon.X-1, icon.Y) || editor.Contains(icon.X, icon.Y) || editor.Contains(icon.X+icon.W, 1) {
				t.Fatalf("caption, help and gap must have separate hit areas: %+v", editor)
			}
			cells := uv.NewScreenBuffer(56, 3)
			uv.NewStyledString(strings.Join(b.Lines, "\n")).Draw(cells, cells.Bounds())
			if cells.CellAt(0, 1).Style.Fg != lipgloss.Color(theme.Error) || cells.CellAt(2, 1).Style.Fg != lipgloss.Color(ink) {
				t.Fatalf("wrong required marker or label color in %q", b.Lines[1])
			}
			return b
		}
		empty := render(theme.Muted)
		other := fields.Input(&input, InputOptions{ID: "long"}, long)
		help, ok := layout.Find(other.Targets, layout.TooltipPrefix+"long")
		if !ok || help.X != ansi.StringWidth("  下载超时 ") || help.X+help.W+2 != fields.Offset ||
			!strings.HasPrefix(ansi.Strip(other.Lines[1]), "  下载超时 "+icons.Slot(TooltipIcon)+"  │") {
			t.Fatalf("long caption should set the control column: %q", ansi.Strip(other.Lines[1]))
		}
		input.Focus()
		focused := render(theme.Accent)
		if !strings.Contains(ansi.Strip(empty.Lines[1]), "45") || ansi.Strip(empty.Lines[1]) != ansi.Strip(focused.Lines[1]) || input.Value() != "" || input.Placeholder != "45" {
			t.Fatal("focus changed the caption or the default")
		}
		input.SetValue("30")
		input.Blur()
		b := render(theme.Muted)
		if clear, ok := layout.Find(b.Targets, options.ClearID); !ok || clear.Y != 1 || clear.X < fields.Offset+2+input.Width() {
			t.Fatal("clear target must follow the text")
		}
		options.ClearFocused = true
		render(theme.Accent)
		options.ClearFocused = false
		input.Reset()
		options.Invalid = true
		render(theme.Error)
	}
}

func TestFieldLayoutMeasuresHelpOnlyOnItsOwnLabel(t *testing.T) {
	long := InputLabel{Text: "下载超时"}
	short := InputLabel{Text: "地址", Tooltip: layout.Tooltip{Text: "URL"}}
	// Both captions fit in eight cells, including the two-cell Nerd icon.
	for _, icons := range []Icons{BasicIcons, NerdIcons} {
		fields := NewFieldLayout(30, 20, icons, long, short)
		if fields.Offset != 10 || fields.Width != 20 {
			t.Fatalf("unused help space pushed the fields into stacked layout: %+v", fields)
		}
		if narrower := NewFieldLayout(29, 20, icons, long, short); narrower.Offset != 0 {
			t.Fatalf("narrow fields need stacked captions: %+v", narrower)
		}
	}
}

func TestFieldLayoutKeepsUnitAndTrailingAction(t *testing.T) {
	input := NewTextInput("")
	label := InputLabel{Text: "Connection timeout", Required: true, Unit: "秒"}
	o := InputOptions{ID: "timeout", ClearID: "timeout.clear", Trailing: layout.Block{
		Lines: []string{"+"}, Targets: []layout.Region{{ID: "increase", W: 1, H: 1}},
	}}
	for _, width := range []int{16, 26, 30, 60, 26} {
		fields := NewFieldLayout(width, 20, BasicIcons, label)
		b := fields.Input(&input, o, label)
		action, ok := layout.Find(b.Targets, "increase")
		if !ok || ansi.Cut(ansi.Strip(b.Lines[action.Y]), action.X-3, action.X+1) != "秒 +" {
			t.Fatalf("width %d: misplaced unit or action: %+v", width, b)
		}
		if width >= 26 {
			row := 0
			if fields.Offset > 0 {
				row = 1
			}
			if !strings.Contains(ansi.Strip(b.Lines[row]), "* "+label.Text) {
				t.Fatalf("width %d: clipped label: %q", width, b.Lines)
			}
		}
	}
}

func TestFieldLayoutFallsBackWithoutMovingEditor(t *testing.T) {
	input := NewTextInput("example")
	label := InputLabel{Text: "Subscription URL", Required: true, Tooltip: layout.Tooltip{Text: "HTTP(S) or YAML"}}
	for _, w := range []int{16, 20, 25, 26, 38, 41, 42, 48} {
		for _, compact := range []bool{false, true} {
			o := InputOptions{ID: "address", Compact: compact}
			fields := NewFieldLayout(w, 20, BasicIcons, label)
			input.Blur()
			rest := fields.Input(&input, o, label)
			input.Focus()
			focused := fields.Input(&input, o, label)
			before, _ := layout.Find(rest.Targets, o.ID)
			after, _ := layout.Find(focused.Targets, o.ID)
			help, ok := layout.Find(focused.Targets, layout.TooltipPrefix+o.ID)
			if before != after || after.W+after.X != w || len(rest.Lines) != len(focused.Lines) || !ok {
				t.Fatalf("width %d: focus changed the layout: %+v / %+v", w, rest, focused)
			}
			// 2 marker cells + 16 label cells + 2 help cells + 2 gap + 20 control cells.
			if (after.Y > 0) != (w < 42) || (after.H == 1) != compact ||
				after.X == 0 && help.Y+1 != after.Y || after.X > 0 && help.Y != after.Y+after.H/2 {
				t.Fatalf("width %d compact=%v: broken label or input geometry: %+v", w, compact, focused.Targets)
			}
			for _, line := range focused.Lines {
				if ansi.StringWidth(line) > w {
					t.Fatalf("label exceeded %d cells: %q", w, line)
				}
			}
			if help.Tooltip.Text != label.Tooltip.Text || strings.Contains(ansi.Strip(strings.Join(focused.Lines, "\n")), label.Tooltip.Text) ||
				len(focused.Lines) != after.Y+after.H {
				t.Fatalf("width %d: format help should appear only on demand", w)
			}
		}
	}
}

func TestFieldPlaceholderTruncatesByCellAndRecovers(t *testing.T) {
	const hint = "测试 https://example.invalid/default"
	input := NewTextInput(hint)
	for _, width := range []int{60, 18, 60} {
		fields := NewFieldLayout(width, 20, BasicIcons, InputLabel{Text: "地址"})
		block := fields.Input(&input, InputOptions{ID: "address"}, InputLabel{Text: "地址"})
		hit, _ := layout.Find(block.Targets, "address")
		line := ansi.Strip(block.Lines[hit.Y+1])
		if !strings.Contains(line, layout.Crop(hint, hit.InputWidth)) || input.Placeholder != hint || input.Value() != "" {
			t.Fatalf("width %d: changed or clipped placeholder %q", width, line)
		}
	}
}

func TestFieldCaptionClipsIndependentlyOfTheEditor(t *testing.T) {
	input := NewTextInput("")
	caption := InputLabel{Text: "Subscription URL"}
	fields := NewFieldLayout(32, TextFieldWidth, BasicIcons, caption)
	block := fields.Input(&input, InputOptions{ID: "url"}, caption)
	editor, _ := layout.Find(block.Targets, "url")
	if !editor.Contains(0, 0) || editor.Y != 1 {
		t.Fatal("above caption is not clickable")
	}
	clipped, ok := layout.Clip(editor, 0, 1, 32, 3)
	if !ok || clipped.Contains(0, 0) || clipped.InputWidth != editor.InputWidth || clipped.InputOrigin() != editor.InputOrigin() {
		t.Fatalf("offscreen caption intercepted a click or moved the cursor: %+v", clipped)
	}
}
