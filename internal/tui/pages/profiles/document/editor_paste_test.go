package document

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestEditorLargePasteAtClippedLineKeepsTheGutterAndText(t *testing.T) {
	src := "name: " + strings.Repeat("a", 20000) + "\n# end"
	e := NewEditor(src)
	e.Focus()
	e.Lines(52, 10)
	e.Scroll(65)
	e.Lines(52, 10)
	e.BeginSelection(10, 3)
	e.EndSelection()
	cut := e.Column()
	if e.window.column == 0 || e.window.suffix == "" {
		t.Fatal("expected a caret between two hidden parts of the same line")
	}
	block := strings.Repeat("  - '汉字e\u0301 🛸 test'\r\n", 151)
	e.Handle(tea.PasteMsg{Content: block}, src)
	lines := e.Lines(52, 10)
	want := src[:cut] + strings.ReplaceAll(block, "\r\n", "\n") + src[cut:]
	if e.Value() != want || e.Line() != 151 || e.Column() != 0 || e.HasSelection() {
		t.Fatal("paste lost hidden text or misplaced the caret")
	}
	// Growing the line numbers from two digits to three rewraps the prefix.
	for i, label := range map[int]string{0: "143│", 9: "152│"} {
		if !strings.HasPrefix(strings.TrimSpace(ansi.Strip(lines[i])), label) || e.PositionAt(0, i).Row != 142+i {
			t.Fatalf("row %d did not show the corresponding line number %s", i, label)
		}
	}
	e.Handle(tea.KeyPressMsg{Code: 'z', Text: "z"}, want)
	if e.Value() != want[:len(want)-len(src)+cut]+"z"+src[cut:] {
		t.Fatal("typing after a paste edited the wrong line")
	}
}

func TestEditorReplacementKeepsGraphemeBoundary(t *testing.T) {
	const left, right = "🇨", "🇳"
	for _, tc := range []struct {
		name string
		msg  tea.Msg
		want string
	}{
		{"paste", tea.PasteMsg{Content: "中"}, "中"},
		{"block", tea.PasteMsg{Content: "文\r\n\te\u0301"}, "文\n    e\u0301"},
		{"tab", tea.PasteMsg{Content: "\t"}, "    "},
		{"break", tea.PasteMsg{Content: "\r\n"}, "\n"},
		{"type", tea.KeyPressMsg{Code: '中', Text: "中"}, "中"},
		{"newline", tea.KeyPressMsg{Code: tea.KeyEnter}, "\n"},
	} {
		for _, span := range []struct {
			name, text string
			clipped    bool
		}{
			{"local", "abcd ", false},
			{"clipped", strings.Repeat("a", 20<<10) + "\n", true},
		} {
			t.Run(span.name+"/"+tc.name, func(t *testing.T) {
				src := left + span.text + right
				e := NewEditor(src)
				e.Focus()
				e.Lines(72, 12)
				for _, mod := range []tea.KeyMod{0, tea.ModCtrl | tea.ModShift, tea.ModShift} {
					e.Handle(tea.KeyPressMsg{Code: tea.KeyRight, Mod: mod}, src)
					e.Lines(72, 12)
				}
				e.Lines(120, 33)
				if (e.lineAnchor != nil) != span.clipped || e.SelectedText() != span.text {
					t.Fatal("expected a selection between two regional indicators")
				}
				e.Handle(tc.msg, src)
				e.Lines(72, 12)
				if e.Value() != left+tc.want+right || e.HasSelection() {
					t.Fatalf("replacement moved across the unselected prefix at %d:%d", e.Line(), e.Column())
				}
				e.Handle(tea.KeyPressMsg{Code: '!', Text: "!"}, e.Value())
				if e.Value() != left+tc.want+"!"+right {
					t.Fatal("typing after replacement missed the original boundary")
				}
			})
		}
	}
}

func TestEditorEmptyPasteKeepsSelectionAndUndo(t *testing.T) {
	long := strings.Repeat("x", 20<<10)
	for _, tc := range []struct {
		name, word string
		all        bool
	}{
		{"local", "word", false},
		{"clipped", long, false},
		{"all", long, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "key: " + tc.word + "\nend: 1"
			e := NewEditor(src)
			e.Focus()
			e.Lines(72, 12)
			if changed, problem := e.Format(); !changed || problem != "" {
				t.Fatalf("could not format draft: %q", problem)
			}
			before := e.Value()
			e.Lines(72, 12)
			want := tc.word + "\n"
			if tc.all {
				e.SelectAll()
				want = before
			} else {
				e.SetCursorColumn(5)
				for _, mod := range []tea.KeyMod{tea.ModCtrl | tea.ModShift, tea.ModShift} {
					e.Handle(tea.KeyPressMsg{Code: tea.KeyRight, Mod: mod}, before)
					e.Lines(72, 12)
				}
			}
			if e.SelectedText() != want {
				t.Fatal("expected a selection through the newline")
			}
			selection := e.SelectionState()
			for _, paste := range []struct{ content, problem string }{
				{"", ""},
				{"\x01\ufffd", ""},
				{"\x00\x01\ufffd", "yaml_editor.paste_invalid"},
				{"#\x00 note\r\nappend: []", "yaml_editor.paste_invalid"},
				{"# note\xffappend: []", "yaml_editor.paste_invalid"},
				{"# note\u0085append: []", "yaml_editor.paste_invalid"},
			} {
				if _, problem := e.Handle(tea.PasteMsg{Content: paste.content}, before); problem != paste.problem ||
					e.Value() != before || e.SelectionState() != selection {
					t.Errorf("paste %q: got %q, want %q with the original selection and draft", paste.content, problem, paste.problem)
				}
			}
			e.Handle(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl}, before)
			if e.Value() != src {
				t.Fatal("empty paste discarded the format undo")
			}
		})
	}
}

