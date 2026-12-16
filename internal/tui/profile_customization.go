package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

const (
	customizationForm           = "profile-customization"
	profileGlobalOverrideAction = "profiles.global-override"
	globalOverridePage          = profilepage.GlobalOverridePage
)

const (
	customList            = "customization.list"
	customText            = "customization.text"
	customBack            = "customization.back"
	customClose           = "customization.close"
	customAdd             = "customization.add"
	customSave            = "customization.save"
	customDocument        = "customization.document"
	customIncrementalEdit = "customization.incremental.edit"
	customOpenDocument    = "customization.open-document"
	customOverrideToggle  = "customization.override.toggle"
	customOverrideDelete  = "customization.override.delete"
	customOverrideEdit    = "customization.override.edit"
)

type customizationBackend interface {
	profilepage.OverrideStore
	SetProfileOverrideEnabled(context.Context, string, bool) error
	BuildProfileLocalBaseline(context.Context, app.ProfileCustomization) ([]byte, error)
}

type customizationInlineState struct {
	key     string
	viewer  runtimeConfigViewer
	limited bool
}

type customizationWidgets struct {
	text        textarea.Model
	inline      runtimeConfigViewer
	incremental incrementalEditor
}

type customizationEditor struct {
	profilepage.OverrideWorkspace
	*customizationWidgets
	global        *app.ProfileDocument
	refreshParent bool
	parentInline  *customizationInlineState
	id, origin    string
	viewerTitle   string
	returnFromDoc bool
	fullDiff      bool
	localDiff     workspaceLocalDiff
	inlineKey     string
	inlineLimited bool
	inlineStale   bool
	railTop       int
	saveNoticeID  uint64
}

type customizationResult struct {
	id        uint64
	operation string
	session   profilepage.OverrideSession
	global    *app.ProfileDocument
	err       error
	saveOutcome
}

func (c *customizationEditor) start(id, origin string, workspace profilepage.OverrideWorkspace) {
	c.resetWorkspaceLocalDiff()
	*c = customizationEditor{
		OverrideWorkspace: workspace, customizationWidgets: &customizationWidgets{},
		id: id, origin: origin,
	}
}

func (m *Model) openProfileCustomization(id, origin string) tea.Cmd {
	return m.openProfileCustomizationPage(id, origin, "hub")
}

func (m *Model) openProfileDiagnostics(id string) tea.Cmd {
	cmd := m.openProfileCustomization(id, "profile-diagnostics")
	if cmd == nil {
		return nil
	}
	c := &m.profileDialogs.customization
	c.PreviewTab = "diagnostics"
	if !m.customizationWide() {
		c.Open("preview", customList)
	}
	c.Page.Focus = customizationPreviewPrefix + c.PreviewTab
	return cmd
}

func (m *Model) openProfileCustomizationPage(id, origin, page string) tea.Cmd {
	backend, ok := m.backend.(customizationBackend)
	if !ok {
		return nil
	}
	m.profilesUI.Blur()
	m.form, m.name = customizationForm, id
	c := &m.profileDialogs.customization
	c.start(id, origin, profilepage.NewOverrideWorkspace(backend, page, customizationAction(0)))
	m.failure = ""
	if page == "hub" {
		c.Page.Focus = customizationRailPreview
	}
	focus := m.beginIncrementalEditor()
	if focus != nil {
		return tea.Batch(m.reloadCustomization(), focus)
	}
	return m.reloadCustomization()
}

func (m *Model) openGlobalOverride() tea.Cmd {
	if _, ok := m.backend.(customizationBackend); !ok {
		return nil
	}
	c := &m.profileDialogs.customization
	if m.form == customizationForm && c.WorkspacePage() {
		c.parentInline = &customizationInlineState{c.inlineKey, c.inline, c.inlineLimited}
		c.Open(globalOverridePage, customList)
	} else {
		m.profilesUI.Blur()
		m.form, m.name = customizationForm, ""
		c.start("", profileGlobalOverrideAction, profilepage.NewOverrideWorkspace(nil, globalOverridePage, customBack))
	}
	c.global, c.refreshParent = nil, false
	c.Page.Focus = customBack
	m.failure = ""
	return m.reloadCustomization()
}

