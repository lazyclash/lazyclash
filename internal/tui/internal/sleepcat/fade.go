package sleepcat

import (
	"fmt"

	"charm.land/lipgloss/v2"
)

// FadeSteps is the opacity scale for the first-start exit and colour blends.
const FadeSteps = 16

// Background also colours the margins and footer of the standalone page.
func (o Options) Background() string {
	return [...]string{
		"#070b1c", "#171937", "#2c204a", "#412955", "#5e3a60", "#855471",
		"#b78291", "#deb6ae", "#f5d9cf", "#f1eced", "#eff6ff",
	}[o.Daylight()]
}

func mix(from, to string, amount int) string {
	if amount <= 0 || from == to {
		return from
	}
	if amount >= FadeSteps {
		return to
	}
	r, g, b, _ := lipgloss.Color(from).RGBA()
	tr, tg, tb, _ := lipgloss.Color(to).RGBA()
	channel := func(a, b uint32) int {
		return (int(a>>8)*(FadeSteps-amount) + int(b>>8)*amount + FadeSteps/2) / FadeSteps
	}
	return fmt.Sprintf("#%02x%02x%02x", channel(r, tr), channel(g, tg), channel(b, tb))
}

// Mix once per palette entry. During the first-start exit, the mountains
// fade before the lights, then the foreground follows.
func (p pixels) fade(bg string, amount int, lights ...string) {
	if amount <= 0 {
		return
	}
	if amount >= FadeSteps {
		for _, row := range p {
			for x := range row {
				row[x] = bg
			}
		}
		return
	}
	palette := make(map[string]string, 48)
	if len(lights) > 0 {
		for _, ink := range lights {
			palette[ink] = mix(ink, bg, max(0, 2*amount-FadeSteps))
		}
		amount = amount * 4 / 3
	}
	for _, row := range p {
		for x, ink := range row {
			shade, ok := palette[ink]
			if !ok {
				shade = mix(ink, bg, amount)
				palette[ink] = shade
			}
			row[x] = shade
		}
	}
}

func (o Options) sky(p pixels, g geometry, c scenery) {
	if o.ExitTo == "" || o.Fade < FadeSteps {
		o.landscape(p, g, c)
	}
	if o.ExitTo != "" && o.Fade > 0 {
		p.fade(o.ExitTo, o.Fade, c.bright, c.soft, c.dim, c.disc, c.rim)
	}
	if g.stack && o.Pet != 0 && o.Phase != Awake {
		o.heart(p, g)
	}
}
