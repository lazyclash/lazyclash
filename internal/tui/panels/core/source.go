package core

import (
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (w *Model) SourceSelector(locale i18n.Localizer, icons widget.Icons) widget.Select {
	value := "stable"
	if w.LocalMode {
		value = "local"
	} else if w.Specific {
		value = "specific"
	}
	stable := locale.T("dashboard.setup.stable")
	if w.UpdateCheck.LatestVersion != "" {
		stable = locale.T("dashboard.setup.stableRelease", layout.Clean(w.UpdateCheck.LatestVersion))
	}
	return widget.Select{Icons: icons, Value: value, Layout: widget.SelectField, Items: []widget.MenuItem{
		{ID: "stable", Label: stable},
		{ID: "specific", Label: locale.T("dashboard.setup.pinned")},
		{ID: "local", Label: locale.T("dashboard.setup.file")},
	}}
}

// SourceForm presents the same source, tag and local file inputs on the
// overview and in the replacement dialog. The caller supplies the route.
type SourceForm struct {
	Model                 *Model
	Controls              widget.ControlState
	Menu                  *widget.Menu
	Locale                i18n.Localizer
	Method                widget.Select
	MethodLabel           string
	SourceHint            string
	Address               *textinput.Model
	Width, FileLabelWidth int
	Inline, Compact       bool
	Checking, LocalOnly   bool
}

const (
	localPathExample = "/usr/local/bin/mihomo"
	proxyURLExample  = "http://127.0.0.1:7890"
)

func (f SourceForm) sourceWidths() (int, int) {
	if f.Model.LocalMode {
		return f.FileLabelWidth + 3, ansi.StringWidth(localPathExample) + 7
	}
	route := 19
	if f.Address != nil {
		// Use the same minimum for mirror and proxy URLs so switching
		// between them keeps a useful editor even with a short hint.
		hint := max(ansi.StringWidth(f.Locale.T("wizard.network.prefix_placeholder")), ansi.StringWidth(proxyURLExample))
		route = max(ansi.StringWidth(f.Method.Label())+4, hint+7)
	}
	return 21, route
}

func (f SourceForm) render(action layout.Block) layout.Block {
	w := f.Model
	source := w.SourceSelector(f.Locale, f.Controls.Icons)
	if source.Value == "stable" && f.Checking {
		source.Value, source.Placeholder = "", f.Locale.T("dashboard.setup.checking")
	}

	const gap = 1
	space := f.Width - gap
	if len(action.Lines) > 0 {
		space -= ansi.StringWidth(action.Lines[0]) + gap
	}
	minSource, minRoute := f.sourceWidths()
	wrapAction := f.Compact && space < minSource+minRoute && f.Width-gap >= minSource+minRoute
	if wrapAction {
		space = f.Width - gap
	}

	labels := []widget.InputLabel{{Text: f.Locale.T("dashboard.setup.source")}}
	if w.LocalMode {
		labels = append(labels, f.inputLabel("dashboard.setup.coreFile"))
	} else {
		labels = append(labels, widget.InputLabel{Text: f.Locale.T("dashboard.setup.downloadMethod")})
		if w.Specific {
			labels = append(labels, f.inputLabel("dashboard.setup.tag"))
		}
		if f.Address != nil {
			key := "wizard.network.prefix"
			if f.Method.Value == download.MethodProxy {
				key = "wizard.network.proxy_url"
			}
			labels = append(labels, f.inputLabel(key))
		}
	}
	// Budget both captions before dividing the row. The preferred 4:3 split
	// must leave room for the selected method and its address hint.
	left := widget.NewFieldLayout(f.Width, max(minSource, minRoute), f.Controls.Icons, labels...)
	stack := space < minSource+minRoute
	if !stack && space < minSource+minRoute+2*left.Offset {
		if f.Inline {
			left.Offset = 0
		} else {
			stack = true
		}
	}
	right, sourceWidth := left, f.Width
	if !stack {
		sourceWidth = max(minSource+left.Offset, min(space*4/7, space-minRoute-right.Offset))
		left.Width, right.Width = sourceWidth-left.Offset, space-sourceWidth-right.Offset
	}
	sourceFace := f.selector(SourceID, source, left.Width)
	if f.LocalOnly {
		sourceFace = layout.Block{Lines: []string{layout.Pad(f.Locale.T("dashboard.setup.file"), left.Width)}}
	}
	sourceField := f.labeled("dashboard.setup.source", left, sourceFace)
	var tagField, routeField layout.Block
	if w.LocalMode {
		input := w.Local
		input.Placeholder = localPathExample
		routeField = f.Field("local", "dashboard.setup.coreFile", input, right)
	} else {
		routeField = f.labeled("dashboard.setup.downloadMethod", right, f.downloadMethod(right.Width))
		if w.Specific {
			input := w.Version
			if w.UpdateCheck.LatestVersion != "" {
				input.Placeholder = layout.Clean(w.UpdateCheck.LatestVersion)
			}
			tagField = f.Field("version-input", "dashboard.setup.tag", input, left)
		}
	}

	var body layout.Block
	if stack {
		body.Append(sourceField)
		if len(tagField.Lines) > 0 {
			body.Blank()
			body.Append(tagField)
		}
		body.Blank()
		body.Append(routeField)
		body.Append(f.routeAddress(right))
	} else {
		if f.Inline && !wrapAction {
			body.Blank()
		}
		columns := []layout.Block{sourceField, routeField}
		if len(action.Lines) > 0 && !wrapAction {
			var button layout.Block
			if left.Offset == 0 {
				button.Blank()
			}
			button.Append(action)
			columns = append(columns, button)
		}
		body.Append(widget.Join(gap, columns...))
		right.Width = f.Width - sourceWidth - gap - right.Offset
		address := f.routeAddress(right)
		if f.SourceHint != "" && len(tagField.Lines) == 0 {
			hint := theme.Render(f.SourceHint, theme.Muted, f.Controls.Surface, f.Controls.Dim)
			tagField.Lines = []string{layout.Pad(hint, sourceWidth)}
		}
		if len(address.Lines) > 0 || len(tagField.Lines) > 0 {
			body.Blank()
			if len(tagField.Lines) == 0 {
				tagField.Lines = []string{strings.Repeat(" ", sourceWidth)}
			}
			body.Append(widget.Join(gap, tagField, address))
		}
	}
	if (stack || wrapAction) && len(action.Lines) > 0 {
		body.Blank()
		offset := max(0, f.Width-ansi.StringWidth(action.Lines[0]))
		for i := range action.Targets {
			action.Targets[i].X += offset
		}
		action.Lines[0] = layout.Pair("", action.Lines[0], f.Width)
		body.Append(action)
	}
	if path := strings.TrimSpace(w.Local.Value()); w.LocalMode && path != "" && !filepath.IsAbs(path) {
		body.Lines = append(body.Lines, strings.Split(layout.Wrap(theme.Render(f.Locale.T("dashboard.setup.pathHint"), theme.Muted, f.Controls.Surface, f.Controls.Dim), f.Width), "\n")...)
	}
	return body
}

func (f SourceForm) id(action string) string {
	if f.Inline {
		return "setup." + action
	}
	return action
}

func (f SourceForm) buttonOptions(id string) widget.ButtonOptions {
	options := f.Controls.Button(id)
	options.Disabled = f.Controls.Disabled
	return options
}

func (f SourceForm) selector(action string, choice widget.Select, width int) layout.Block {
	id := f.id(action)
	face, hit := choice.Render(id, f.buttonOptions(id), f.Menu != nil && f.Menu.SelectOpen(id), width)
	block := layout.Block{Lines: []string{face}}
	if hit.ID != "" {
		block.Targets = []layout.Region{hit}
	}
	return block
}

func (f SourceForm) labeled(label string, fields widget.FieldLayout, control layout.Block) layout.Block {
	color := theme.Muted
	if len(control.Targets) > 0 && control.Targets[0].ID == f.Controls.KeyboardFocus() {
		color = theme.Accent
	}
	heading := fields.Caption(widget.InputLabel{Text: f.Locale.T(label)}, color, f.Controls.Surface, f.Controls.Dim)
	control.Lines[0] = layout.Pad(control.Lines[0], fields.Width)
	return fields.Place(heading, control, 0)
}

func (f SourceForm) downloadMethod(width int) layout.Block {
	if f.Inline {
		return f.selector("method", f.Method, width)
	}
	options := f.buttonOptions("network")
	options.Kind = widget.ButtonModalSecondary
	method := layout.Crop(f.MethodLabel, width-6)
	face := widget.ButtonWithin(width, method+" "+f.Controls.Icons.Glyph(widget.IconDetail), options)
	b := layout.Block{Lines: []string{face}}
	if !options.Disabled {
		b.Targets = []layout.Region{{ID: "network", W: ansi.StringWidth(face), H: 1}}
	}
	return b
}

func (f SourceForm) inputLabel(key string) widget.InputLabel {
	return widget.InputLabel{Text: f.Locale.T(key), Required: !f.Inline}
}

func (f SourceForm) Field(action, label string, input textinput.Model, fields widget.FieldLayout) layout.Block {
	id := f.id(action)
	options := f.buttonOptions(id)
	focus := f.Controls.Focus
	options.Focused = focus == id
	if options.Focused && !options.Disabled {
		input.Focus()
	} else {
		input.Blur()
	}
	field := widget.InputOptions{
		ID: id, ClearID: id + ".clear", ClearHovered: f.Controls.Hover == id+".clear", ClearFocused: focus == id+".clear",
		Focused: options.Focused, Hovered: options.Hovered,
		Plain: options.Plain, Invalid: input.Err != nil, Disabled: options.Disabled,
	}
	field.FieldFace = f.Inline
	b := fields.Input(&input, field, f.inputLabel(label))
	if options.Disabled {
		b.Targets = nil
	}
	return b
}

func (f SourceForm) routeAddress(fields widget.FieldLayout) layout.Block {
	w := f.Model
	if !f.Inline || w.LocalMode || f.Address == nil {
		return layout.Block{}
	}
	input := *f.Address
	switch f.Method.Value {
	case download.MethodAccelerated:
		input.Placeholder = f.Locale.T("wizard.network.prefix_placeholder")
		address := f.Field("prefix", "wizard.network.prefix", input, fields)
		address.Append(networkview.MirrorLinks(fields.Width+fields.Offset, "setup.", f.Locale, f.Controls))
		return address
	case download.MethodProxy:
		input.Placeholder = proxyURLExample
		return f.Field("proxy-url", "wizard.network.proxy_url", input, fields)
	default:
		return layout.Block{}
	}
}
