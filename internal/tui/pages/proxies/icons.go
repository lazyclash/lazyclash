package proxies

const (
	IconCollapsed   = "⌄"
	IconExpanded    = "⌃"
	IconBack        = "←"
	IconEnterGroup  = "→"
	IconLocate      = "⌖"
	IconSortDefault = "≡"
	IconSortName    = "A-Z"
	IconSortDelay   = "ms"
	IconDelayQueued = "·"
)

func GroupArrow(expanded bool) string {
	if expanded {
		return IconExpanded
	}
	return IconCollapsed
}
