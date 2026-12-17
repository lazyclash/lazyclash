package providers

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Frame) searchWidth(width int) int {
	if m.received && m.snapshot.State == "ready" {
		return components.SearchCountFieldWidth(width, len(m.snapshot.Providers))
	}
	return min(components.MaxInputWidth, max(1, width))
}

func (m *Frame) countLabel(matches int) string {
	p := m.Model
	if !p.received || p.snapshot.State != "ready" {
		return ""
	}
	total := len(p.snapshot.Providers)
	if strings.TrimSpace(p.search.Value()) == "" {
		return m.tr("providers.count", total)
	}
	return m.tr("providers.filtered_count", matches, total)
}

func (m *Frame) progressLabel() string {
	p := m.Model
	if !p.received || p.snapshot.State != "ready" {
		return ""
	}
	var status []string
	if p.pending {
		status = append(status, m.tr("providers.refreshing"))
	}
	if running := p.running(); running > 0 || len(p.queue) > 0 {
		status = append(status, m.tr("providers.progress", running, len(p.queue)))
	}
	return strings.Join(status, " · ")
}

func (m *Frame) toolbar(width, rows, matches int) layout.Block {
	fieldWidth := m.searchWidth(width)
	input := m.search
	input.Placeholder = m.searchPlaceholder()
	b := components.Input(input, components.InputOptions{
		ID: "providers.search", ClearID: "providers.clear", Surface: theme.ModalBackground, Width: fieldWidth,
		Focused: m.Focus == "providers.search", Hovered: m.Hover == "providers.search",
		Disabled: m.Disabled, ClearFocused: m.Focus == "providers.clear", ClearHovered: m.Hover == "providers.clear",
	})
	count, status := m.countLabel(matches), m.progressLabel()
	if count != "" && !components.AppendSearchCount(&b, width, fieldWidth, count, theme.ModalBackground) {
		if status != "" {
			count += " · " + status
		}
		status = count
	}
	b.Lines = append(b.Lines, theme.Render(layout.Crop(status, width), theme.Muted, theme.ModalBackground, false))
	b.ClipRows(width, 0, rows)
	return b
}

func (m *Frame) updateLabel(provider row) (string, bool) {
	if !provider.updateable {
		return "", false
	}
	label := m.tr("providers.update")
	if strings.EqualFold(provider.VehicleType, "File") {
		label = m.tr("providers.reload")
	}
	update := m.updates[provider.Name]
	busy := update.state == "queued" || update.state == "updating"
	switch update.state {
	case "queued":
		label = m.tr("providers.queued")
	case "updating":
		label = m.tr("providers.updating")
	case "failed":
		label = m.tr("providers.retry")
	}
	return label, !busy && !m.Disabled && m.active && m.Visible
}

func (m *Frame) updateButton(provider row, width int, surface string) string {
	label, enabled := m.updateLabel(provider)
	// Keep a name cell, the row gutter and the gap beside a complete button.
	// Smaller rows retain keyboard updates instead of an invisible hit target.
	if label == "" || width < ansi.StringWidth(label)+8 {
		return ""
	}
	options := m.buttonOptions("provider.update."+provider.Name, components.ButtonModalSecondary)
	options.Surface = surface
	options.Disabled = !enabled
	update := m.updates[provider.Name]
	options.Busy = update.state == "queued" || update.state == "updating"
	return components.ButtonWithin(width-3-ansi.StringWidth(layout.Clean(provider.Name)), label, options)
}

