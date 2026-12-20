package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type noticePaint struct {
	background, foreground, signal, marker string
}

func (m *Model) notificationStyle() components.NotificationStyle {
	if m.lowColor() {
		return components.NotificationPlain
	}
	return components.NotificationRail
}

func notificationPaint(kind string) noticePaint {
	switch kind {
	case "done":
		return noticePaint{theme.NoticeSlate, theme.NoticeText, theme.NoticeCheck, components.IconCheck}
	case "error":
		return noticePaint{theme.NoticeErrorFill, theme.NoticeErrorText, theme.NoticeErrorMark, components.IconAlert}
	case "warning":
		return noticePaint{theme.NoticeSlate, theme.NoticeText, theme.NoticeWarning, components.IconAlert}
	case "info":
		return noticePaint{theme.NoticeSlate, theme.NoticeText, theme.NoticeText, components.IconInfo}
	default: // Working notifications already include a spinner.
		return noticePaint{theme.NoticeSlate, theme.NoticeText, theme.NoticeText, ""}
	}
}

func (p noticePaint) prefix(icons components.Icons) string {
	if p.marker == "" {
		return ""
	}
	return theme.Render(icons.Prefix(p.marker), p.signal, p.background, false)
}

func (p noticePaint) button(id, label string, kind components.ButtonKind, width int, o dashboardOptions) string {
	label = layout.Crop(strings.Trim(label, "[] "), max(1, width-4))
	options := components.ButtonOptions{
		Kind: kind, Surface: p.background, TextColor: p.foreground,
		Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons,
	}
	if kind == components.ButtonIcon {
		switch {
		case strings.HasPrefix(id, "notification.cancel."):
			options.IconHoverColor = theme.NoticeCancelHover
		case p.foreground == theme.Accent:
			options.IconHoverColor = theme.ButtonAccentHoverForeground
		default:
			options.IconHoverColor = theme.NoticeIconHover
		}
	}
	return layout.Crop(components.Button(label, options), width)
}
