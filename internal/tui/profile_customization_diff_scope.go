package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	customizationDiffLocal = "customization.diff-scope.local"
	customizationDiffAll   = "customization.diff-scope.all"
)

// Keep at most one baseline per accepted snapshot. Request identity also
// distinguishes reopened workspaces or two snapshots with the same edit token.
type workspaceLocalDiff struct {
	request *byte
	cancel  context.CancelFunc
	before  []byte
	err     error
	ready   bool
}

func (c *customizationEditor) resetWorkspaceLocalDiff() {
	if c.localDiff.cancel != nil {
		c.localDiff.cancel()
	}
	c.localDiff = workspaceLocalDiff{}
}

func workspaceDiffScopeID(id string) bool {
	return id == customizationDiffLocal || id == customizationDiffAll
}

func (m *Model) workspaceDiffShown() bool {
	c := &m.profileDialogs.customization
	return c.AggregatePreview(m.customizationWide()) && c.PreviewTab == "diff" && c.Draft.Token != ""
}

func (m *Model) workspaceDiffScopeControl(short bool) widget.Segmented {
	c := &m.profileDialogs.customization
	selected := customizationDiffLocal
	if c.fullDiff {
		selected = customizationDiffAll
	}
	suffix := ""
	if short {
		suffix = "_short"
	}
	return widget.Segmented{Shape: m.controlShape(), Surface: modalBackground,
		Items: []widget.Segment{
			{ID: customizationDiffLocal, Label: m.tr("customization.workspace.diff_local" + suffix)},
			{ID: customizationDiffAll, Label: m.tr("customization.workspace.diff_all" + suffix)},
		},
		Selected: selected, PointerFocus: m.dialogPointer, Focused: c.Page.Focus, Hovered: m.hover,
		Disabled: m.busy, Plain: m.lowColor(),
	}
}

func (m *Model) loadWorkspaceLocalDiff() tea.Cmd {
	c := &m.profileDialogs.customization
	if m.form != customizationForm || m.busy || m.quitting || !m.workspaceDiffShown() ||
		c.fullDiff || c.localDiff.request != nil || len(c.Draft.Effective) == 0 {
		return nil
	}
	backend, ok := m.backend.(customizationBackend)
	if !ok {
		return nil
	}
	request, draft := new(byte), c.Draft
	ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
	c.localDiff = workspaceLocalDiff{request: request, cancel: cancel}
	return func() tea.Msg {
		defer cancel()
		raw, err := backend.BuildProfileLocalBaseline(ctx, draft)
		return workspaceLocalDiff{request: request, before: raw, err: err, ready: true}
	}
}

func (m *Model) acceptWorkspaceLocalDiff(msg workspaceLocalDiff) {
	c := &m.profileDialogs.customization
	if msg.request != nil && msg.request == c.localDiff.request {
		c.localDiff = msg
		if !c.fullDiff {
			c.inlineStale = true
		}
	}
}

func (m *Model) workspaceDiffInputs() (before, after []byte, err error, available bool) {
	c := &m.profileDialogs.customization
	if len(c.Draft.Effective) == 0 {
		return nil, nil, nil, false
	}
	if c.fullDiff {
		return c.Draft.Source, c.Draft.Effective, nil, true
	}
	return c.localDiff.before, c.Draft.Effective, c.localDiff.err, c.localDiff.ready && c.localDiff.err == nil
}

func (m *Model) workspaceDiffInline() document.Viewer {
	before, after, err, available := m.workspaceDiffInputs()
	switch {
	case err != nil:
		return plainWorkspaceViewport(m.tr("customization.workspace.diff_local_failed", m.localizeError(err)))
	case !available && len(after) != 0:
		return plainWorkspaceViewport(m.tr("customization.workspace.diff_local_loading"))
	case !available:
		return plainWorkspaceViewport(m.tr("customization.workspace.preview_unavailable"))
	case len(before)+len(after) > 384<<10:
		return plainWorkspaceViewport(m.tr("customization.workspace.large_diff"))
	default:
		diff, changes := document.Compare(before, after).Compact(m.tr("customization.no_diff"), m.tr("customization.rule_diff_limit"))
		return document.NewCompactViewer(m.workspaceInlineText(diff), changes)
	}
}
