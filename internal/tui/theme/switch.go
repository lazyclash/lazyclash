package theme

import (
	"fmt"
	"image/color"
	"math"

	"charm.land/lipgloss/v2"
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

// SwitchHoverColors distinguishes the active and inactive tracks on hover.
func SwitchHoverColors(capsule, on bool) (string, string) {
	if !on {
		return ButtonSecondaryHoverBackground, PageTitleForeground
	}
	if capsule {
		return CapsuleOnRailHover, ButtonTextHoverForeground
	}
	return ButtonSelectedHoverBackground, SelectEmphasis
}

// Interpolate each palette independently. Only register intermediate colors,
// leaving the carefully selected endpoint indices and all other roles intact.
func addSwitchColors(swatches map[color.RGBA]themeSwatches) {
	// Use the same nine hand-picked ANSI 256 stops at either resolution.
	const last256 = 8
	type indices [last256 + 1]ansi.IndexedColor
	type paletteStops [paletteCount]indices
	add := func(ramp []string, stops paletteStops) {
		last := len(ramp) - 1
		from := swatches[rgba(lipgloss.Color(ramp[0]))]
		to := swatches[rgba(lipgloss.Color(ramp[last]))]
		var gradients [paletteCount][]color.Color
		for p := range gradients {
			gradients[p] = lipgloss.Blend1D(len(ramp), from[p].rgb, to[p].rgb)
			stops[p][0], stops[p][last256] = from[p].indexed, to[p].indexed
		}
		for i := 1; i < last; i++ {
			j := (i*last256 + last/2) / last
			d := rgba(gradients[Mariana][i])
			ramp[i] = fmt.Sprintf("#%02x%02x%02x", d.R, d.G, d.B)
			if _, exists := swatches[d]; !exists {
				var step themeSwatches
				for p, gradient := range gradients {
					step[p] = terminalSwatch{rgba(gradient[i]), stops[p][j], from[p].basic}
				}
				swatches[d] = step
			}
		}
	}

	// Directly quantizing near-neutral colors can flash saturated hues in
	// the middle of the transition, even for a fixed Mist thumb.
	add(pixelRail[:], paletteStops{
		Mariana:  {1: 238, 239, 239, 239, 240, 240, 24},
		Mist:     {1: 252, 252, 188, 188, 188, 189, 189},
		ViceCity: {1: 236, 236, 236, 53, 53, 53, 54},
	})
	add(pixelThumb[:], paletteStops{
		Mariana:  {1: 249, 146, 146, 146, 146, 146, 117},
		Mist:     {1: 240, 240, 240, 240, 24, 24, 24},
		ViceCity: {1: 250, 250, 251, 189, 189, 159, 159},
	})
	add(capsuleRail[:], paletteStops{
		Mariana:  {1: 239, 240, 60, 60, 60, 67, 67},
		Mist:     {1: 252, 152, 152, 110, 110, 110, 74},
		ViceCity: {1: 237, 238, 239, 60, 60, 97, 97},
	})
	add(capsuleThumb[:], paletteStops{
		Mariana:  {1: 253, 254, 254, 254, 255, 255, 231},
		Mist:     {1: 237, 237, 237, 237, 237, 237, 237},
		ViceCity: {1: 255, 255, 255, 255, 231, 231, 231},
	})
}
