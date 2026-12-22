package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Keep large surfaces cool. In the xterm cube the nearest dark blues are
// saturated, so use neutral steps there and reserve violet for selections.
func addViceCityColors(swatches map[color.RGBA]themeSwatches) {
	add := func(source, rgb string, indexed ansi.IndexedColor, basic ansi.BasicColor) {
		key := rgba(lipgloss.Color(source))
		entry := swatches[key]
		entry[ViceCity] = terminalSwatch{lipgloss.Color(rgb), indexed, basic}
		swatches[key] = entry
	}
	add(Background, "#251934", 235, 0)
	add(ShellBackground, "#1b122d", 234, 0)
	add(Panel, "#1a132c", 234, 0)
	add(GridCardBackground, "#31203f", 236, 0)
	add(SidebarBackground, "#100d23", 233, 0)
	add(Raised, "#422b50", 237, 0)
	add(InputBackground, "#150f27", 233, 0)
	add(ModalBackground, "#30203e", 236, 0)
	add(ModalRowHover, "#422951", 235, 0)
	add(ModalRowHighlight, "#512a58", 237, 0)
	add(ModalRowSelected, "#672556", 54, 4)
	add(TooltipBackground, "#100a1c", 232, 0)
	add(SettingsRowHover, "#100b20", 233, 0)
	add(SettingsRowHighlight, "#462242", 236, 0)
	add(YAMLEditorBackground, "#20152d", 235, 0)
	add(IncrementalRuleAddedBackground, "#103938", 23, 0)
	add(IncrementalRuleRemovedBackground, "#492036", 52, 0)

	add(Foreground, "#fff0fa", 255, 15)
	add(PageTitleForeground, "#ffd1df", 223, 15)
	add(PageTitleMarker, "#ff72bb", 212, 13)
	add(Muted, "#cebddb", 251, 7)
	add(Disabled, "#af9dbf", 248, 8)
	add(Border, "#a980ae", 146, 7)
	add(Divider, "#4a3151", 236, 8)
	add(TabDivider, "#472b4e", 236, 8)
	add(Accent, "#ff86c4", 213, 13)
	add(Focus, "#ffb578", 215, 11)
	add(SelectionBackground, "#642655", 54, 4)
	add(SelectEmphasis, "#91f7ef", 123, 14)
	add(HoverBackground, "#432448", 237, 0)
	add(OverviewAddressColor, "#90e9ff", 117, 14)
	add(TrafficDownloadColor, "#56e4ed", 80, 14)
	add(WebsiteSlowLatency, "#ffda83", 222, 11)
	add(Success, "#64e5bd", 85, 10)
	add(Error, "#ff8893", 217, 9)

	// Filled actions share the dark sidebar ink, including danger confirms.
	add(PrimaryButtonBackground, "#ff907d", 216, 13)
	add(ButtonPrimaryHoverBackground, "#ffbc91", 223, 11)
	add(ButtonSecondaryBackground, "#493253", 238, 0)
	add(ButtonSecondaryHoverBackground, "#584062", 239, 0)
	add(ButtonTextHoverForeground, "#ffffff", 231, 15)
	add(ButtonAccentHoverForeground, "#ffc1e8", 218, 15)
	add(ButtonHoverBackground, "#4b3059", 238, 0)
	add(ButtonSelectedBackground, "#602952", 54, 4)
	add(ButtonSelectedHoverBackground, "#71325b", 90, 4)
	add(ButtonDangerForeground, "#ffabb2", 224, 9)
	add(ButtonDangerHoverBackground, "#502238", 52, 0)
	add(ModalButtonSecondaryBackground, "#544061", 239, 0)
	add(ModalButtonSecondaryHoverBackground, "#634969", 240, 0)
	add(ModalButtonAccentBackground, "#62275b", 54, 4)
	add(ModalButtonAccentHoverBackground, "#73335e", 90, 4)
	add(ModalButtonAccentForeground, "#ffd0ef", 225, 15)

	add(ProxyNodeSelectedBackground, "#5a2351", 54, 4)
	add(ProxyCurrentMember, "#e5c9e6", 252, 15)
	add(ProxyNodeEmphasizedBlue, "#ffb5e0", 218, 13)
	add(ProxyNodeEmphasizedMeta, "#e0d6f4", 254, 7)
	add(ProxyNodeEmphasizedFast, "#92f7d9", 122, 10)
	add(ProxyNodeEmphasizedSlow, "#ffcd93", 222, 11)
	add(ProxyNodeEmphasizedError, "#ffafb8", 217, 9)
	add(SwitchOnThumb, "#97f8ea", 159, 14)
	add(CapsuleOnRail, "#ca4489", 133, 5)
	add(CapsuleOnRailHover, "#ec599d", 169, 5)
	add(CapsuleThumb, "#fff8fe", 231, 15)

	add(NoticeSlate, "#47284f", 60, 4)
	add(NoticeText, "#faf3ff", 255, 15)
	add(NoticeCheck, "#96fce3", 159, 10)
	add(NoticeWarning, "#ffdfae", 229, 11)
	add(NoticeErrorFill, "#64283e", 89, 1)
	add(NoticeErrorText, "#fff3f4", 255, 15)
	add(NoticeErrorMark, "#ffc4c7", 224, 15)
	add(NoticeIconHover, "#c4ffff", 195, 14)
	add(NoticeCancelHover, "#ffd3da", 224, 9)
}
