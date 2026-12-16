package tui

import (
	"context"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type profileDialogs struct {
	editor            profileEditorState
	customization     customizationEditor
	fields            profileCreateState
	runtimeConfig     runtimeConfigViewer
	expiryAt          int64
	cancelExpiry      context.CancelFunc
	menuProfile       string
	textareaSelection string
	yamlPaste         yamlPasteRequest
	urlPastePending   bool
	deleteFocus       string
	deleteCurrent     bool
	deleteReplacement string
}

// Update receives a Model by value. Keep the large Bubbles models off the
// idle path, but give each active form its own editor state for the next frame.
func (p *profileDialogs) detachEditors() {
	if inputs := p.fields.profileInputs; inputs != nil {
		next := *inputs
		p.fields.profileInputs = &next
	}
	if widgets := p.customization.customizationWidgets; widgets != nil {
		next := *widgets
		p.customization.customizationWidgets = &next
	}
}

func (m *Model) profilesNeedCore() bool {
	return m.snapshotReady && !m.snapshotStale && !m.snapshot.Installed
}

func (m *Model) profileInstallFocus() string {
	if m.installPlatformUnavailable() {
		return "content"
	}
	return "profiles.install"
}

func profileDownloadControl(id string) bool {
	switch id {
	case "profiles.url", "profiles.url.clear", "profiles.url.paste", "profiles.add", "profiles.create", "profiles.update-all":
		return true
	}
	return strings.HasPrefix(id, "profiles.validate.") || strings.HasPrefix(id, "profiles.refresh.") || strings.HasPrefix(id, "profiles.update.")
}

type profileExpiredMsg struct{}

// Wake the idle overview or subscription grid when a displayed subscription expires.
func (m *Model) syncProfileExpiry(msg tea.Msg, previousPage string) tea.Cmd {
	if m.page == previousPage && !m.quitting {
		switch msg.(type) {
		case resultMsg, coreStatusMsg, profileExpiredMsg:
		default:
			return nil
		}
	}
	var next int64
	if !m.quitting && (m.page == "profiles" || m.page == "overview") {
		now := time.Now().Unix()
		for _, info := range m.snapshot.ProfileDetails {
			if m.page == "overview" && info.ID != m.snapshot.Applied {
				continue
			}
			q := info.Quota
			if q != nil && q.ExpiresAt > now && (next == 0 || q.ExpiresAt < next) {
				next = q.ExpiresAt
			}
		}
	}
	if next == m.profileDialogs.expiryAt {
		return nil
	}
	if m.profileDialogs.cancelExpiry != nil {
		m.profileDialogs.cancelExpiry()
		m.profileDialogs.cancelExpiry = nil
	}
	m.profileDialogs.expiryAt = next
	if next == 0 {
		return nil
	}
	ctx, cancel := context.WithDeadline(m.ctx, time.Unix(next, 0))
	m.profileDialogs.cancelExpiry = cancel
	return func() tea.Msg {
		<-ctx.Done()
		if ctx.Err() == context.DeadlineExceeded {
			return profileExpiredMsg{}
		}
		return nil
	}
}

func (m *Model) profileURLKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.page != "profiles" || m.focus != "profiles.url" || m.form != "" || m.sidebarOpen || m.busy || m.quitting {
		return false, nil
	}
	switch k.String() {
	case "esc", "tab", "shift+tab":
		// Leaving the editor must work even while the field is offscreen.
	default:
		if !m.inputVisible("profiles.url") {
			return true, m.focusProfileURL()
		}
	}
	action, handled := m.profilesUI.InputKey(k)
	if action.Focus != "" {
		m.focus = action.Focus
	}
	if action.Import {
		return true, m.beginProfileURLImport()
	}
	return handled, action.Command
}

func (m *Model) focusProfileURL() tea.Cmd {
	m.focusBodyControl("profiles.url")
	m.profilesUI.Editing = true
	return m.profilesUI.URL.Focus()
}

func (m *Model) profilePasteActive() bool {
	_, id, active := m.activeInputField()
	return active && id == "profiles.url" && m.inputVisible(id)
}

func (m *Model) finishProfilePaste(content string) tea.Cmd {
	return m.profilesUI.FinishPaste(content, m.profilePasteActive())
}