func TestEditorLargePasteReplacesDraftAndHonorsLimits(t *testing.T) {
	e := NewEditor(strings.Repeat("# hidden\n", 1000))
	e.Focus()
	e.Lines(90, 12)
	large := strings.Repeat("x", largeScalarSize)
	for _, tc := range []struct{ paste, want string }{
		{large, large},
		{large + "\nend\n", large + "\nend\n"},
		{large + "\t\x01", large + "    "},
		{strings.Repeat("a\n", MaxLines-1), strings.Repeat("a\n", MaxLines-1)},
	} {
		e.SelectAll()
		if _, problem := e.Handle(tea.PasteMsg{Content: tc.paste}, e.Value()); problem != "" {
			t.Fatal(problem)
		}
		e.Lines(90, 12)
		last := tc.want[strings.LastIndexByte(tc.want, '\n')+1:]
		if e.Value() != tc.want || e.HasSelection() || e.Line() != strings.Count(tc.want, "\n") || e.Column() != len(last) {
			t.Fatalf("wrong paste result for %d bytes, caret at %d:%d", len(tc.paste), e.Line(), e.Column())
		}
	}
	before := e.Value()
	if _, problem := e.Handle(tea.PasteMsg{Content: large + "\n"}, before); problem == "" || e.Value() != before {
		t.Fatal("paste exceeded the complete document line limit")
	}
}

func TestEditorLargeListStartsInABoundedWindow(t *testing.T) {
	const entry = "  - DOMAIN-SUFFIX,example.invalid,测试\n"
	src := "rules:\n" + strings.Repeat(entry, MaxLines-2)
	e := NewEditor(src)
	if e.Model.LineCount() > windowMargin(0)+1 || e.Value() != src || e.LineCount() != MaxLines {
		t.Fatal("initial buffer should contain only the first block, with the complete draft still available")
	}
	e.Focus()
	// The first real viewport can be taller than the initial block.
	lines := e.Lines(90, 46)
	if !strings.Contains(ansi.Strip(lines[45]), "测试") || e.PositionAt(0, 45).Row != 45 {
		t.Fatal("initial window did not expand to cover the viewport")
	}
	e.SelectAll()
	if _, err := e.Handle(tea.PasteMsg{Content: src}, src); err != "" {
		t.Fatal(err)
	}
	e.Lines(68, 12)
	if e.Value() != src || e.Line() != MaxLines-1 || e.Column() != 0 || e.HasSelection() {
		t.Fatal("replacing a long list should preserve the final empty line and reveal the caret")
	}
	e.Handle(tea.KeyPressMsg{Code: 'x', Text: "x"}, src)
	e.Lines(68, 12)
	if e.Value() != src+"x" || e.PositionAt(0, 11).Row != MaxLines-1 {
		t.Fatal("editing after paste should target the visible last line")
	}
	for _, suffix := range []string{"\t", "\x00", "\ufffd", "\n"} {
		if initialWindow(src + suffix).clipped() {
			t.Fatal("a hidden suffix bypassed sanitization or the line limit")
		}
	}
}

func BenchmarkEditorLargeListOpen(b *testing.B) {
	for _, tc := range []struct{ name, text string }{
		{"5000", strings.Repeat("- DOMAIN-SUFFIX,a.invalid,Proxy\n", 5000)},
		{"5000-long", strings.Repeat("- DOMAIN,"+strings.Repeat("a", 209)+".invalid,DIRECT\n", 5000)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				e := NewEditor(tc.text)
				e.Focus()
				e.Lines(100, 19)
				if e.Value() != tc.text || e.LineCount() != 5001 {
					b.Fatal("opening a list changed text")
				}
			}
		})
	}
}

func BenchmarkEditorLargePaste(b *testing.B) {
	for _, tc := range []struct{ name, text string }{
		{"5000", strings.Repeat("- DOMAIN-SUFFIX,a.invalid,Proxy\n", 5000)},
		{"64KiB", strings.Repeat("x", 64<<10)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				e := NewEditor("")
				e.Focus()
				e.Lines(100, 19)
				e.Handle(tea.PasteMsg{Content: tc.text}, "")
				e.Lines(100, 19)
				if e.Value() != tc.text {
					b.Fatal("paste changed text")
				}
			}
		})
	}
}