func (m *Frame) rowLines(provider row, width int) ([]string, string) {
	id := "provider.row." + provider.Name
	updateID := "provider.update." + provider.Name
	surface := theme.ModalBackground
	switch {
	case m.PointerFocus.Keyboard(m.Focus) == id || m.PointerFocus.Keyboard(m.Focus) == updateID:
		// Keep the modal update button distinct from the focused row.
		surface = theme.Panel
	case !m.Plain && m.Hover == id:
		surface = theme.HoverBackground
	}
	marker, nextMarker, markerColor := "  ", "  ", theme.Focus
	if m.PointerFocus.Keyboard(m.Focus) == id {
		marker, nextMarker, markerColor = components.IconFocus+" ", "  ", theme.Focus
	}
	button := m.updateButton(provider, width, surface)
	nameWidth := max(0, width-2)
	if button != "" {
		nameWidth = max(0, nameWidth-ansi.StringWidth(button)-1)
	}
	first := theme.Render(marker, markerColor, surface, false) + theme.Render(layout.Pad(layout.Clean(provider.Name), nameWidth), theme.Foreground, surface, false)
	if button != "" {
		first += theme.Render(" ", theme.Foreground, surface, false) + button
	}
	metadata := []string{layout.Clean(provider.VehicleType)}
	if provider.Behavior != "" {
		metadata = append(metadata, layout.Clean(provider.Behavior))
	}
	if provider.Format != "" {
		metadata = append(metadata, layout.Clean(provider.Format))
	}
	metadata = append(metadata, m.tr("providers.entries."+string(m.kind), provider.Count))
	second := strings.Join(metadata, " · ")
	when := m.tr("providers.unknown_time")
	if !provider.UpdatedAt.IsZero() {
		when = provider.UpdatedAt.Local().Format("2006-01-02 15:04:05")
	}
	third, color := m.tr("providers.updated_at", when), theme.Muted
	update := m.updates[provider.Name]
	switch update.state {
	case "queued":
		third += " · " + m.tr("providers.queued")
	case "updating":
		third += " · " + m.tr("providers.updating")
	case "success":
		third += " · " + m.tr("providers.success")
		color = theme.Success
	case "unconfirmed":
		third = m.localizeError(update.err)
		color = theme.Warning
	case "failed":
		third = m.tr("providers.failed", m.localizeError(update.err))
		color = theme.Error
	default:
		if !provider.updateable {
			third += " · " + m.tr("providers.readonly")
		}
	}
	prefix := theme.Render(nextMarker, markerColor, surface, false)
	return []string{
		theme.Render(layout.Pad(first, width), theme.Foreground, surface, false),
		theme.Render(layout.Pad(prefix+theme.Render(layout.Crop(second, max(0, width-2)), theme.Muted, surface, false), width), theme.Foreground, surface, false),
		theme.Render(layout.Pad(prefix+theme.Render(layout.Crop(layout.Clean(third), max(0, width-2)), color, surface, false), width), theme.Foreground, surface, false),
	}, surface
}

func (m *Frame) body(width, height int, list []row) layout.Block {
	p := m.Model
	if len(list) == 0 {
		o := components.EmptyStateOptions{Title: m.tr("providers.none." + string(p.kind)), Surface: theme.ModalBackground}
		switch {
		case !m.Access.Available():
			o.Title = m.tr("providers.unsupported")
		case !p.received:
			o.Title = m.tr("providers.loading")
		case p.snapshot.State == "stopped" || p.snapshot.State == "uninstalled":
			o.Title = m.tr("providers.core_idle." + string(p.kind))
		case p.snapshot.State == "unsupported":
			o.Title = m.tr("providers.unsupported")
		case p.err != nil || p.snapshot.Error != "" || p.snapshot.State != "ready":
			o.Title, o.Error = m.tr("empty.providers.read_failed"), true
			o.Detail = m.Locale.Diagnostic(p.snapshot.Error, p.snapshot.Diagnostic)
			if p.err != nil {
				o.Detail = m.localizeError(p.err)
			}
			if o.Detail == "" {
				o.Detail = m.tr("providers.unavailable")
			}
			o.ActionID, o.ActionLabel = "providers.reload", m.tr("providers.retry")
			o.ActionKind = components.ButtonPrimary
			o.InlineAction, o.Disabled = true, p.pending || !p.active
		case len(p.snapshot.Providers) > 0:
			o.Title = m.tr("providers.no_matches." + string(p.kind))
		}
		o.Disabled = o.Disabled || m.Disabled
		return components.EmptyState(width, height, o, m.buttonOptions(o.ActionID, o.ActionKind))
	}
	var b layout.Block
	add := func(value, color string) {
		b.Lines = append(b.Lines, strings.Split(layout.Wrap(theme.Render(layout.Clean(value), color, theme.ModalBackground, false), max(1, width)), "\n")...)
	}
	if p.err != nil {
		add(m.localizeError(p.err), theme.Error)
	} else if p.snapshot.Error != "" {
		add(m.Locale.Diagnostic(p.snapshot.Error, p.snapshot.Diagnostic), theme.Error)
	}
	var areas []layout.RowArea
	for index, provider := range list {
		if index > 0 {
			b.Blank()
		}
		row := len(b.Lines)
		label, enabled := m.updateLabel(provider)
		if enabled && width >= ansi.StringWidth(label)+8 {
			// Buttons have a two-cell focus gutter and one cell of face padding
			// on either side, in both color and plain modes. Geometry needs no ANSI.
			buttonWidth := ansi.StringWidth(label) + 4
			b.Targets = append(b.Targets, layout.Region{ID: "provider.update." + provider.Name, X: max(0, width-buttonWidth), Y: row, W: buttonWidth, H: 1})
		}
		lines, surface := m.rowLines(provider, width)
		hit := layout.Region{ID: "provider.row." + provider.Name, Y: row, W: width, H: len(lines)}
		b.Targets = append(b.Targets, hit)
		b.Lines = append(b.Lines, lines...)
		if !m.Plain && surface != theme.ModalBackground {
			areas = append(areas, layout.RowArea{Region: hit, Surface: surface})
		}
	}
	layout.ExtendHighlights(b.Lines, areas, theme.ModalBackground)
	return b
}