func (m *Model) beginProfileURLImport() tea.Cmd {
	if m.profilesNeedCore() {
		m.focus = m.profileInstallFocus()
		return nil
	}
	m.profilesUI.PasteDeadline = time.Time{}
	m.profilesUI.PasteUnavailable = false
	source := m.profilesUI.Source()
	if source == "" {
		return nil
	}
	source, err := normalizeProfileSource(source)
	if err != nil {
		m.profilesUI.URLError, m.profilesUI.URLErrorValue = m.localizeError(err), m.profilesUI.URL.Value()
		m.focus, m.profilesUI.Editing = "profiles.url", true
		return m.profilesUI.URL.Focus()
	}
	m.profilesUI.ClearValidation()
	m.profilesUI.Blur()
	m.profilesUI.Importing = true
	m.focus = "profiles.add"
	return m.beginProfileImport(app.ProfileDraft{Address: source}, "profile.add")
}

func normalizeProfileSource(source string) (string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", diagnostic.New("profiles.source_required", "Subscription source is required")
	}
	if profile.IsRemoteSource(source) {
		u, err := url.ParseRequestURI(source)
		if err != nil || u.Hostname() == "" {
			return "", diagnostic.New("diagnostic.source.invalidURL", "invalid subscription URL")
		}
		return source, nil
	}
	// Check ambiguous input before filepath.Abs turns it into a plausible path.
	first, _, _ := strings.Cut(source, "/")
	if !filepath.IsAbs(source) && (strings.Contains(first, ":") || strings.Trim(source, "0123456789") == "") {
		return "", diagnostic.New("profiles.source_invalid", "Enter an HTTP(S) URL or prefix the local path with ./")
	}
	return resolveLocalPath(source)
}

func (m *Model) reconcileProfileValidation() {
	if m.page != "profiles" || m.profilesUI.URL.Value() != m.profilesUI.URLErrorValue {
		m.profilesUI.ClearValidation()
	}
}

// Detail actions follow a profile's identity when another interface changes the
// library order. A stale numeric focus must never apply a different profile.
func (m *Model) reconcileProfiles() {
	m.reconcileProfileValidation()
	if m.page == "profiles" && m.form == "" {
		if m.focus == profilepage.CancelImportID && !m.importingProfile() {
			m.focus = "profiles.url.paste"
		}
		if m.profilesNeedCore() && profileDownloadControl(m.focus) {
			m.focus, m.profilesUI.Editing = m.profileInstallFocus(), false
			m.profilesUI.URL.Blur()
		} else if !m.profilesNeedCore() && m.focus == "profiles.install" {
			m.enterContent()
		}
	}
	if m.profileSourceReadOnly(m.profileDialogs.fields.field) {
		m.profileCreateSetField(profileCreateName)
	}
	if m.profilesUI.Source() == "" {
		if m.page == "profiles" && m.focus == "profiles.add" && !m.importingProfile() {
			m.focus = "profiles.create"
		}
	}
	if !m.profilesUI.PasteDeadline.IsZero() && !m.profilePasteActive() {
		m.profilesUI.PasteDeadline = time.Time{}
	}
	if m.page != "profiles" {
		m.profilesUI.PasteUnavailable = false
	}
	if m.form == "profile-settings" && !slices.Contains(profileview.IDs(m.snapshot.Profiles), m.name) {
		m.closeProfileCreate()
	}
}

// Mouse clicks switch installed configurations. Enter opens settings.
func (m *Model) profileCardClick(id string) (bool, tea.Cmd) {
	if m.page != "profiles" || !strings.HasPrefix(id, "profile.") {
		return false, nil
	}
	profiles := profileview.IDs(m.snapshot.Profiles)
	index, card := profilepage.ActionIndex(id, "profile.", len(profiles))
	if !card {
		return false, nil
	}
	if m.busy || m.quitting {
		return true, nil
	}
	m.profilesUI.Blur()
	name := profiles[index]
	if !m.snapshot.Installed {
		return true, m.openProfileSettings(name)
	}
	if name == m.snapshot.Applied {
		return true, nil
	}
	return true, m.applyProfile(name)
}