func (m *Model) runCustomizationJob(operation string, work func(context.Context) customizationResult) tea.Cmd {
	c := &m.profileDialogs.customization
	c.incremental.blockedDelete = nil
	title, profileID := m.tr("customization.title"), c.id
	if c.Page.Name == globalOverridePage {
		title, profileID = m.tr("customization.global"), ""
	}
	ctx := m.newJob("profile.customization."+operation, m.profileNotification("customization."+operation, title, profileID))
	id, backend := m.id, m.backend
	m.message = m.tr("customization.working")
	if operation == "save" && c.IncrementalPage() {
		m.message = m.incrementalLabel("saving")
	}
	return tea.Batch(func() tea.Msg {
		result := work(ctx)
		result.id, result.operation = id, operation
		if result.err == nil && (operation == "save" || operation == "override") {
			// The write has committed. Neither follow-up read can undo it.
			ctx, cancel := afterActionContext(ctx)
			defer cancel()
			var documentErr error
			if operation == "override" {
				doc, err := backend.GetProfileDocument(ctx, "", app.ProfileOverrides)
				if err == nil {
					result.global = &doc
				}
				documentErr = err
			}
			snapshot, err := backend.Snapshot(ctx)
			if err != nil {
				err = diagnostic.New("diagnostic.refresh_state", "refresh current state: %w", err)
			}
			result.saveOutcome = observedSave(true, snapshot, err)
			result.refreshError = errors.Join(documentErr, err)
		}
		return result
	}, m.spinner.Tick)
}

func (m *Model) acceptCustomization(msg customizationResult) tea.Cmd {
	if m.form != customizationForm || !m.finishJob(msg.id) {
		return nil
	}
	if m.quitting {
		return tea.Quit
	}
	m.message = ""
	c := &m.profileDialogs.customization
	if msg.err != nil {
		if msg.operation == "load" || msg.operation == "reload" {
			if c.Page.Name == globalOverridePage {
				c.global = nil
			} else if c.Draft.Token != "" {
				// Returning from a saved override supersedes the entire parent
				// preview, including the edit token and any pending local diff.
				c.start(c.id, c.origin, profilepage.NewOverrideWorkspace(nil, "hub", customClose))
			}
			if msg.operation == "reload" {
				m.message = m.tr("profile_editor.saved")
				m.customizationRefreshFailure(errors.Join(msg.refreshError, msg.err))
				return nil
			}
		}
		c.incremental.addCount = 0
		c.incremental.pendingTemplate = nil
		c.incremental.outboundSelection = ""
		c.incremental.returnToVisual = false
		if !errors.Is(msg.err, context.Canceled) {
			m.failure = m.localizeError(msg.err)
		}
		return nil
	}
	if msg.committed {
		m.reconcileSave(msg.saveOutcome)
	}
	if c.Page.Name == globalOverridePage {
		// A failed document read must not leave the old toggle actionable.
		c.global = msg.global
	} else {
		c.OverrideSession = msg.session
		if msg.operation != "preview" {
			c.resetWorkspaceLocalDiff()
		}
	}
	if msg.operation != "preview" || !c.IncrementalPage() {
		c.inlineStale = true
	}
	if msg.operation == "preview" && !c.IncrementalPage() {
		c.Page.Focus = customList
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	if msg.operation == "save" && c.IncrementalPage() {
		m.finishIncrementalSave(msg)
	} else if msg.operation == "save" {
		if c.incremental.mode == incrementalYAMLMode {
			c.incremental.yamlOriginal = c.incremental.yaml.Value()
			c.incremental.yamlDirty = false
		}
		m.message = m.customizationSaveMessage(msg)
		m.messageInformational = true
	} else if msg.operation == "override" {
		c.refreshParent = true
		m.message = m.tr("customization.saved")
		m.messageInformational = true
	}
	if msg.refreshError != nil {
		if msg.operation == "reload" {
			m.message = m.tr("profile_editor.saved")
		}
		m.customizationRefreshFailure(msg.refreshError)
	}
	if msg.operation == "preview" && c.IncrementalPage() {
		if c.incremental.returnToVisual {
			c.incremental.returnToVisual = false
			return m.setIncrementalMode(incrementalFormMode)
		}
		return m.finishIncrementalAdd()
	}
	return nil
}

func (m *Model) customizationRefreshFailure(err error) {
	if c := &m.profileDialogs.customization; c.Page.Name == globalOverridePage {
		c.Page.Focus = customBack
	}
	m.failure = m.tr("feedback.refresh_failed", m.message)
	m.notification.details = m.locale.Error(err)
	m.notification.critical = diagnostic.RequiresAttention(err)
	m.notification.operation.standaloneFailure = true
	m.notification.operation.Key = savedProfileObservationKey
}

func (m *Model) updateCustomizationEdits(edits mihomo.ConfigEdits) tea.Cmd {
	c := &m.profileDialogs.customization
	draft := c.Draft
	draft.Edits = edits
	return m.previewCustomization(draft)
}

func (m *Model) previewCustomization(draft app.ProfileCustomization) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.Page.Name == "input" {
		c.text = textarea.Model{}
		c.BackToList()
	}
	session := c.OverrideSession
	return m.runCustomizationJob("preview", func(ctx context.Context) customizationResult {
		next, err := session.Preview(ctx, draft)
		return customizationResult{session: next, err: err}
	})
}

