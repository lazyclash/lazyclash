package tui

import (
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type dashboardOptions struct {
	marks                *widget.Decorations
	decorations          *widget.Decorations
	switchMotion         *switchMotion
	settingsPointerFocus bool
	pointerFocus         widget.PointerFocus

	Locale                 i18n.Localizer
	LanguagePreference     string
	Icons                  widget.Icons
	IconStyle              string
	Theme, EffectiveTheme  string
	StartPage              string
	EditorCommand          string
	EffectiveEditorCommand string
	DownloadMethod         string
	MessageTransient       bool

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
	heldNotice                      *notice.Overlay
	Notifications                   []notice.Item
	NotificationStyle               widget.NotificationStyle
	Spinner                         string
	Help                            string
	Hints                           shortcuts.Hints
	installLanguageName             string
	suppressFooter                  bool
	EditingInput                    bool
	OverlayOwnsKeys                 bool
	tooltips                        *tooltipState
	HideKeyHints                    bool
	HideScrollbars                  bool
	KeyHintsPending                 bool
	ShowKeyHintsPending             bool
	SidebarOpen                     bool
	Sidebar                         *sidebarState
	Busy                            bool
	PendingOperation                string
	CoreAction                      string
	Now                             time.Time
	PlainButtons                    bool
	PlainSwitches                   bool
	CapsuleSwitches                 bool
	Monochrome                      bool
	StateUnavailable                bool
	initialSnapshot                 widget.EmptyStateOptions
	Header                          pageHeader
	Runtime                         app.RuntimeSnapshot
	RuntimeReceived, RuntimePending bool
	TrafficHistory                  []traffic.Point
	TrafficNow                      time.Time
	overview                        overview.Model
	probeSpinnerFrame               string
	Body                            frame.Body
	BodyTopRows                     int
	BodyRange                       bool
	installOnly, InlineInstall      bool
	installCard                     *core.InstallCard
}

func dashboardGeometry(o dashboardOptions) frame.Geometry {
	hasHeaderActions := o.Page != "" && o.Page != "overview" && o.Page != "settings"
	if o.Page == "profiles" {
		hasHeaderActions = len(o.Header.actions) != 0 || o.Snapshot.ConfigReady || profileview.HasSaved(o.Snapshot.Profiles) && (o.Snapshot.Installed || o.StateUnavailable)
	}
	return (frame.Window{
		Width: o.Width, Height: o.Height, Page: o.Page, InstallOnly: o.installOnly, InlineInstall: o.InlineInstall,
		HasHeaderActions: hasHeaderActions,
		BodyTopRows:      o.BodyTopRows, BodyRange: o.BodyRange, HideKeyHints: o.HideKeyHints,
	}).Measure()
}

func dashboardBodyWidth(o dashboardOptions) int { return dashboardGeometry(o).Width }

func dashboardContentBottom(o dashboardOptions) int {
	return frame.ContentBottom(o.Height, o.HideKeyHints)
}

type dashboardHeading struct {
	titleX, menuX int
	title, menu   string
}

// If a separate Menu button would truncate the page name, use the page name
// as the menu button and leave the remaining cells for the core status.
func dashboardHeaderTitle(o dashboardOptions, g frame.Geometry, page string) dashboardHeading {
	if g.Sidebar {
		return dashboardHeading{titleX: g.HeaderX, title: page}
	}
	options := o.secondaryButton("menu", theme.Background)
	titleX := max(12, g.HeaderX)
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
		right := g.HeaderX + g.HeaderWidth
		if titleX+ansi.StringWidth(page)+statusWidth > right {
			options.Compact = true
			arrow := " " + o.Icons.SelectGlyph(widget.SelectIcon(o.SidebarOpen))
			// The button's own focus gutter supplies the left inset.
			room := right - statusWidth - ansi.StringWidth(widget.Button(arrow, options))
			label := layout.Crop(pageTitle(o.Page, o.Locale), room)
			menu := widget.Button(label+arrow, options)
			return dashboardHeading{menu: menu, titleX: ansi.StringWidth(menu) + 1}
		}
	}
	return dashboardHeading{titleX: titleX, title: page, menuX: 1, menu: widget.ButtonWithin(titleX-2, o.Locale.T("dashboard.menu"), options)}
}

