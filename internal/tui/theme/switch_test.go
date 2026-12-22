package theme

import (
	"image/color"
	"math"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

func switchLuminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	linear := func(v uint32) float64 {
		f := float64(v) / 65535
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}

func TestSwitchColorsMaintainContrast(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		for _, palette := range []Palette{Mariana, Mist, ViceCity} {
			for _, capsule := range []bool{false, true} {
				steps := pixelSteps
				if capsule {
					steps = capsuleSteps
				}
				for _, on := range []bool{false, true} {
					rail, thumb := SwitchHoverColors(capsule, on)
					a := switchLuminance(ForegroundForProfile(lipgloss.Color(rail), profile, palette))
					b := switchLuminance(ForegroundForProfile(lipgloss.Color(thumb), profile, palette))
					if ratio := (max(a, b) + .05) / (min(a, b) + .05); ratio < 3 {
						t.Fatalf("%s palette=%d capsule=%t on=%t hover contrast=%.3f", profile, palette, capsule, on, ratio)
					}
				}
				var previous float64
				for i := 0; i <= steps; i++ {
					rail, thumb := SwitchColors(capsule, float64(i)/float64(steps))
					a := switchLuminance(ForegroundForProfile(lipgloss.Color(rail), profile, palette))
					b := switchLuminance(ForegroundForProfile(lipgloss.Color(thumb), profile, palette))
					if ratio := (max(a, b) + .05) / (min(a, b) + .05); ratio < 3 {
						t.Fatalf("%s palette=%d capsule=%t step=%d contrast=%.3f", profile, palette, capsule, i, ratio)
					}
					delta := a - previous
					if palette == Mist && capsule {
						delta = -delta // Mist's capsule rail darkens toward blue.
					}
					if i > 0 && (delta < 0 || profile == colorprofile.TrueColor && delta == 0) {
						t.Fatalf("%s palette=%d capsule=%t step=%d rail brightness: %v -> %v", profile, palette, capsule, i, previous, a)
					}
					previous = a
				}
			}
		}
	}
}