func (m *Model) saveCustomization() tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy || m.quitting {
		return nil
	}
	if c.IncrementalPage() && c.incremental.hasUnaddedInput() {
		m.failure = m.incrementalLabel("pending_add")
		if c.incremental.mode == incrementalYAMLMode {
			return m.focusIncremental(incrementalFormTab)
		}
		if field, _ := m.incrementalAdditionInput(); field != "" {
			return m.focusIncremental(field)
		}
		return nil
	}
	if !c.canSave() {
		return nil
	}
	draft := c.Draft
	if c.hasUnstagedYAML() {
		var err error
		draft, err = c.incrementalYAMLSubmission()
		if err != nil {
			m.failure = m.localizeError(err)
			return m.focusIncremental(incrementalYAMLText)
		}
	}
	if c.IncrementalPage() {
		m.focusIncremental(customSave)
	}
	session := c.OverrideSession
	return m.runCustomizationJob("save", func(ctx context.Context) customizationResult {
		next, err := session.Save(ctx, draft)
		return customizationResult{session: next, err: err}
	})
}

func (c *customizationEditor) canSave() bool {
	return c.CanSave(c.hasUnstagedYAML())
}

func (m *Model) finishIncrementalSave(result customizationResult) {
	label := "customization.editor.saved"
	if result.session.Draft.Reloaded && result.session.Draft.Applied && !result.session.Draft.Pending {
		label = "customization.editor.saved_applied"
	}
	c := &m.profileDialogs.customization
	if c.FinishEditor(true) {
		c.incremental = incrementalEditor{}
		if result.refreshError == nil {
			m.publishWorkspaceSaveNotice(m.tr(label))
			return
		}
	} else {
		m.closeCustomization()
		// Publish only this terminal result; progress and failures belong to the editor.
		m.notification.operation.Dialog = false
		m.notification.operation.Context = ""
	}
	m.message = m.tr(label)
}

