package connections

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
)

func (order Sort) Allowed(closed bool) bool {
	return !closed || order != ByDownloadRate && order != ByUploadRate
}

func (order Sort) Target(width int) string {
	for _, field := range connectionFields {
		if field.order == order && width >= field.minWidth {
			return field.target
		}
	}
	return ""
}

func (order Sort) Arrow(reversed bool) string {
	if order.descending(reversed) {
		return components.IconDescending
	}
	return components.IconAscending
}

func (order Sort) Label(reversed bool, locale i18n.Localizer, icons components.Icons) string {
	key := order.key()
	if order == ByNewest && reversed {
		key = "connections.sort_oldest"
	}
	return locale.T("connections.sort", locale.T(key)) + " " + icons.Glyph(order.Arrow(reversed))
}

func SortColumn(id string, width int, closed bool) (Sort, bool) {
	for _, field := range connectionFields {
		if field.target == id && width >= field.minWidth && field.order.Allowed(closed) {
			return field.order, true
		}
	}
	return ByNewest, false
}

func (order Sort) Next(width int, closed bool) Sort {
	available := [sortFieldCount]bool{ByNewest: true}
	for _, field := range connectionFields {
		available[field.order] = (width < TableMinWidth || width >= field.minWidth) && field.order.Allowed(closed)
	}
	for {
		order = (order + 1) % sortFieldCount
		if available[order] {
			return order
		}
	}
}

// SortLabelWidth reserves the widest supported sort label before an order changes.
func SortLabelWidth(locale i18n.Localizer) int {
	width := ansi.StringWidth(ByNewest.Label(true, locale, components.BasicIcons))
	for order := ByNewest; order < sortFieldCount; order++ {
		width = max(width, ansi.StringWidth(order.Label(false, locale, components.BasicIcons)))
	}
	return width
}
