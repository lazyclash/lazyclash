package components

import (
	"cmp"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// StatusControl renders a labeled status, not an input handler. Only Toggle
// supplies switch intent. Waiting marks an observation without blocking input.
type StatusControl struct {
	Icons                             Icons
	Toggle                            Switch
	OnLabel, OffLabel, Message, Color string
	Centered, Waiting                 bool
}

func (s StatusControl) View(o SwitchOptions) string {
	o.Surface = cmp.Or(o.Surface, theme.Background)
	enabled := s.Toggle.Enabled()
	marker := " "
	if o.Focused && enabled {
		marker = IconFocus
	}
	label, ink := s.StatusFace()
	if enabled && (o.Focused || o.Hovered) {
		label = ansi.NewStyle().Underline(true).UnderlineColor(lipgloss.Color(theme.Focus)).Styled(label)
	}
	left, right := " ", " "
	if enabled && o.Plain {
		left, right = "[", "]"
	}
	if s.Centered {
		right += " "
	} else {
		marker = " " + marker
	}
	face := theme.Render(marker+left, theme.Focus, o.Surface, o.Dim) + theme.Render(label, ink, o.Surface, o.Dim) + theme.Render(right, theme.Muted, o.Surface, o.Dim)
	if o.Width > 0 {
		face = layout.Pad(face, o.Width)
	}
	return face
}

// Label omits all status glyphs.
func (s StatusControl) Label() string {
	_, label, _ := s.parts()
	return label
}

// Summary shares the status color and waiting indicator across network rows.
// Only standalone controls need the extra on/off glyph.
func (s StatusControl) Summary() (string, string) {
	prefix, label, ink := s.parts()
	if s.Waiting || s.Toggle.Pending {
		label = prefix + label
	}
	return label, ink
}

func (s StatusControl) StatusFace() (string, string) {
	prefix, label, ink := s.parts()
	return prefix + label, ink
}

func (s StatusControl) parts() (string, string, string) {
	// Strip terminal controls and collapse whitespace before measuring or styling.
	label := func(value string) string {
		words := strings.FieldsFunc(ansi.Strip(value), func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r)
		})
		return strings.Join(words, " ")
	}
	message := label(s.Message)
	switch {
	case s.Toggle.Pending || s.Waiting:
		return s.Icons.Prefix(IconWaiting), cmp.Or(message, "切换中…"), cmp.Or(s.Color, theme.Accent)
	case message != "":
		marker, trimmed := s.messageMarker(message)
		return marker, trimmed, cmp.Or(s.Color, theme.Disabled)
	case s.Toggle.On:
		return s.Icons.Prefix(IconOn), cmp.Or(label(s.OnLabel), "已开启"), cmp.Or(s.Color, theme.Success)
	default:
		return s.Icons.Prefix(IconOff), cmp.Or(label(s.OffLabel), "已关闭"), cmp.Or(s.Color, theme.Muted)
	}
}

// messageMarker promotes the legacy ASCII status prefixes to the selected
// icon family while preserving the basic fallback used by existing terminals.
func (s StatusControl) messageMarker(message string) (string, string) {
	for _, item := range []struct {
		prefix, icon string
	}{
		{"! ", IconAlert},
		{"? ", IconUnavailable},
		{"− ", IconOff},
	} {
		if strings.HasPrefix(message, item.prefix) {
			if s.Icons == NerdIcons {
				return s.Icons.Prefix(item.icon), strings.TrimPrefix(message, item.prefix)
			}
			return item.prefix, strings.TrimPrefix(message, item.prefix)
		}
	}
	return "", message
}
