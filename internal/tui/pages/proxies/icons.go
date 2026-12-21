package proxies

import "github.com/nelvko/lazyclash/internal/tui/components"

const (
	IconCollapsed   = components.IconExpand
	IconExpanded    = components.IconCollapse
	IconBack        = components.IconBack
	IconEnterGroup  = components.IconEnter
	IconLocate      = components.IconLocate
	IconSortDefault = components.IconSort
	IconSortName    = components.IconSortName
	IconSortDelay   = components.IconSortDelay
	IconDelayQueued = "·"
)

func GroupArrow(expanded bool) string {
	if expanded {
		return IconExpanded
	}
	return IconCollapsed
}

func sortIcon(order string) string {
	switch order {
	case "name":
		return IconSortName
	case "delay":
		return IconSortDelay
	default:
		return IconSortDefault
	}
}
