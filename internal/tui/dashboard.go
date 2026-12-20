package tui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
	proxies "github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	sidebarWidth     = 20
	sidebarMinWidth  = 115
	sidebarMinHeight = 9
)

func sidebarVisible(width, height int) bool {
	return width >= sidebarMinWidth && height >= sidebarMinHeight
}

type dashboardOptions struct {
	coreNumber           *settingspage.NumberEditor
	settingsTab          settingspage.Tab
	switchMotion         *switchMotion
	settingsPointerFocus bool
	pointerFocus         components.PointerFocus

	Locale                          i18n.Localizer
	LanguagePreference              string
	Icons                           components.Icons
	Theme, EffectiveTheme           string
	StartPage                       string
	EditorCommand                   string
	EffectiveEditorCommand          string
	DownloadMethod                  string
	MessageTransient                bool
	MessageInformational            bool
	Width, Height                   int
	Page                            string
	SelectedGroup                   string
	Snapshot                        app.Snapshot
	Focus                           string
	OpenSelect                      string
	Hover                           string
	Scroll                          int
	Dim                             bool
	Message, Failure                string
	heldNotice                      *notificationOverlay
	Notifications                   []Notification
	NotificationStyle               components.NotificationStyle
	Spinner                         string
	Help                            string
	Hints                           shortcuts.Hints
	installLanguageName             string
	EditingInput                    bool
	OverlayOwnsKeys                 bool
	tooltips                        *tooltipState
	HideKeyHints                    bool
	KeyHintsPending                 bool
	ShowKeyHintsPending             bool
	SidebarOpen                     bool
	Sidebar                         *sidebarState
	LogoFrame                       int
	LogoIntroFrame                  int
	Busy                            bool
	PendingOperation                string
	CoreAction                      string
	Now                             time.Time
	PlainButtons                    bool
	PlainSwitches                   bool
	CapsuleSwitches                 bool
	Monochrome                      bool
	StateUnavailable                bool
	initialSnapshot                 components.EmptyStateOptions
	Header                          pageHeader
	Runtime                         app.RuntimeSnapshot
	RuntimeReceived, RuntimePending bool
	TrafficHistory                  []traffic.Point
	TrafficNow                      time.Time
	overview                        overview.Model
	probeSpinnerFrame               string
	// Body and its targets are relative to the first content row beneath the
	// page header. They are used by the Proxies, Profiles, Connections, Rules and Logs pages.
	Body            string
	BodyTargets     []layout.Region
	BodyRange       bool
	installOnly     bool
	InlineInstall   bool
	firstStartRows  int
	firstStartLines []string
	// BodyTop stays above the scrolling body; its rows share the body width.
	BodyTopRows int
	BodyTop     layout.Block
	// A windowed body supplies only these logical rows, while targets retain
	// their positions in the complete body for clipping and keyboard navigation.
	BodyStart, BodyTotal int
	BodyPinned           layout.Block // Overlays the first rows of the scrolling viewport.
	ProxyRangeLabel      string
	installClock         inlineInstallClock
}

type dashboardLayout struct {
	x, width, y, height   int
	headerX, headerWidth  int
	headerY, headerHeight int
	contentY              int // Top of the content area before any fixed toolbars.
	sidebar               bool
}

