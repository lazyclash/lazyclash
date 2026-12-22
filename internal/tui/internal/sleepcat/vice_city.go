package sleepcat

import "math"

// The bay uses the existing day/night clock, sleep gestures and water scanlines.
// The wordmark and cat still occupy their original foreground layers.
func (o Options) bay(p pixels, g geometry, c scenery) {
	t := (o.Daylight()*FadeSteps + 5) / 10
	blend := func(dusk, day string) string { return mix(dusk, day, t) }
	sky := [...]string{
		blend("#170f39", "#4abbe3"), blend("#45216b", "#65cfed"),
		blend("#93317f", "#87dff7"), blend("#ed538f", "#a3eaf5"),
		blend("#ff957f", "#ffdfc9"), blend("#ffce90", "#fff4d7"),
	}
	sun, rim := blend("#fff5ae", "#fffbe3"), blend("#ff6085", "#ffe387")
	if o.Indexed && !c.day {
		// The xterm cube otherwise merges the lower disc with the sky.
		rim = "#ffaf5f"
	}
	haze := blend("#ff9dce", "#fffee3")
	cy, r := o.orbY(g), g.radius
	for y, row := range p {
		step := y * (len(sky) - 1) * FadeSteps / (len(p) - 1)
		i := min(len(sky)-2, step/FadeSteps)
		bg := mix(sky[i], sky[i+1], step-i*FadeSteps)
		glow := [...]string{mix(bg, haze, 3), mix(bg, haze, 2), mix(bg, haze, 1)}
		for x := range row {
			d := (x-g.sunX)*(x-g.sunX) + (y-cy)*(y-cy)
			row[x] = bg
			for i, ink := range glow {
				if d <= (r+(i+1)*2*g.zoom)*(r+(i+1)*2*g.zoom) {
					row[x] = ink
					break
				}
			}
		}
	}
	if c.day {
		c.bright, c.soft, c.dim = "#fff7e8", "#e5f6ff", "#bedcef"
		o.clouds(p, g, c)
	} else {
		o.stars(p[:len(p)/2], g, c)
	}
	// A few bands of sky break through the lower half of the setting sun.
	for dy := -r; dy <= r; dy++ {
		if !c.day && r >= 4 && dy > 0 && dy%max(2, r/3) == 1 {
			continue
		}
		ink := mix(sun, rim, (dy+r)*FadeSteps/(2*r))
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r*(r+1) {
				p.put(g.sunX+dx, cy+dy, ink)
			}
		}
	}
	o.shoreline(p, g, scenery{
		far: blend("#ab447f", "#91b9d8"), dim: blend("#753477", "#67adca"),
		near: blend("#35205b", "#366f9b"), pine: blend("#160f32", "#123e54"),
		bright: blend("#60efdf", "#acfff4"), soft: blend("#ffd28d", "#ffe0ad"),
		snow: blend("#ff80c0", "#e2efff"), grassTop: blend("#db5aa8", "#8ce7d4"),
		grass: blend("#271542", "#235875"),
	})
}

// Draw the same stepped rooftops and palm silhouettes on land and in the
// reflection. pixels.put clips the scanlines the lake does not sample.
func (o Options) shoreline(p pixels, g geometry, c scenery) {
	w, z, base := o.Width, g.zoom, len(p)-2*g.zoom
	// A distant, low skyline leaves a clear opening under the sun.
	for x, i := 0, 0; x < w; i++ {
		width := (3 + i*3%5) * z
		h := min(base/4, (3+i*7%11)*z)
		for u := range width {
			for j := range h {
				color := c.far
				if u >= width-z || j < h/2 {
					color = c.dim
				}
				p.put(x+u, base-1-j, color)
			}
		}
		x += width
	}
	// Low, flat waterfront hotels between the taller stepped towers.
	tower := func(x, height, width int, stepped bool) {
		for j := 0; j < height; j++ {
			inset := 0
			if stepped {
				inset = max(0, 2-j/(2*z)) * z
			}
			for u := inset; u < width-inset; u++ {
				ink := c.near
				switch {
				case stepped && (j < 5*z && j%(2*z) == 0 || u == width-z && j >= 5*z):
					ink = c.snow
				case !stepped && j <= 3*z && j%(3*z) == 0:
					ink = c.bright
				case u >= width-2*z:
					ink = c.pine
				case j >= 5*z && j%(3*z) < z && u%(2*z) == z && (u/z+j/z+x)%5 < 3:
					ink = c.soft
				}
				p.put(x+u, base-height+j, ink)
			}
		}
	}
	if g.stack && g.x >= 14*z {
		tall := min(base*39/100, 24*z)
		if g.x < 30*z {
			tall = min(tall, base/4)
		}
		tower(g.x/2-2*z, tall, 8*z, true)
		tower(w-g.x*4/5-3*z, tall*3/4, 7*z, true)
		if g.x >= 30*z {
			tower(g.x*3/4-4*z, tall/2, 10*z, false)
			tower(w-g.x/3-4*z, tall*2/3, 9*z, false)
		}
	}
	for x := range w {
		p.put(x, base, c.grassTop)
		for j := base + 1; j < len(p); j++ {
			p.put(x, j, c.grass)
		}
	}
	if g.stack && g.x >= 10 {
		height := min(base*7/10, g.x)
		if w < 96*z {
			// Keep the crown below the overhanging first letter.
			height = min(height, (base-g.originY-13*z)*3/4)
		}
		palm(p, 4*z, base, 1, height, c.pine)
		if g.x >= 28*z {
			palm(p, w-4*z, base, -1, height*3/4, c.pine)
		}
	}
}

func palm(p pixels, foot, base, direction, height int, ink string) {
	// A bowed trunk narrows towards the crown.
	lean := direction * (height / 4)
	prev := foot
	for i := 0; i <= height; i++ {
		x := foot + lean*i*(2*height-i)/(height*height)
		p.put(prev, base-i, ink)
		prev = x
		for j := 0; j <= abs(foot+lean-x)/4; j++ {
			p.put(x+direction*j, base-i, ink)
		}
	}
	// Each frond has its own reach, drop and arch. Thinner tips droop
	// towards the water. Draw at half-cell resolution even at high zoom.
	r := max(5, height/3)
	fronds := [][3]int{
		{-13, 4, 5}, {-8, 9, 2}, {-5, -9, 1}, {7, -8, 2},
		{12, 6, 4}, {5, 10, 1}, {-11, -4, 3}, {13, -2, 4},
	}
	if r < 7 {
		fronds = fronds[:6]
	}
	for _, frond := range fronds {
		for i := 0; i <= 4*r; i++ {
			t := float64(i) / float64(4*r)
			scale := float64(r) / 12
			x := foot + lean + direction*int(math.Round(float64(frond[0])*t*scale))
			y := base - height + int(math.Round(t*(float64(frond[1])-4*float64(frond[2])*(1-t))*scale))
			depth := int(math.Sin(math.Pi*t) * scale * 2.3)
			for j := 0; j <= depth; j++ {
				p.put(x, y+j, ink)
			}
		}
	}
}