func drawDashboardHeader(o dashboardOptions, g frame.Geometry, pageText string, put func(int, int, string), add func(layout.Region)) []layout.Region {
	heading := dashboardHeaderTitle(o, g, pageText)
	titleX, titleText := heading.titleX, heading.title
	if heading.menu != "" {
		put(heading.menuX, g.HeaderY, heading.menu)
		add(layout.Region{ID: "menu", X: heading.menuX, Y: g.HeaderY, W: ansi.StringWidth(heading.menu), H: 1})
	}
	header, headerX, headerY, headerTargets := renderPageHeader(o, g, titleX, ansi.StringWidth(titleText))
	titleRight := g.HeaderX + g.HeaderWidth
	if headerY == g.HeaderY && header != "" {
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
	put(titleX, g.HeaderY, title)
	if titleAction != "" {
		x := titleX + ansi.StringWidth(title) + 2
		put(x, g.HeaderY, titleAction)
		if o.Header.titleAction.enabled && !o.Busy {
			add(layout.Region{ID: o.Header.titleAction.id, X: x, Y: g.HeaderY, W: actionWidth, H: 1})
		}
	}
	put(headerX, headerY, header)
	for _, hit := range headerTargets {
		add(hit)
	}
	return headerTargets
}

// Most rows consist of three independent columns. Assemble them once,
// avoiding ANSI cuts through the body. Headers, pinned lines and other
// overlaps still go through the cell-aware compositor.
func drawDashboardColumns(o *dashboardOptions, g frame.Geometry, total int, focus string,
	rows []string, blank string, add func(layout.Region)) (sidebar, rail []layout.Region) {
	var side []string
	inset := g.X
	if g.Sidebar {
		side, sidebar = sidebarLines(*o, false)
		if side != nil {
			inset -= frame.SidebarWidth
		}
	}
	gutter := o.Width - g.X - g.Width
	type columns struct{ body, track string }
	content := make([]columns, len(rows))
	if !o.HideScrollbars && total > g.Height && g.Height > 0 {
		rail = drawContentScroll(o, g, total, nil, func(_, y int, cell string) {
			content[y].track = cell
		})
	}
	o.tooltips.offscreen = o.Body.Paint(g, o.Scroll, focus, func(_, y int, line string) {
		if y >= 0 && y < len(rows) {
			content[y].body = line
		}
	}, add)
	spaces := func(n int) string {
		if n <= 0 {
			return ""
		}
		return theme.Render(strings.Repeat(" ", n), theme.Foreground, theme.Background, o.Dim)
	}
	left, right, tail := spaces(inset), spaces(gutter), spaces(gutter-1)
	for y, col := range content {
		var menu string
		if side != nil {
			menu = side[y]
		}
		// Body.Paint pads the toolbar and scrolling rows to g.Width.
		// Pinned rows can be shorter, with existing cells on either side.
		pinned := y >= g.Y && y < g.Y+len(o.Body.Pinned.Lines)
		if col.body != "" && !pinned && rows[y] == blank && gutter > 0 &&
			(side == nil || menu != "") && (col.track == "" || ansi.StringWidth(col.track) == 1) {
			suffix := right
			if col.track != "" {
				suffix = col.track + tail
			}
			rows[y] = menu + left + col.body + suffix
			continue
		}
		if menu != "" {
			layout.PutRows(rows, 0, y, menu, o.Width)
		}
		if col.body != "" {
			layout.PutRows(rows, g.X, y, col.body, o.Width)
		}
		if col.track != "" {
			layout.PutRows(rows, min(o.Width-1, g.X+g.Width), y, col.track, o.Width)
		}
	}
	return sidebar, rail
}

func drawDashboardFrame(o dashboardOptions, cache *dashboardFrame) (string, []layout.Region, int, []notice.Overlay) {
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
	blank := theme.Render(strings.Repeat(" ", o.Width), theme.Foreground, theme.Background, o.Dim)
	for i := range rows {
		rows[i] = blank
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
	if g.Sidebar {
		pageTitlePrefix = "  "
	}
	pageText := theme.Render(pageTitlePrefix, theme.PageTitleMarker, theme.Background, o.Dim)
	if g.Sidebar {
		if prefix := o.Icons.PagePrefix(o.decorations, o.Page, true, theme.PageTitleMarker); prefix != "" {
			pageText += theme.Render(prefix, theme.PageTitleMarker, theme.Background, o.Dim)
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
	if o.Page == "overview" && !o.InlineInstall || o.Page == "settings" {
		o.Body.Block = cache.cardBody(o, g)
		if !o.OverlayOwnsKeys {
			o.Body.Targets = append(o.Body.Targets, cache.settings.Sliding...)
		}
	}
	scroll, total := o.Body.Viewport(o.Scroll, g.Height)
	o.Scroll = scroll
	// Pin the clock when its action row or result heading scrolls out of view.
	if o.installCard != nil {
		if c := o.installCard.Clock; c.Label != "" && (c.Y < scroll || c.Y >= scroll+g.Height) {
			put(g.X+c.X, g.Y-1, theme.Render(c.Label, theme.Muted, theme.Background, o.Dim))
		}
	}
	var focus string
	if tipsEnabled && !o.EditingInput {
		focus = o.Focus
	}
	sidebar, rail := drawDashboardColumns(&o, g, total, focus, rows, blank, add)
	targets = append(targets, rail...)
	if o.BodyRange && g.Y+g.Height < dashboardContentBottom(o) {
		label := o.Body.RangeLabel
		if o.Body.Total == 0 {
			pinned := len(o.Body.Pinned.Lines)
			label = proxies.VisibleRange(o.Locale, o.Body.Targets, scroll+pinned, g.Height-pinned, g.Width)
		}
		put(g.X+max(0, g.Width-ansi.StringWidth(label)), g.Y+g.Height, theme.Render(layout.Crop(label, g.Width), theme.Muted, theme.Background, o.Dim))
	}

	for _, hit := range sidebar {
		add(hit)
	}
	if !g.Sidebar && o.SidebarOpen {
		menuWidth := min(frame.SidebarWidth, o.Width)
		menuBounds := layout.Region{Y: g.ContentY, W: menuWidth, H: max(0, dashboardContentBottom(o)-g.ContentY)}
		// Underlying buttons must not receive a click through the navigation menu.
		kept := slices.DeleteFunc(targets, func(hit layout.Region) bool { return layout.Overlap(hit, menuBounds) })
		targets = append(kept, drawSidebar(rows, o, true)...)
	}
	notifications := notificationLayout(o, headerTargets...)
	for i := range notifications {
		notification := &notifications[i]
		bounds := notification.Bounds
		if o.decorations != nil {
			notification.Underlay = cornerBackgrounds(rows, o.Width, regionBox(bounds))
		}
		put(bounds.X, bounds.Y, notification.Content)
		// A Toast owns every cell it covers, including its padding and border.
		// Remove underlying controls so a click cannot pass through the card.
		targets = slices.DeleteFunc(targets, func(hit layout.Region) bool {
			if !layout.Overlap(hit, bounds) {
				return false
			}
			notification.Covered = append(notification.Covered, hit.ID)
			return true
		})
		for _, target := range notification.Targets {
			add(target)
		}
	}

	if len(cache.settings.Sliding) > 0 {
		// Apply the same clipping and overlay coverage as real controls,
		// then remove these visual-only regions before routing any input.
		kept := targets[:0]
		for _, hit := range targets {
			if hit.Switch && visibleTarget(cache.settings.Sliding, hit.ID) {
				o.switchMotion.locked = append(o.switchMotion.locked, hit)
			} else {
				kept = append(kept, hit)
			}
		}
		targets = kept
	}
	o.tooltips.sync(targets, o.Focus, o.Hover, o.Locale)
	if !o.HideKeyHints && !o.suppressFooter && !o.Dim {
		if hint := o.visibilityHint(targets, notifications, total, g.Height); hint != "" {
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

func dashboardKeyHints(o dashboardOptions) (string, layout.Region) {
	footer := frame.Footer{
		Width: o.Width, Page: o.Page, Locale: o.Locale, Help: o.Help, Hints: o.Hints, Hover: o.Hover, InstallLanguageName: o.installLanguageName,
		Busy: o.Busy, Dim: o.Dim, SidebarOpen: o.SidebarOpen, EditingInput: o.EditingInput, OverlayOwnsKeys: o.OverlayOwnsKeys,
	}
	if tips := o.tooltips; tips != nil {
		footer.HasTip = !o.EditingInput && tips.focused(o.Focus).ID != ""
		if tips.open != "" {
			active := tooltipAnchor(tips.anchors, tips.open)
			footer.OpenTip = &active.Tooltip
		}
	}
	return footer.Render()
}
