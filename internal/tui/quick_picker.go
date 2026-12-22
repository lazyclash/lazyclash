package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/routemode"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Keep the original choices while filtering. A snapshot arriving beneath the
// dialog must not silently replace the member or mode under the cursor.
type quickPicker struct {
	control  widget.Select
	members  *routeMemberMenu
	title    string
	query    string
	selected int
	active   bool
}

func (m *Model) quickModes(view overview.View) widget.Select {
	modes, _ := view.ModeControl()
	control := widget.Select{
		Value: modes.Selected, Placeholder: m.tr("dashboard.status.unknown"),
		SearchPlaceholder: m.tr("quick.modeSearch"),
	}
	for _, item := range modes.Items {
		if modes.Enabled(item.ID) && strings.HasPrefix(item.ID, "mode.") {
			control.Items = append(control.Items, widget.MenuItem{ID: item.ID, Label: item.Label})
		}
	}
	return control
}

func (m *Model) openQuickPicker(a quickAction) {
	p := &quickPicker{title: a.label, query: m.input.Value(), selected: m.quick.selected, active: m.snapshot.Service.Active}
	view := m.overviewFrame()
	if a.id == quickMember {
		group, ok := view.MemberGroup()
		if !ok {
			return
		}
		p.members = &routeMemberMenu{group: group, directory: m.snapshot}
		p.control = m.routeMemberSelect(group)
		p.title += " · " + layout.Clean(group.Name)
	} else {
		p.control = m.quickModes(view)
		if !p.active {
			p.title = m.tr("quick.nextStart", p.title)
		}
	}
	if len(p.control.Items) < 2 {
		return
	}
	m.input.Reset()
	m.input.Placeholder = p.control.SearchPlaceholder
	m.quick = quickActionsState{picker: p}
	for i, item := range p.control.Items {
		if item.ID == p.control.Value {
			m.quick.selected = i
			break
		}
	}
}

func (m *Model) backToQuickActions() {
	p := m.quick.picker
	m.quick = quickActionsState{selected: p.selected}
	m.input.Placeholder = m.tr("quick.search")
	m.input.SetValue(p.query)
	m.input.CursorEnd()
}

func (m *Model) quickPickerCurrent(p *quickPicker) bool {
	if p.members != nil {
		return m.routeSelectionCurrent(p.members)
	}
	modes := m.quickModes(m.overviewFrame())
	return len(modes.Items) > 1 && modes.Value == p.control.Value && m.snapshot.Service.Active == p.active
}

func (p *quickPicker) matches(query string) []quickAction {
	query = strings.ToLower(strings.TrimSpace(query))
	items := []quickAction{}
	for i, item := range p.control.Items {
		label := layout.Clean(item.Label)
		if query != "" {
			terms := label
			if p.members == nil {
				mode := strings.TrimPrefix(item.ID, "mode.")
				terms += " " + mode + " " + routemode.Label(mode, i18n.New(i18n.Chinese))
			}
			if !strings.Contains(strings.ToLower(terms), query) {
				continue
			}
		}
		// Provider-supplied names must never be interpreted as control IDs.
		items = append(items, quickAction{id: "quick.option." + strconv.Itoa(i), label: label, detail: item.Suffix, value: item.ID})
	}
	return items
}

func (m *Model) applyQuickChoice(p *quickPicker, value string) tea.Cmd {
	valid := m.quickPickerCurrent(p)
	m.closeQuickActions()
	if !valid || value == p.control.Value {
		return nil
	}
	if p.members != nil {
		return m.applyObservedMember(p.members, value)
	}
	modes, _ := m.overviewFrame().ModeControl()
	if modes.Enabled(value) {
		return m.activateMode(value)
	}
	return nil
}