func dashboardGeometry(o dashboardOptions) dashboardLayout {
	if o.installOnly {
		// Expanded transfers still need a row for the pinned elapsed time.
		top := o.BodyTopRows
		return dashboardLayout{width: o.Width, y: top, height: dashboardContentBottom(o) - top}
	}
	sidebar := sidebarVisible(o.Width, o.Height)
	width := max(1, o.Width-4)
	left := 2
	if sidebar {
		left = sidebarWidth + 2
		width = max(1, o.Width-left-3)
	}
	headerX, headerWidth := left, width
	if o.Page == "" || o.Page == "overview" {
		left = (o.Width - width) / 2
		if sidebar {
			left = sidebarWidth + (o.Width-sidebarWidth-width)/2
		}
		if !sidebar && o.InlineInstall && o.Width < 38 {
			// The compact setup notice needs the full row at very small sizes.
			width, left = o.Width, 0
		}
	}
	headerY, headerHeight := 0, 1
	if o.Height >= 24 {
		headerY, headerHeight = 1, 3
	}
	hasHeaderActions := o.Page != "" && o.Page != "overview" && o.Page != "settings"
	if o.Page == "profiles" {
		hasHeaderActions = len(o.Header.actions) != 0 || o.Snapshot.ConfigReady || profileview.HasSaved(o.Snapshot.Profiles) && (o.Snapshot.Installed || o.StateUnavailable)
	}
	narrowHeader := o.Width < 70 || o.Page == "proxies" && o.Width < sidebarMinWidth
	if o.Height < 24 && hasHeaderActions && narrowHeader {
		headerHeight++
	}
	contentY := headerHeight + o.firstStartRows
	if o.Height < 24 {
		// Short headers have no lower padding, so retain one separating row.
		contentY++
	}
	bodyY := contentY + o.BodyTopRows
	height := max(0, dashboardContentBottom(o)-bodyY)
	if o.BodyRange && height > 1 {
		height--
	}
	return dashboardLayout{
		x: left, width: width, y: bodyY, height: height,
		headerX: headerX, headerWidth: headerWidth, headerY: headerY, headerHeight: headerHeight,
		contentY: contentY, sidebar: sidebar,
	}
}
func dashboardBodyWidth(o dashboardOptions) int { return dashboardGeometry(o).width }

func dashboardContentBottom(o dashboardOptions) int {
	return contentBottom(o.Height, o.HideKeyHints)
}

func contentBottom(height int, hideKeyHints bool) int {
	if hideKeyHints {
		return height
	}
	return height - 1
}

type dashboardHeading struct {
	titleX, menuX int
	title, menu   string
}

// If a separate Menu button would truncate the page name, use the page name
// as the menu button and leave the remaining cells for the core status.
func dashboardHeaderTitle(o dashboardOptions, g dashboardLayout, page string) dashboardHeading {
	if g.sidebar {
		return dashboardHeading{titleX: g.headerX, title: page}
	}
	options := dashboardButtonOptions("menu", o, false, theme.Background)
	titleX := max(12, g.headerX)
	if o.Width >= 50 {
		if !o.SidebarOpen {
			page = logoText(theme.Background, o.Dim) + " " + page
		}
	} else {
		statusWidth := 0
		if !o.Header.coreStatusInBody {
			_, compact, _ := headerCoreState(o)
			statusWidth = ansi.StringWidth(compact) + 1
		}
		right := g.headerX + g.headerWidth
		if titleX+ansi.StringWidth(page)+statusWidth > right {
			options.Compact = true
			arrow := " " + o.Icons.SelectGlyph(components.SelectIcon(o.SidebarOpen))
			// The button's own focus gutter supplies the left inset.
			room := right - statusWidth - ansi.StringWidth(components.Button(arrow, options))
			label := layout.Crop(pageTitle(o.Page, o.Locale), room)
			menu := components.Button(label+arrow, options)
			return dashboardHeading{menu: menu, titleX: ansi.StringWidth(menu) + 1}
		}
	}
	return dashboardHeading{titleX: titleX, title: page, menuX: 1, menu: components.ButtonWithin(titleX-2, o.Locale.T("dashboard.menu"), options)}
}

func drawDashboardHeader(o dashboardOptions, g dashboardLayout, pageText string, put func(int, int, string), add func(layout.Region)) []layout.Region {
	heading := dashboardHeaderTitle(o, g, pageText)
	titleX, titleText := heading.titleX, heading.title
	if heading.menu != "" {
		put(heading.menuX, g.headerY, heading.menu)
		add(layout.Region{ID: "menu", X: heading.menuX, Y: g.headerY, W: ansi.StringWidth(heading.menu), H: 1})
	}
	header, headerX, headerY, headerTargets := renderPageHeader(o, g, titleX, ansi.StringWidth(titleText))
	titleRight := g.headerX + g.headerWidth
	if headerY == g.headerY && header != "" {
		titleRight = min(titleRight, headerX-1)
	}
	titleAction := renderPageTitleAction(o)
	actionWidth := ansi.StringWidth(titleAction)
	titleWidth := max(0, titleRight-titleX)
	if actionWidth+2 >= titleWidth {
		titleAction = ""
	}
	if titleAction != "" {
		titleWidth -= actionWidth + 2
	}
	title := dashboardTitle(o, titleText, pageText, titleWidth)
	put(titleX, g.headerY, title)
	if titleAction != "" {
		x := titleX + ansi.StringWidth(title) + 2
		put(x, g.headerY, titleAction)
		if o.Header.titleAction.enabled && !o.Busy {
			add(layout.Region{ID: o.Header.titleAction.id, X: x, Y: g.headerY, W: actionWidth, H: 1})
		}
	}
	put(headerX, headerY, header)
	for _, hit := range headerTargets {
		add(hit)
	}
	return headerTargets
}

