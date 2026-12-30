package tui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func notificationLayout(o dashboardOptions, headerActions ...layout.Region) []notice.Overlay {
	if o.Dim || o.SidebarOpen || len(o.Notifications) == 0 || o.Width < 20 || o.Height < 7 {
		return nil
	}
	items, hasError, modeFeedback := notice.Ordered(o.noticeView())
	o.Notifications = items
	if len(items) == 0 {
		return nil
	}
	g := dashboardGeometry(o)
	compact := o.Width < 100 || o.Height < 24
	right := 2
	if g.Sidebar {
		right = 3
	}
	rightEdge := o.Width - right
	// Most header actions may be covered, but the title, compact
	// navigation and core status must remain readable.
	page := "▎ " + pageTitle(o.Page, o.Locale)
	heading := dashboardHeaderTitle(o, g, page)
	titleX := heading.titleX
	title := dashboardTitle(o, heading.title, page, g.HeaderX+g.HeaderWidth-titleX)
	cornerWidth := min(notice.MaxWidth, rightEdge-titleX-ansi.StringWidth(title)-2)
	width := cornerWidth
	y := 0
	if compact {
		width = min(notice.MaxWidth, rightEdge)
		y = g.HeaderY + 1
	}
	x := rightEdge - width
	bottom := min(dashboardContentBottom(o), max(g.Y, y+o.Height/3))
	inputTargets := notificationInputs(o, g)
	// A card originally confined to row zero can be wider than the space
	// beside the title. Keep the title and retry actions clear when moving it.
	protected := append(inputTargets, layout.Region{Y: g.HeaderY, W: rightEdge - cornerWidth, H: 1})
	// An update can finish just before the user closes a provider panel.
	// Keep its return target available while the confirmation is visible.
	providerResult := len(items) == 1 && items[0].Key == providerUpdateKey(o.Page)
	keepHeader := hasError || providerResult
	if keepHeader {
		protected = append(protected, headerActions...)
	}
	if cards := notice.Anchored(o.noticeView(), rightEdge, inputTargets, protected); len(cards) > 0 {
		return cards
	}
	if o.Page == "profiles" {
		// A saved check already has its diagnostic and retry actions on the
		// card. Use the free header row before looking for a padded slot.
		if items[0].DetailsInline(o.Page) {
			top := 0
			if g.HeaderY == 0 {
				top = g.ContentY - 1
			}
			w := min(notice.MaxWidth, g.Width)
			area := layout.Region{X: rightEdge - w, Y: top, W: w, H: g.ContentY - top}
			if cards := notice.Place(o.noticeView(), area, true, protected); len(cards) > 0 {
				return notice.Inset(o.noticeView(), area, true, cards, protected)
			}
		}
		if !hasError {
			headerActions = nil
		}
		if area, cards := profileNotificationLayout(o, g, inputTargets, headerActions, cornerWidth); len(cards) > 0 {
			return notice.Inset(o.noticeView(), area, false, cards, protected)
		}
	}
	singleResult := len(items) == 1 && items[0].Kind != "working"
	if modeFeedback {
		// Route changes can be retried from the fixed controls, including
		// when they wrap on a small terminal. Keep that whole strip exposed.
		y = g.Y
		for _, input := range inputTargets {
			if input.Y == y {
				y += input.H
			}
		}
		if y >= dashboardContentBottom(o) {
			// Only the short header's separating row is free. A single
			// compact card keeps the notification accessible.
			y, bottom = g.HeaderHeight, g.HeaderHeight+1
		}
	}
	for _, input := range inputTargets {
		if input.X < x+width && input.X+input.W > x && input.Y >= y {
			bottom = min(bottom, input.Y)
		}
	}
	// A single padded result is three rows tall. It can occupy the full
	// header beside the title even when an input starts immediately below.
	paddedResultFits := singleResult && !compact && bottom-y >= 3
	if g.HeaderY > 0 && bottom == g.ContentY && !modeFeedback && !paddedResultFits && (cornerWidth >= 16 || singleResult) {
		// A single compact result fits entirely above the title. A progress
		// action or overflow row must stay to the right of the title below.
		width = cornerWidth
		if singleResult {
			width = min(notice.MaxWidth, rightEdge)
			if width > cornerWidth {
				// This full-width card can only use the padding above the title.
				bottom = g.HeaderY
			}
		}
		x, y, compact = rightEdge-width, 0, true
	}
	// Leave room for retry and return actions, including when an error
	// outlives the page where it occurred.
	if keepHeader {
		for _, action := range headerActions {
			if action.X < x+width && action.X+action.W > x && action.Y >= y && action.Y < bottom {
				y = max(y, action.Y+action.H)
			}
		}
	}
	area := layout.Region{X: rightEdge - width, Y: y, W: width, H: bottom - y}
	if area.H < 1 {
		area.Y = 0
		if o.Height < 24 {
			area.Y = g.ContentY - 1
		}
		area.H = 1
		area.W = min(notice.MaxWidth, rightEdge)
		area.X = rightEdge - area.W
		compact = true
	}
	// The separator above the toolbar can use the page width. Avoid
	// covering the first group's actions with the confirmation's padding.
	if providerResult && area.Y != g.HeaderY && area.Y < g.ContentY {
		area.W = max(area.W, g.Width)
		area.X, area.H, compact = rightEdge-area.W, 1, true
	}
	cards := notice.Place(o.noticeView(), area, compact, inputTargets)
	if providerResult && (len(cards) == 0 || len(cards[0].IDs) == 0) {
		// A long provider name may need more rows than remain between
		// the button and search. Prefer a complete result below the toolbar.
		width := min(notice.MaxWidth, rightEdge)
		slot := layout.Region{X: rightEdge - width, Y: g.Y, W: width, H: min(o.Height/3, dashboardContentBottom(o)-g.Y)}
		if more := notice.Place(o.noticeView(), slot, true, protected); len(more) == 1 && len(more[0].IDs) > 0 {
			return more
		}
	}
	return notice.Inset(o.noticeView(), area, compact, cards, protected)
}

