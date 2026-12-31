package theme

import (
	"image/color"
	"math"

	"github.com/charmbracelet/x/ansi"
)

// Capsule colors use a finer ramp independent of the terminal's positioning
// resolution and the length of the track.
const (
	pixelSteps   = 8
	capsuleSteps = 32
)

var (
	pixelRail    = [pixelSteps + 1]string{0: Divider, pixelSteps: ButtonSelectedBackground}
	pixelThumb   = [pixelSteps + 1]string{0: Muted, pixelSteps: SwitchOnThumb}
	capsuleRail  = [capsuleSteps + 1]string{0: Divider, capsuleSteps: CapsuleOnRail}
	capsuleThumb = [capsuleSteps + 1]string{0: Foreground, capsuleSteps: CapsuleThumb}
)

// SwitchColors returns the rail and thumb for a position between off and on.
func SwitchColors(capsule bool, position float64) (string, string) {
	rail, thumb := pixelRail[:], pixelThumb[:]
	if capsule {
		rail, thumb = capsuleRail[:], capsuleThumb[:]
	}
	last := len(rail) - 1
	i := min(last, max(0, int(math.Round(position*float64(last)))))
	return rail[i], thumb[i]
}

// SwitchHoverColors keeps the resting track neutral when off and blue when on.
func SwitchHoverColors(capsule, on bool) (string, string) {
	if !on {
		return ButtonSecondaryHoverBackground, PageTitleForeground
	}
	if capsule {
		return CapsuleOnRailHover, ButtonTextHoverForeground
	}
	return ButtonSelectedHoverBackground, SelectEmphasis
}

func addSwitchColors(swatches map[color.RGBA]themeSwatches) {
	// Use the same nine hand-picked ANSI 256 stops at either resolution.
	type indices [pixelSteps + 1]ansi.IndexedColor
	add := func(ramp []string, dark256, light256 indices) {
		addRamp(swatches, ramp, dark256[:], light256[:])
	}

	// Directly quantizing near-neutral colors can flash saturated hues in
	// the middle of the transition, even for a fixed Mist thumb.
	add(pixelRail[:], indices{1: 238, 239, 239, 239, 240, 240, 24}, indices{1: 252, 252, 188, 188, 188, 189, 189})
	add(pixelThumb[:], indices{1: 249, 146, 146, 146, 146, 146, 117}, indices{1: 240, 240, 240, 240, 24, 24, 24})
	add(capsuleRail[:], indices{1: 239, 240, 60, 60, 60, 67, 67}, indices{1: 252, 152, 152, 110, 110, 110, 74})
	add(capsuleThumb[:], indices{1: 253, 254, 254, 254, 255, 255, 231}, indices{1: 237, 237, 237, 237, 237, 237, 237})
}
