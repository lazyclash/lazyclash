package profiles

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

const GlobalOverridePage = "global-manager"

// OverridePage keeps selection, scroll position and focus together when a
// nested editor, confirmation or preview temporarily covers the current page.
type OverridePage struct {
	Name          string
	Selected, Top int
	Focus         string
}

// OverrideWorkspace owns local navigation and the draft accepted by the UI.
// Workers only receive an OverrideSession snapshot, never the navigation stack.
type OverrideWorkspace struct {
	OverrideSession
	Page                     OverridePage
	history                  []OverridePage
	checkpoint               *OverrideSession
	Direct                   bool
	PreviewTab, PreviewFocus string
	Rule                     mihomo.RuleRow
	Operation, Confirmation  string
}

func NewOverrideWorkspace(store OverrideStore, page, focus string) OverrideWorkspace {
	return OverrideWorkspace{
		OverrideSession: NewOverrideSession(store),
		Page:            OverridePage{Name: page, Focus: focus},
		Direct:          isIncrementalPage(page),
		PreviewTab:      "effective",
	}
}

func isIncrementalPage(name string) bool {
	switch name {
	case "rules", "proxies", "groups":
		return true
	}
	return false
}

func (w *OverrideWorkspace) IncrementalPage() bool { return isIncrementalPage(w.Page.Name) }

func (w *OverrideWorkspace) PreviewKind() string {
	if kind, ok := strings.CutPrefix(w.Page.Name, "delta-"); ok && isIncrementalPage(kind) {
		return kind
	}
	return ""
}

func (w *OverrideWorkspace) IncrementalPreview() bool { return w.PreviewKind() != "" }

func (w *OverrideWorkspace) SavedIncrementalYAML() string { return w.Saved.YAML(w.PreviewKind()) }

func (w *OverrideWorkspace) AggregatePreview(wide bool) bool {
	return w.Page.Name == "preview" || wide && w.Page.Name == "hub"
}

func (w *OverrideWorkspace) WorkspacePage() bool {
	switch w.Page.Name {
	case "hub", "preview", "profile":
		return true
	default:
		return w.IncrementalPreview()
	}
}

func (w *OverrideWorkspace) Scope() bool {
	return w.Page.Name == "profile" || w.Page.Name == GlobalOverridePage
}

func (w *OverrideWorkspace) RailVisible(wide bool) bool {
	return w.Draft.Token != "" && (w.Page.Name == "hub" || wide && w.WorkspacePage())
}

func (w *OverrideWorkspace) Depth() int { return len(w.history) }

func (w *OverrideWorkspace) ParentIsEditor() bool {
	return len(w.history) > 0 && isIncrementalPage(w.history[len(w.history)-1].Name)
}

func (w *OverrideWorkspace) Open(name, focus string) {
	if isIncrementalPage(name) && w.PreviewKind() == name {
		start := w.OverrideSession
		w.checkpoint = &start
	}
	w.history = append(slices.Clone(w.history), w.Page)
	w.Page = OverridePage{Name: name, Focus: focus}
}

func (w *OverrideWorkspace) Back() {
	if len(w.history) == 0 {
		return
	}
	if w.Page.Name == "preview" {
		w.PreviewFocus = w.Page.Focus
	}
	if w.Page.Name == "input" {
		w.Operation = ""
	}
	w.Page = w.history[len(w.history)-1]
	w.history = w.history[:len(w.history)-1]
}

// SelectDetail replaces a sibling pane, leaving a single hub entry behind.
func (w *OverrideWorkspace) SelectDetail(index int, name, parentFocus, detailFocus string) bool {
	if index < 0 || w.Page.Name != "hub" && (len(w.history) != 1 || w.history[0].Name != "hub") {
		return false
	}
	if isIncrementalPage(name) {
		name = "delta-" + name
	}
	if w.Page.Name == name {
		return false
	}
	if w.Page.Name != "hub" {
		w.Back()
	}
	w.Page.Selected, w.Page.Focus = index, parentFocus
	w.Open(name, detailFocus)
	return true
}

func (w *OverrideWorkspace) BackToList() {
	for len(w.history) > 0 && (w.Page.Name == "input" || w.Page.Name == "rule-placement") {
		w.Back()
	}
}

func (w *OverrideWorkspace) Category() string {
	for i := len(w.history) - 1; i >= 0; i-- {
		if name := w.history[i].Name; isIncrementalPage(name) {
			return name
		}
	}
	return w.Page.Name
}

func (w *OverrideWorkspace) Rules() []mihomo.RuleRow { return w.Draft.View.RuleEditorRows }

func (w *OverrideWorkspace) Outbounds() []mihomo.OutboundRow { return w.OutboundRows(w.Category()) }

func (w *OverrideWorkspace) EditorChanged(unstagedYAML bool) bool {
	return unstagedYAML || w.ChangedSince(w.checkpoint)
}

// FinishEditor returns to the captured preview, retaining the committed
// session on save or restoring its parent on discard. A direct editor has no
// parent to resume, so its caller should close the dialog instead.
func (w *OverrideWorkspace) FinishEditor(saved bool) bool {
	if w.checkpoint == nil || !w.IncrementalPage() {
		return false
	}
	if !saved {
		w.OverrideSession = *w.checkpoint
	}
	w.checkpoint = nil
	w.Back()
	return true
}