// profileAction routes interface actions into shared app use cases. It does
// not recreate schema or active-profile validation.
func (m *Model) profileAction(id string) (bool, tea.Cmd) {
	if id == "page.refresh" {
		if m.page == "profiles" && !m.busy && !m.quitting {
			return true, m.refresh()
		}
		return true, nil
	}
	if !strings.HasPrefix(id, "profile.") && !strings.HasPrefix(id, "profiles.") {
		return false, nil
	}
	profiles := profileview.IDs(m.snapshot.Profiles)
	index, card := profilepage.ActionIndex(id, "profile.", len(profiles))
	if !card && !strings.HasPrefix(id, "profiles.") && !strings.HasPrefix(id, "profile.delete.") {
		return false, nil
	}
	if id == "profiles.install" {
		if m.page == "profiles" && m.profilesNeedCore() && !m.quitting {
			m.navigate("overview")
		}
		return true, nil
	}
	if id == profilepage.CancelImportID {
		if m.importingProfile() && !m.quitting {
			m.cancelTask(false)
		}
		return true, nil
	}
	if m.busy || m.quitting {
		return true, nil
	}
	if m.profilesNeedCore() && profileDownloadControl(id) {
		m.focus = m.profileInstallFocus()
		return true, nil
	}
	if profileID, ok := strings.CutPrefix(id, profilepage.DiagnosticsPrefix); ok {
		if m.page != "profiles" || m.form != "" || !slices.Contains(profiles, profileID) {
			return true, nil
		}
		info := profileview.Info(&m.snapshot, profileID)
		if _, visible := profileview.CardStatus(info, &m.snapshot, m.locale); !visible || m.checkingProfile(profileID) {
			return true, nil
		}
		return true, m.openProfileDiagnostics(profileID)
	}

	if index, ok := profilepage.ActionIndex(id, "profiles.menu.", len(profiles)); ok {
		m.openProfileMenuForCard(index)
		return true, nil
	}
	// Wrapped toolbar buttons can still be visible after the source scrolls away.
	if id == "profiles.url" || (id == "profiles.add" || id == "profiles.url.paste") && !m.inputVisible("profiles.url") {
		return true, m.focusProfileURL()
	}
	if id == "profiles.url.paste" && m.page == "profiles" {
		m.focus = "profiles.url"
		if m.profileDialogs.yamlPaste.outstanding() || (m.profileDialogs.urlPastePending && m.profilesUI.PasteDeadline.IsZero()) {
			m.profilesUI.Editing, m.profilesUI.PasteUnavailable = true, true
			return true, m.profilesUI.URL.Focus()
		}
		m.profileDialogs.urlPastePending = true
		return true, m.profilesUI.RequestPaste()
	}
	if id == "profiles.add" {
		return true, m.beginProfileURLImport()
	}
	m.profilesUI.Blur()
	if card {
		return true, m.openProfileSettings(profiles[index])
	}
	switch id {
	case "profiles.create":
		return true, m.openProfileCreate()
	case profileGlobalOverrideAction:
		if m.page == "profiles" && m.snapshotReady {
			return true, m.openGlobalOverride()
		}
		return true, nil
	case "profiles.runtime":
		if m.page == "profiles" && m.snapshot.ConfigReady {
			return true, m.openRuntimeConfig()
		}
		return true, nil
	case "profiles.update-all":
		if len(profiles) == 0 {
			return true, nil
		}
		label := m.tr("profiles.updating_all")
		backend, locale := m.backend, m.locale
		return true, m.beginAction(label, func(ctx context.Context) resultMsg {
			summary, err := backend.RefreshAllProfiles(ctx)
			result := resultMsg{err: err, standaloneFailure: summary.Failed > 0}
			switch {
			case summary.Failed > 0 && summary.Updated == 0:
				result.success = locale.T("feedback.refresh_all_failed", summary.Failed)
			case summary.Failed > 0:
				result.success = locale.T("feedback.refresh_partial", summary.Updated, summary.Failed)
			case err == nil || summary.Updated > 0:
				result.success = locale.T("feedback.refreshed_all", summary.Updated)
			}
			if summary.RetriedThroughMihomo > 0 {
				result.success += " · " + locale.T("feedback.refreshed_through_mihomo_count", summary.RetriedThroughMihomo)
			}
			return result
		}, notificationOperation{Key: "profile.refresh-all", Context: m.tr("header.updateAll")})

	}
	for _, action := range []struct{ prefix, operation string }{
		{"profiles.validate.", "validate"}, {"profiles.apply.", "apply"}, {"profiles.refresh.", "refresh"}, {"profiles.update.", "refresh"},
		{"profiles.delete.", "delete"}, {"profile.delete.", "delete"},
	} {
		i, ok := profilepage.ActionIndex(id, action.prefix, len(profiles))
		if !ok {
			continue
		}
		name := profiles[i]
		switch action.operation {
		case "validate":
			return true, m.beginProfileValidation(name)
		case "apply":
			return true, m.applyProfile(name)
		case "refresh":
			return true, m.refreshProfile(name)
		case "delete":
			m.openProfileDelete(name)
			return true, nil
		}
	}
	return true, nil
}