func drawDashboard(o dashboardOptions) (string, []layout.Region, int, []notificationOverlay) {
	return drawDashboardFrame(o, &dashboardFrame{})
}

func drawDashboardFrame(o dashboardOptions, frame *dashboardFrame) (string, []layout.Region, int, []notificationOverlay) {
	tr := o.Locale.T
	if o.switchMotion != nil {
		o.switchMotion.locked = nil
	}
	if o.tooltips == nil {
		o.tooltips = &tooltipState{}
	}
	o.tooltips.anchors, o.tooltips.offscreen = o.tooltips.anchors[:0], layout.Region{}
	if o.Width <= 0 || o.Height <= 0 {
		o.tooltips.dismiss()
		return "", nil, 0, nil
	}
	if o.Page == "" {
		o.Page = "overview"
	}
	g := dashboardGeometry(o)
	rows := make([]string, o.Height)
	for i := range rows {
		rows[i] = theme.Render(strings.Repeat(" ", o.Width), theme.Foreground, theme.Background, o.Dim)
	}
	put := func(x, y int, s string) { layout.PutRows(rows, x, y, s, o.Width) }
	var targets []layout.Region
	tipsEnabled := !o.Dim && !o.SidebarOpen && !o.OverlayOwnsKeys
	add := func(r layout.Region) {
		if !tipsEnabled || o.EditingInput && !r.Tooltip.OnFocus && r.Tooltip.MessageKey == "" {
			if r.TooltipOnly() {
				return
			}
			r.Tooltip = layout.Tooltip{}
		}
		if r, ok := layout.Clip(r, 0, 0, o.Width, o.Height); ok {
			targets = append(targets, r)
		}
	}
	// The sidebar already marks the current page. Keep the title's two-cell
	// inset so it stays aligned with card content, while retaining the marker
	// when the compact layout has no persistent navigation anchor. Nerd Fonts
	// reuse the selected page icon in that inset, matching the card icon column.
	pageTitlePrefix := "▎ "
	if g.sidebar {
		pageTitlePrefix = "  "
	}
	pageText := theme.Render(pageTitlePrefix, theme.PageTitleMarker, theme.Background, o.Dim)
	if g.sidebar {
		if icon := o.Icons.Page(o.Page, true); icon != "" {
			pageText += theme.Render(icon+o.Icons.LeadingGap(), theme.PageTitleMarker, theme.Background, o.Dim)
		}
	}
	pageText += theme.Render(lipgloss.NewStyle().Bold(true).Render(pageTitle(o.Page, o.Locale)), theme.PageTitleForeground, theme.Background, o.Dim)
	if o.Height < 7 || o.Width < 20 {
		o.tooltips.dismiss()
		put(0, 0, dashboardTitle(o, logoText(theme.Background, o.Dim)+" "+pageText, pageText, o.Width))
		if o.Height > 1 {
			put(0, o.Height-1, theme.Render(layout.Pad(tr("dashboard.menuCompact"), o.Width), theme.Muted, theme.ShellBackground, o.Dim))
			add(layout.Region{ID: "menu", X: 0, Y: o.Height - 1, W: min(ansi.StringWidth(tr("dashboard.menu")), o.Width), H: 1})
		}
		return strings.Join(rows, "\n"), targets, 0, nil
	}
	var headerTargets []layout.Region
	if !o.installOnly {
		headerTargets = drawDashboardHeader(o, g, pageText, put, add)
	}
	for i, line := range o.firstStartLines {
		put(g.x, g.contentY-o.firstStartRows+i, line)
	}
	for i, line := range o.BodyTop.Lines {
		if i < o.BodyTopRows {
			put(g.x, g.contentY+i, layout.Pad(line, g.width))
		}
	}
	for _, hit := range o.BodyTop.Targets {
		hit.X += g.x
		hit.Y += g.contentY
		if hit, ok := layout.Clip(hit, g.x, g.contentY, g.width, o.BodyTopRows); ok {
			add(hit)
		}
	}

	var bodyLines []string
	bodyTargets := o.BodyTargets
	if (o.Page == "overview" && !o.InlineInstall) || o.Page == "settings" {
		body := frame.cardBody(o, g)
		bodyLines, bodyTargets = body.Lines, body.Targets
		if !o.OverlayOwnsKeys {
			bodyTargets = append(bodyTargets, frame.settings.Sliding...)
			bodyTargets = append(bodyTargets, frame.overview.DisabledSwitches...)
		}
	} else if o.Body != "" {
		bodyLines = strings.Split(o.Body, "\n")
	}
	total := len(bodyLines)
	if o.BodyTotal > 0 {
		total = o.BodyTotal
	}
	scroll := max(0, min(o.Scroll, max(0, total-g.height)))
	o.Scroll = scroll
	// Pin just the clock when its card heading scrolls out of view.
	if c := o.installClock; c.label != "" && (c.y < scroll || c.y >= scroll+g.height) {
		put(g.x+c.x, g.y-1, theme.Render(c.label, theme.Muted, theme.Background, o.Dim))
	}
	pinned := len(o.BodyPinned.Lines)
	for i, line := range o.BodyPinned.Lines {
		put(g.x, g.y+i, line)
	}
	for _, r := range o.BodyPinned.Targets {
		r.X += g.x
		r.Y += g.y
		add(r)
	}
	for i := pinned; i < g.height && scroll+i < total; i++ {
		index := scroll + i - o.BodyStart
		if index >= 0 && index < len(bodyLines) {
			put(g.x, g.y+i, layout.Pad(bodyLines[index], g.width))
		}
	}
	for _, r := range bodyTargets {
		bodyHit := r
		r.X += g.x
		r.Y += g.y - scroll
		r, visible := layout.Clip(r, g.x, g.y+pinned, g.width, g.height-pinned)
		if visible {
			add(r)
		}
		if tipsEnabled && !o.EditingInput && (!visible || r.Tooltip.Owner == "") && bodyHit.Tooltip.Owner != "" && bodyHit.Tooltip.Owner == o.Focus {
			o.tooltips.offscreen = bodyHit
		}
	}
	if total > g.height && g.height > 0 {
		// Keep the track and its hit targets in the outer gutter at the right
		// edge. The direction marker shares that column on the final row.
		railX := min(o.Width-1, g.x+g.width)
		markerX := railX
		marker := o.Icons.Glyph(components.IconScrollDown)
		if scroll > 0 && scroll+g.height >= total {
			marker = o.Icons.Glyph(components.IconScrollUp)
		} else if scroll > 0 {
			marker = o.Icons.Glyph(components.IconScrollBoth)
		}
		markerColor := theme.Accent
		if o.Hover == contentScrollUpID || o.Hover == contentScrollDownID {
			markerColor = theme.Focus
		}
		// Keep the track visible whenever the document overflows. Hovering a
		// control raises its contrast and shows the matching direction glyph.
		for row, cell := range components.Scrollbar(g.height, scroll, g.height, total, theme.Background) {
			put(railX, g.y+row, cell)
		}
		put(markerX, g.y+g.height-1, theme.Render(marker, markerColor, theme.Background, o.Dim))
		if o.Hover == contentScrollUpID {
			put(railX, g.y, theme.Render(o.Icons.Glyph(components.IconScrollUp), theme.Focus, theme.Background, o.Dim))
		}
		if o.Hover == contentScrollDownID {
			put(railX, g.y+g.height-1, theme.Render(o.Icons.Glyph(components.IconScrollDown), theme.Focus, theme.Background, o.Dim))
		}
		if scroll > 0 {
			targets = append(targets, scrollArrowHit(contentScrollUpID, railX, g.y))
		}
		if scroll+g.height < total {
			targets = append(targets, scrollArrowHit(contentScrollDownID, railX, g.y+g.height-1))
		}
		if scroll+g.height >= total && scroll > 0 {
			targets = append(targets, scrollArrowHit(contentScrollUpID, markerX, g.y+g.height-1))
		}
		targets = append(targets, scrollRailHit(contentScrollRailID, railX, g.y, g.height))
	}
	if o.BodyRange && g.y+g.height < dashboardContentBottom(o) {
		label := o.ProxyRangeLabel
		if o.BodyTotal == 0 {
			label = proxies.VisibleRange(o.Locale, bodyTargets, scroll+pinned, g.height-pinned, g.width)
		}
		put(g.x+max(0, g.width-ansi.StringWidth(label)), g.y+g.height, theme.Render(layout.Crop(label, g.width), theme.Muted, theme.Background, o.Dim))
	}

	if g.sidebar {
		for _, hit := range drawSidebar(rows, o, false) {
			add(hit)
		}
	}
	if !g.sidebar && o.SidebarOpen {
		menuWidth := min(sidebarWidth, o.Width)
		menuBounds := layout.Region{Y: g.contentY, W: menuWidth, H: max(0, dashboardContentBottom(o)-g.contentY)}
		// Underlying buttons must not receive a click through the navigation menu.
		kept := targets[:0]
		for _, r := range targets {
			if !layout.Overlap(r, menuBounds) {
				kept = append(kept, r)
			}
		}
		targets = append(kept, drawSidebar(rows, o, true)...)
	}
	notifications := notificationLayout(o, headerTargets...)
	for i := range notifications {
		notification := &notifications[i]
		bounds := notification.Bounds
		put(bounds.X, bounds.Y, notification.Content)
		// A Toast owns every cell it covers, including its padding and border.
		// Remove underlying controls so a click cannot pass through the card.
		kept := targets[:0]
		for _, target := range targets {
			if layout.Overlap(target, bounds) {
				notification.covered = append(notification.covered, target.ID)
			} else {
				kept = append(kept, target)
			}
		}
		targets = kept
		for _, target := range notification.Targets {
			add(target)
		}
	}

	if len(frame.settings.Sliding) > 0 || len(frame.overview.DisabledSwitches) > 0 {
		// Apply the same clipping and overlay coverage as real controls,
		// then remove these visual-only regions before routing any input.
		kept := targets[:0]
		for _, hit := range targets {
			if hit.Switch && (hit.ID == "" || visibleTarget(frame.settings.Sliding, hit.ID)) {
				o.switchMotion.locked = append(o.switchMotion.locked, hit)
			} else {
				kept = append(kept, hit)
			}
		}
		targets = kept
	}
	o.tooltips.sync(targets, o.Focus, o.Hover, o.Locale)
	if !o.HideKeyHints && !o.Dim {
		if hint := o.visibilityHint(targets, notifications, total, g.height); hint != "" {
			o.Help = tr(hint)
		}
		footer, hintTarget := dashboardKeyHints(o)
		put(0, o.Height-1, theme.Render(layout.Pad("  "+footer, o.Width), theme.Foreground, theme.ShellBackground, o.Dim))
		if hintTarget.ID != "" {
			hintTarget.X += 2
			hintTarget.Y = o.Height - 1
			add(hintTarget)
		}
	}
	return strings.Join(rows, "\n"), targets, total, notifications
}

// The sidebar and the 1–7 shortcuts follow the start page options.
func navPages() []string {
	return preferences.StartPages()
}

func pageTitle(page string, locales ...i18n.Localizer) string {
	tr := dashboardLocale(locales).T
	switch page {
	case "proxies":
		return tr("dashboard.page.proxies")
	case "profiles":
		return tr("dashboard.page.profiles")
	case "settings":
		return tr("dashboard.page.settings")
	case "rules":
		return tr("dashboard.page.rules")
	case "connections":
		return tr("dashboard.page.connections")
	case "logs":
		return tr("dashboard.page.logs")
	default:
		return tr("dashboard.page.overview")
	}
}

func overviewSetupVisible(o dashboardOptions) bool {
	return !o.StateUnavailable && !o.Snapshot.Installed
}

func dashboardLocale(locales []i18n.Localizer) i18n.Localizer {
	if len(locales) > 0 {
		return locales[0]
	}
	return i18n.Localizer{}
}