func (m *Frame) batchSummary(action batchAction, width int) string {
	if !m.received || m.snapshot.State != "ready" {
		return ""
	}
	if action.id == "providers.all" {
		return m.tr("providers.update_count", action.total)
	}
	summary := m.tr("providers.update_scope", len(action.names), action.total)
	if ansi.StringWidth(summary) > width {
		return m.tr("providers.update_scope_short", len(action.names), action.total)
	}
	return summary
}

// The provider viewport is separate from the effective-rule list underneath it.
func (m *Frame) Render(base string, surface func() components.Surface) (string, []layout.Region) {
	view, hits := m.render(base, surface())
	p := m.Model
	if len(p.controls) > 0 && !p.hasControl(m.Focus) {
		// A resize or fresh observation can remove the focused editor or retry.
		p.search.Blur()
		p.editing = false
		m.Focus = "providers.back"
		switch {
		case p.hasControl("providers.reload"):
			m.Focus = "providers.reload"
		case p.hasControl("providers.search"):
			m.Focus = "providers.search"
		}
		return m.render(base, surface())
	}
	return view, hits
}

func (m *Frame) render(base string, surface components.Surface) (string, []layout.Region) {
	p := m.Model
	w, h := surface.Bounds.W, surface.Bounds.H
	p.bounds = surface.Bounds
	p.controls, p.rowTargets = nil, nil
	p.bodyBounds = layout.Region{}
	if w <= 0 || h <= 0 {
		return surface.Render(base), nil
	}
	inner, inset := w-2*components.DialogInset, components.DialogInset
	bodyY, bodyH := 8, h-11
	closeY := h - 2
	var hits []layout.Region
	list := m.filtered()
	compact := w < 24 || h < 12 || h < 15 && (p.snapshot.State != "ready" || p.err != nil || p.snapshot.Error != "")
	if compact {
		// Keep the body available for the status and diagnosis near the minimum size.
		inset = min(1, (w-1)/2)
		inner = w - 2*inset
		bodyY, closeY = 1, h-1
		surface.Put(inset, 0, layout.Crop(m.title(), inner))
		if h >= 5 && inner >= 10 && p.snapshot.State == "ready" && len(p.snapshot.Providers) > 0 {
			components.ResizeInput(&p.search, components.SearchInputWidth(inner))
			input := p.search
			input.Placeholder = m.searchPlaceholder()
			search := components.Input(input, components.InputOptions{
				ID: "providers.search", ClearID: "providers.clear", Width: inner, Surface: theme.ModalBackground,
				Compact: true, Focused: m.Focus == "providers.search", Hovered: m.Hover == "providers.search",
				ClearFocused: m.Focus == "providers.clear", ClearHovered: m.Hover == "providers.clear",
			})
			surface.Put(inset, bodyY, layout.Crop(search.Lines[0], inner))
			for _, target := range search.Targets {
				target.X += inset
				target.Y += bodyY
				hits = append(hits, surface.Screen(target))
			}
			bodyY++
		}
		bodyH = max(0, closeY-bodyY)
	} else {
		action := m.batch(list)
		options := m.buttonOptions(action.id, components.ButtonPrimary)
		options.Disabled = !action.enabled
		button := components.ButtonWithin(inner-ansi.StringWidth(m.title())-1, action.label, options)
		buttonWidth := min(inner, ansi.StringWidth(button))
		titleY := 1
		if ansi.StringWidth(m.title())+buttonWidth+1 > inner {
			titleY = 0
		}
		surface.Put(inset, titleY, layout.Crop(m.title(), inner))
		surface.Put(w-inset-buttonWidth, 1, layout.Crop(button, buttonWidth))
		if summary := layout.Crop(m.batchSummary(action, inner), inner); summary != "" {
			surface.Put(w-inset-ansi.StringWidth(summary), 2, theme.Render(summary, theme.Muted, theme.ModalBackground, false))
		}
		if action.enabled {
			hits = append(hits, surface.Screen(layout.Region{ID: action.id, X: w - inset - buttonWidth, Y: 1, W: buttonWidth, H: 1}))
		}
		components.ResizeInput(&p.search, components.SearchInputWidth(m.searchWidth(inner)))
		search := m.toolbar(inner, 4, len(list))
		for i, line := range search.Lines {
			surface.Put(inset, 3+i, layout.Pad(line, inner))
		}
		for _, target := range search.Targets {
			target.X += inset
			target.Y += 3
			hits = append(hits, surface.Screen(target))
		}
		surface.Divider(7)
		surface.Divider(h - 3)
	}
	// Mouse hits put the nested clear button first. Keyboard visits the editor first.
	for _, hit := range hits {
		if hit.ID != "providers.clear" {
			p.controls = append(p.controls, hit)
		}
	}
	for _, hit := range hits {
		if hit.ID == "providers.clear" {
			p.controls = append(p.controls, hit)
		}
	}
	p.bodyBounds = surface.Screen(layout.Region{X: inset, Y: bodyY, W: inner, H: bodyH})
	resized := p.viewport.Width() != inner || p.viewport.Height() != bodyH
	p.viewport.SetWidth(inner)
	p.viewport.SetHeight(bodyH)
	var doc layout.Block
	if bodyH > 0 {
		doc = m.body(inner, bodyH, list)
	}
	p.rowTargets = doc.Targets
	p.viewport.SetContent(strings.Join(doc.Lines, "\n"))
	if len(list) == 0 {
		p.viewport.GotoTop()
	}
	if (resized || p.revealAfterLayout) && m.rowFocused() {
		m.revealSelection()
	}
	p.revealAfterLayout = false
	for i, line := range strings.Split(p.viewport.View(), "\n") {
		if i >= bodyH {
			break
		}
		surface.Put(inset, bodyY+i, layout.Pad(line, inner))
	}
	for _, target := range doc.Targets {
		target.X += p.bodyBounds.X
		target.Y += p.bodyBounds.Y - p.viewport.YOffset()
		p.controls = append(p.controls, target)
		if clipped, ok := layout.Clip(target, p.bodyBounds.X, p.bodyBounds.Y, inner, bodyH); ok {
			hits = append(hits, clipped)
		}
	}
	back := components.FooterButton{ID: "providers.back", Label: m.tr("providers.close"),
		Options: m.buttonOptions("providers.back", components.ButtonModalSecondary)}
	closeHits := surface.PutBlock(inset, closeY, components.FooterButtons(inner, back))
	hits, p.controls = append(hits, closeHits...), append(p.controls, closeHits...)
	if bodyH > 0 && p.viewport.TotalLineCount() > bodyH {
		surface.Put(w-components.DialogPadding, bodyY+bodyH-1, theme.Render(components.IconScrollBoth, theme.Info, theme.ModalBackground, false))
	}
	return surface.Render(base), hits
}

func (m *Frame) buttonOptions(id string, kind components.ButtonKind) components.ButtonOptions {
	return components.ButtonOptions{Kind: kind, Surface: theme.ModalBackground, Focused: m.PointerFocus.Keyboard(m.Focus) == id, Hovered: m.Hover == id, Plain: m.Plain}
}