func (m *Model) customizationSaveMessage(result customizationResult) string {
	draft, snapshot := result.session.Draft, result.snapshot
	if !draft.Applied {
		return m.tr("customization.saved_inactive")
	}
	if snapshot != nil && !draft.Pending && snapshot.Applied == draft.ProfileID && snapshot.ServiceError == "" {
		switch {
		case snapshot.Service.Active && snapshot.APIError == "":
			return m.tr("customization.saved_applied")
		case snapshot.Service.State == "inactive" || snapshot.Service.State == "failed":
			return m.tr("customization.saved_for_start")
		}
	}
	return m.tr("customization.saved")
}

func (m *Model) closeCustomization() {
	m.profileDialogs.customization.resetWorkspaceLocalDiff()
	c := m.profileDialogs.customization
	m.profileDialogs.customization = customizationEditor{}
	m.form, m.name, m.failure, m.message = "", "", "", ""
	if c.origin == profileGlobalOverrideAction {
		m.focus = c.origin
	} else {
		m.focusProfileByID(c.id)
	}
}

func (m *Model) customizationBack() tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy {
		if m.job == "profile.customization.preview" || c.IncrementalPage() && m.job == "profile.customization.save" {
			return nil
		}
		m.cancelTask(false)
		return nil
	}
	if c.IncrementalPage() {
		if c.incremental.picking {
			_, cmd := m.incrementalClick(incrementalMemberDone)
			return cmd
		}
		if c.incrementalChanged() {
			c.Confirmation = "discard"
			c.Open("confirm", customBack)
		} else {
			m.closeIncrementalEditor()
		}
		return nil
	}
	if c.Page.Name == "input" {
		c.text = textarea.Model{}
	}
	if c.Depth() != 0 {
		leavingGlobal := c.Page.Name == globalOverridePage
		c.Back()
		m.failure = ""
		if leavingGlobal {
			refresh := c.refreshParent
			if doc := c.global; doc != nil {
				refresh = refresh || doc.OverrideEnabled != c.Draft.GlobalOverrideEnabled || !bytes.Equal(doc.Bytes, c.Draft.GlobalOverride)
			}
			c.global, c.refreshParent = nil, false
			if parent := c.parentInline; parent != nil {
				c.inlineKey, c.inline, c.inlineLimited = parent.key, parent.viewer, parent.limited
				// The aggregate diff can finish while the manager is open.
				// Repaint from that result while keeping the old scroll offsets.
				c.inlineStale = true
				c.parentInline = nil
			}
			if refresh {
				return m.reloadCustomization()
			}
		}
		return nil
	}
	m.requestCustomizationClose()
	return nil
}

func (m *Model) requestCustomizationClose() {
	c := &m.profileDialogs.customization
	if c.Dirty {
		c.Confirmation = "discard"
		c.Open("confirm", customBack)
		return
	}
	m.closeCustomization()
}

func (c *customizationEditor) editableOverrideID() (string, bool) {
	switch c.Page.Name {
	case "profile":
		return c.id, true
	case globalOverridePage:
		return "", c.global != nil
	default:
		return "", false
	}
}

func (m *Model) changeGlobalCustomizationOverride(remove bool) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.Dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	if remove {
		c.Back()
	}
	if c.Page.Name != globalOverridePage || c.global == nil || len(c.global.Bytes) == 0 {
		return nil
	}
	if remove {
		c.Page.Focus = customOverrideEdit
	}
	backend, documents, global := m.backend.(customizationBackend), m.backend, *c.global
	return m.runCustomizationJob("override", func(ctx context.Context) customizationResult {
		var err error
		if remove {
			err = documents.SaveProfileDocument(ctx, global, nil)
		} else {
			err = backend.SetProfileOverrideEnabled(ctx, "", !global.OverrideEnabled)
		}
		return customizationResult{err: err}
	})
}

func (m *Model) editCustomizationOverride() tea.Cmd {
	c := &m.profileDialogs.customization
	id, editable := c.editableOverrideID()
	if !editable {
		return nil
	}
	if c.Dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	c.Page.Focus = customOverrideEdit
	c.returnFromDoc = true
	return m.readProfileEditor(id, app.ProfileOverrides, true)
}

