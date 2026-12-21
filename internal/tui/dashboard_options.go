package tui

import (
	"cmp"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
)

func (m *Model) dashboardOptions() dashboardOptions {
	// The page frame draws notifications only while it is the top surface.
	// Above a dialog, renderDialogNotifications places the same entries.
	var items []notice.Item
	if !m.dialogLayerOpen() {
		items = m.layerNotifications()
	}
	o := dashboardOptions{settingsTab: m.settings.Tab, Locale: m.locale, Width: m.width, Height: m.height, Page: m.page, Busy: m.busy, PlainButtons: m.lowColor(), Dim: m.dashboardDimmed(), SidebarOpen: m.sidebarOpen, HideKeyHints: m.keyHints.hidden, Notifications: items, Spinner: m.spinner.View(), LogoFrame: m.logoFrame, LogoIntroFrame: m.logoIntro.frame, InlineInstall: m.page == "overview" && m.inlineInstallVisible()}
	m.configureInstallScreen(&o)
	o.heldNotice = m.heldNotification()
	o.NotificationStyle = m.notificationStyle()
	o.CapsuleSwitches = m.switchGlyphs.capsule()
	o.PlainSwitches = m.plainSwitch()
	if len(m.switchMotion.slides) > 0 || m.switchGraphics.available() {
		o.switchMotion = &m.switchMotion
	}
	o.Snapshot = m.snapshot
	if m.page == "profiles" {
		o.StateUnavailable = !m.snapshotReady || m.snapshotStale
	}
	o.KeyHintsPending = m.keyHints.pending
	o.ShowKeyHintsPending = m.keyHints.showPending
	if m.busy {
		o.PendingOperation = m.notification.operation.Key
	}
	o.Now = time.Now()
	if m.settings.Number.ID != "" {
		o.coreNumber = &m.settings.Number
	}
	o.SelectedGroup = cmp.Or(m.overview.Group, m.proxies.ActiveGroup)
	o.LanguagePreference = m.savedLanguage
	o.Theme, o.EffectiveTheme = m.theme, m.effectiveTheme()
	o.Icons = m.icons()
	o.StartPage = m.startPage
	o.EditorCommand = m.editorPreference
	o.EffectiveEditorCommand = m.effectiveEditorCommand()
	o.DownloadMethod = m.downloads.Saved.Method
	o.TrafficHistory, o.TrafficNow = m.runtime.history.Points(), o.Now
	o.overview = m.overview
	if m.page == "overview" && m.overview.ProbesPending() {
		o.probeSpinnerFrame = m.probeSpinner.View()
	}
	o.Monochrome = m.monochrome()
	if m.menu.IsOpen() && m.menu.HasSelect() {
		o.OpenSelect = m.menu.Anchor().ID
	}
	if strings.HasPrefix(o.PendingOperation, "service.") {
		o.CoreAction = strings.TrimPrefix(o.PendingOperation, "service.")
	} else if m.job == "install" && m.wizard.Inline && (m.wizard.Plan.Operation == "install" || !m.snapshot.Installed) {
		o.CoreAction = "install"
		if m.wizard.ReadingStatus() {
			o.StateUnavailable = true
		} else if m.wizard.Installed() {
			o.CoreAction = "finish-install"
		} else if m.wizard.Downloading() && !m.wizard.Cancelling {
			o.CoreAction = "download-core"
		}
	}
	if m.page == "rules" || m.page == "logs" {
		g := dashboardGeometry(o)
		rows := m.filterToolbarRows(g.Width)
		if g.Height >= rows+2 {
			o.BodyTopRows = rows
		}
	}
	if m.page == "proxies" {
		frame := m.proxyFrameFor(o)
		o.BodyRange, o.BodyTopRows = frame.ShowRange(), frame.FixedRows()
	}
	if m.page == "connections" {
		g := dashboardGeometry(o)
		rows := m.connectionView().ToolbarRows(g.Width)
		if g.Height >= rows+2 {
			o.BodyTopRows = rows
		}
	}
	if m.scene.waking {
		g := dashboardGeometry(o)
		if g.Width >= 46 && g.Height >= 15 {
			o.firstStartRows = min(12, g.Height-10)
		}
	}
	return o
}