func (m *Model) refreshProfile(name string) tea.Cmd {
	locale, label, backend := m.locale, m.profileDisplayName(name), m.backend
	return m.beginResult(m.tr("profiles.updating"), func(ctx context.Context) (string, error) {
		result, err := backend.RefreshProfile(ctx, name)
		if err != nil {
			return "", err
		}
		if result.RetriedThroughMihomo {
			return locale.T("feedback.refreshed_through_mihomo", label), nil
		}
		return locale.T("feedback.refreshed", label), nil
	}, m.profileNotification("refresh", m.tr("profiles.update"), name))
}

func (m *Model) canUseDefaultFrom(name string) bool {
	return m.snapshotReady && m.snapshot.Installed && name != "" && name != "default" && name == m.snapshot.Applied
}

func (m *Model) applyProfile(name string) tea.Cmd {
	label := m.tr("profiles.applying")
	return m.begin(label, m.tr("feedback.selected", m.profileDisplayName(name)), func(ctx context.Context) error { return m.backend.Apply(ctx, name) },
		m.profileNotification("apply", m.tr("profiles.use"), name))
}

func (m *Model) profileNotification(operation, label, name string) notificationOperation {
	return notificationOperation{
		Key:     notificationKey("profile."+operation, name),
		Context: label + " · " + m.profileDisplayName(name),
	}
}

func (m *Model) closeProfileForm() {
	m.form, m.name = "", ""
	m.profileDialogs.deleteFocus, m.profileDialogs.deleteReplacement, m.profileDialogs.deleteCurrent = "", "", false
	m.input.Reset()
	m.input.Blur()
}

func (m *Model) profileDeleteSetFocus(id string) tea.Cmd {
	m.profileDialogs.deleteFocus = id
	m.input.Blur()
	return nil
}

func (m *Model) renderProfileForm(base string) (string, []layout.Region) {
	if m.form == "runtime-config" {
		return m.renderRuntimeConfig(base)
	}
	if m.form == "editor-preference" || m.form == clientPreferenceForm {
		return m.renderPreferenceForm(base)
	}
	if m.form == "profile-document" {
		return m.renderProfileEditor(base)
	}
	if m.form == customizationForm {
		return m.renderCustomization(base)
	}
	if m.profileFieldsForm() {
		return m.renderProfileFieldsForm(base)
	}
	if m.form == "profile-delete" {
		return m.renderProfileDeleteForm(base)
	}
	return m.renderSourceForm(base)
}

func (m *Model) renderSourceForm(base string) (string, []layout.Region) {
	width := min(profilepage.InputMaxWidth+2*components.DialogPadding, m.width)
	if width < 24 || m.modalHeight() < 6 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*components.DialogPadding
	field := m.newModalTextField(formInputID, &m.input, m.tr("profiles.source_label"), m.tr("profiles.source_rule"), m.tr("profiles.source_help"), inner)
	footer := m.textFormFooter(inner)
	room := m.modalHeight() - 4 - len(footer.Lines)
	// Keep a row for feedback even when only the title and input fit.
	if room < 2 {
		field.label, field.below = layout.Block{}, ""
	}
	notice := strings.Split(layout.Wrap(m.tr("profiles.source_hint"), inner), "\n")
	if len(notice)+len(field.label.Lines) < room {
		var heading layout.Block
		for _, line := range notice {
			heading.Lines = append(heading.Lines, theme.Render(line, theme.Muted, modalBackground, false))
		}
		heading.Append(field.label)
		field.label = heading
	}
	form := modalTextForm{
		title:  modalFormTitle(m.tr("profiles.add_subscription"), inner),
		footer: footer, fields: []modalTextField{field},
		invalid: formInputID, message: m.failure, messageColor: theme.Error,
	}
	if m.input.Focused() {
		form.paths = &m.paths
	}
	return m.renderTextForm(base, width, form)
}

func (m *Model) openForm() tea.Cmd {
	if m.profilesNeedCore() {
		m.navigate("profiles")
		m.focus = m.profileInstallFocus()
		return nil
	}
	m.form = "source"
	m.name = ""
	m.input.Reset()
	m.paths.reset()
	m.input.EchoMode = textinput.EchoNormal
	m.input.Placeholder = m.tr("model.source_placeholder")
	return m.focusFormInput(formInputID)
}