// Keep the address field and its actions available. Prefer the header or the
// space beside the toolbar when the entire stack fits there with its padding.
// A taller report can use the viewport below the toolbar without moving it.
func profileNotificationLayout(o dashboardOptions, g frame.Geometry, toolbar, headerActions []layout.Region, cornerWidth int) (layout.Region, []notice.Overlay) {
	top := 0
	if cornerWidth < notice.MinWidth {
		top = g.HeaderY + 1
	}
	for _, action := range headerActions {
		top = max(top, action.Y+action.H)
	}
	fullWidth := min(notice.MaxWidth, g.Width)
	headerWidth := fullWidth
	if top <= g.HeaderY {
		headerWidth = cornerWidth
	}
	bottom := dashboardContentBottom(o)
	right := g.X + g.Width
	toolbarTop, toolbarRight, toolbarBottom := bottom, 0, max(top, g.HeaderY+1)
	for _, target := range toolbar {
		toolbarTop = min(toolbarTop, target.Y)
		toolbarRight = max(toolbarRight, target.X+target.W)
		toolbarBottom = max(toolbarBottom, target.Y+target.H)
	}
	height := min(bottom-top, o.Height/3)
	visible := len(o.Notifications)
	var bestRegion layout.Region
	var best []notice.Overlay
	bestRead, bestArea := -1, 0
	for _, area := range []layout.Region{
		{Y: top, W: headerWidth, H: min(height, toolbarTop-top)},
		{Y: top, W: min(headerWidth, right-toolbarRight), H: height},
		{Y: toolbarBottom, W: fullWidth, H: min(bottom-toolbarBottom, o.Height/3)},
	} {
		if area.W < min(notice.MinWidth, fullWidth) || area.H < 1 {
			continue
		}
		area.X = right - area.W
		cards := notice.Place(o.noticeView(), area, false, toolbar)
		readable, padded := 0, 0
		for _, card := range cards {
			if len(card.IDs) > 0 {
				readable++
				if card.Targets[0].Y > card.Bounds.Y {
					padded++
				}
			}
		}
		if padded == visible {
			return area, cards
		}
		cells := area.W * area.H
		if readable > bestRead || readable == bestRead && readable < visible && cells > bestArea {
			bestRegion, best, bestRead, bestArea = area, cards, readable, cells
		}
	}
	return bestRegion, best
}

func notificationInputs(o dashboardOptions, g frame.Geometry) []layout.Region {
	var targets []layout.Region
	scroll, _ := o.Body.Viewport(o.Scroll, g.Height)
	// When the original failure moves into the notice, keep it from
	// covering the newer diagnosis on the same subscription card.
	if o.Page == "profiles" {
		var ids []string
		for _, item := range o.Notifications {
			if item.InlineProfileID == "" || item.DetailsInline(o.Page) {
				continue
			}
			if ids == nil {
				ids = profileview.IDs(o.Snapshot.Profiles)
			}
			index := slices.Index(ids, item.InlineProfileID)
			if index < 0 {
				continue
			}
			card, ok := layout.Find(o.Body.Targets, "profile."+strconv.Itoa(index))
			if !ok {
				continue
			}
			if target, visible := o.Body.Project(g, scroll, card); visible {
				targets = append(targets, target)
			}
		}
	}
	for _, target := range o.Body.Top.Targets {
		switch target.ID {
		case "proxies.search", "conn.search", "rules.search", "providers.search", "logs.search":
			target.X += g.X
			target.Y += g.ContentY
			targets = append(targets, target)
		}
	}
	for _, target := range o.Body.Targets {
		switch target.ID {
		case "profiles.url", "profiles.url.paste", "profiles.url.clear", "profiles.add", "profiles.create", profiles.CancelImportID,
			"proxies.search", "conn.search", "rules.search", "providers.search", "logs.search":
		default:
			if !strings.HasPrefix(target.ID, "profiles.validate.") && !strings.HasPrefix(target.ID, profiles.CancelValidationPrefix) && !strings.HasPrefix(target.ID, profiles.GeoMethodPrefix) {
				continue
			}
		}
		if target, ok := o.Body.Project(g, scroll, target); ok {
			targets = append(targets, target)
		}
	}
	return targets
}

func (o dashboardOptions) noticeView() notice.View {
	return notice.View{Decorations: o.decorations, Locale: o.Locale, Icons: o.Icons, Focus: o.Focus, Hover: o.Hover, Page: o.Page, Spinner: o.Spinner,
		Busy: o.Busy, PlainButtons: o.PlainButtons, NotificationStyle: o.NotificationStyle, Now: o.Now,
		Notifications: o.Notifications, Held: o.heldNotice, Bottom: dashboardContentBottom(o)}
}