func (m *Model) openCustomizationPreview(title string, source []byte) tea.Cmd {
	c := &m.profileDialogs.customization
	c.viewerTitle = m.tr("customization." + title)
	zoom := c.AggregatePreview(m.customizationWide()) || c.IncrementalPreview()
	x, y := c.inline.view.XOffset(), c.inline.view.YOffset()
	m.form = "runtime-config"
	m.message = m.tr("profiles.runtime_loading")
	m.profileDialogs.runtimeConfig = runtimeConfigViewer{view: viewport.New(), expanded: zoom}
	m.profileDialogs.runtimeConfig.view.SetContent(m.message)
	ctx := m.newJob("profile.customization.document")
	request := m.id
	sourceConfig, effective, _, _ := m.workspaceDiffInputs()
	if title == "diff" && !c.fullDiff {
		c.viewerTitle = m.tr("customization.workspace.diff_local_title")
	}
	empty, ruleLimitNotice := m.tr("customization.no_diff"), m.tr("customization.rule_diff_limit")
	return func() tea.Msg {
		var view runtimeConfigViewer
		if title == "diff" {
			diff := compareCustomization(sourceConfig, effective)
			compact, replacements := diff.compact(empty, ruleLimitNotice)
			if err := ctx.Err(); err != nil {
				return runtimeConfigLoadedMsg{request: request, err: err}
			}
			view = newCompactRuntimeDiffViewer(strings.TrimSuffix(cleanMultiline(compact), "\n"), replacements)
			raw := strings.TrimSuffix(cleanMultiline(diff.raw(empty, ruleLimitNotice)), "\n")
			rawLines := strings.Split(raw, "\n")
			view.diff = &runtimeDiffModes{
				alternate: runtimeConfigDocument{lines: rawLines, styled: styleCustomizationDiff(rawLines)},
				focus:     runtimeCloseID,
			}
		} else {
			view = newRuntimeConfigViewer(strings.TrimSuffix(cleanMultiline(string(source)), "\n"))
		}
		if zoom {
			view.expanded = true
			view.view.SetXOffset(x)
			view.view.SetYOffset(y)
		}
		return runtimeConfigLoadedMsg{request, view, ctx.Err()}
	}
}

func (m *Model) customizationBackFromPreview() bool {
	c := &m.profileDialogs.customization
	if c.viewerTitle == "" {
		return false
	}
	c.viewerTitle = ""
	m.form = customizationForm
	return true
}

func (m *Model) customizationBackFromDocument() bool {
	c := &m.profileDialogs.customization
	if !c.returnFromDoc {
		return false
	}
	c.returnFromDoc = false
	m.form, m.name = customizationForm, c.id
	return true
}

func (m *Model) reloadCustomization() tea.Cmd {
	return m.runCustomizationJob("load", m.customizationReader())
}

func (m *Model) refreshCustomizationDocument(snapshotErr error) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.Page.Name == globalOverridePage {
		c.refreshParent = true
	}
	// The document editor has already committed and reconciled its snapshot.
	// Refresh the preview without losing the receipt if either read failed.
	read := m.customizationReader()
	return m.runCustomizationJob("reload", func(ctx context.Context) customizationResult {
		result := read(ctx)
		result.refreshError = snapshotErr
		return result
	})
}

func (m *Model) customizationReader() func(context.Context) customizationResult {
	c := &m.profileDialogs.customization
	id, global, backend, session := c.id, c.Page.Name == globalOverridePage, m.backend, c.OverrideSession
	return func(ctx context.Context) customizationResult {
		if global {
			doc, err := backend.GetProfileDocument(ctx, "", app.ProfileOverrides)
			return customizationResult{global: &doc, err: err}
		}
		next, err := session.Load(ctx, id)
		return customizationResult{session: next, err: err}
	}
}

func customizationAction(i int) string { return fmt.Sprintf("customization.row.%d", i) }
