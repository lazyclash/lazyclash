package network

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// The root supplies the profile document editor. The owning draft keeps it
// alive across review, validation failures and suspended dialogs.
type YAMLEditor interface {
	Value() string
	Handle(tea.Msg, string) (tea.Cmd, string)
	Focus() tea.Cmd
	Blur()
	Lines(width, rows int) []string
}

type yamlControls struct {
	modeID, textID string
	editor         YAMLEditor
}

func (p *Model) yamlControls() yamlControls {
	switch {
	case p.dnsMain():
		return yamlControls{DNSModeID, DNSYAMLID, p.Core.YAML}
	case p.Kind == "tun" && p.Step == "edit" && p.TUN.Generation != "":
		return yamlControls{TUNModeID, TUNYAMLID, p.TUN.YAML}
	}
	return yamlControls{}
}

func (p *Model) yamlLayout(doc modal.Document) yamlControls {
	// An unavailable instance shows only its diagnostic and Close, even
	// when a previously loaded TUN draft still exists.
	if len(doc.Targets) == 0 {
		return yamlControls{}
	}
	return p.yamlControls()
}

func (p *Model) YAMLInput(id string) YAMLEditor {
	if c := p.yamlControls(); id == c.textID {
		return c.editor
	}
	return nil
}

func (c yamlControls) label() string {
	if c.editor != nil {
		return "yaml_editor.form"
	}
	return "yaml_editor.yaml"
}

// Reserve the same cells for either label, including the keyboard gutter.
func (p *Model) yamlButton(doc modal.Document) widget.ButtonSpec {
	c := p.yamlControls()
	t := doc.Locale.T
	return widget.ButtonSpec{ID: c.modeID, Label: t(c.label()), Options: widget.ButtonOptions{
		Kind: widget.ButtonModalAccent, Surface: theme.ModalBackground,
		Width:       max(ansi.StringWidth(t("yaml_editor.yaml")), ansi.StringWidth(t("yaml_editor.form"))),
		Decorations: doc.Decorations, Plain: doc.Plain, Disabled: doc.Busy,
		Focused: doc.Pointer.Keyboard(p.Focus) == c.modeID, Hovered: doc.Hover == c.modeID,
	}}
}

func (p *Model) HeaderWidth(doc modal.Document) int {
	if p.yamlControls().modeID != "" {
		return doc.Width - p.yamlButton(doc).Width()
	}
	return doc.Width
}

func (p *Model) yamlHeader(doc modal.Document, title, subtitle string) layout.Block {
	b := p.yamlButton(doc)
	x := doc.Width - b.Width()
	header := modal.Title(title, x-1)
	line := header.Lines[0]
	if p.Kind == "tun" && subtitle != "" {
		line += "  " + theme.Render(subtitle, theme.Muted, theme.ModalBackground, false)
	}
	if draft := doc.Locale.T("yaml_editor.draft"); ansi.StringWidth(line)+2+ansi.StringWidth(draft) <= x && p.Changed() {
		line += "  " + theme.Render(draft, theme.Muted, theme.ModalBackground, false)
	}
	header.Lines[0] = layout.Pad(line, x) + widget.Button(b.Label, b.Options)
	if !doc.Busy {
		header.Targets = []layout.Region{{ID: b.ID, X: x, W: b.Width(), H: 1}}
	}
	return header
}

func (m Editor) openYAML(id, text string) YAMLEditor {
	editor := m.NewYAML(text)
	p := m.Panel
	if editor.Value() != text {
		p.Problem = m.Locale.T("access.listTooLong")
		return nil
	}
	p.Focus, p.Problem, p.Reveal = id, "", true
	p.Viewport.GotoTop()
	return editor
}

func yamlField(d *modal.Document, id, hint string) {
	d.Hint(hint)
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: len(d.Lines), W: d.Width, H: 1})
	d.Blank() // Expand this last row after measuring the footer and errors.
}

func (p *Model) fitYAML(doc *modal.Document, editor YAMLEditor, available int) {
	hit := &doc.Targets[len(doc.Targets)-1]
	hit.H = max(1, available-hit.Y)
	if p.Focus == hit.ID {
		editor.Focus()
	} else {
		editor.Blur()
	}
	doc.Lines = append(doc.Lines[:hit.Y], editor.Lines(doc.Width, hit.H)...)
}
