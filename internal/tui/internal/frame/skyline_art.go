package frame

import (
	"image/color"
	"math"
)

type duskRGB [3]float64

func (c duskRGB) rgba() color.RGBA {
	return color.RGBA{uint8(math.Round(c[0])), uint8(math.Round(c[1])), uint8(math.Round(c[2])), 255}
}

func (c duskRGB) add(other duskRGB, amount float64) duskRGB {
	for i := range c {
		c[i] += other[i] * amount
	}
	return c
}

func (c duskRGB) mix(other duskRGB, amount float64) duskRGB {
	for i := range c {
		c[i] = math.Round(c[i] + (other[i]-c[i])*amount)
	}
	return c
}

type skyDetail uint8

const (
	gradientOnly skyDetail = iota
	starsOnly
	cityLights
	insetTowers
)

// A single continuous panorama across the page. The drawing has
// its own pixel grid, independent of the terminal, labels and card layout.
func drawSkyline(detail skyDetail) *[2 * skyRows][skyCols]duskRGB {
	const h = 2 * skyRows
	art := new([h][skyCols]duskRGB)
	box := func(x, y, w, height int, ink duskRGB) {
		for row := max(0, y); row < min(h, y+height); row++ {
			for col := max(0, x); col < min(skyCols, x+w); col++ {
				art[row][col] = ink
			}
		}
	}
	if detail == gradientOnly {
		// The log tail changes frequently. Keep each scanline uniform.
		for y := range art {
			ink := duskRGB{12, 9, 26}.mix(duskRGB{52, 20, 90}, float64(y)/(h-1))
			box(0, y, skyCols, 1, ink)
		}
		return art
	}
	// Keep the windows and star field fixed across sessions and resizes.
	seed := uint32(1049)
	random := func() float64 {
		seed = 1664525*seed + 1013904223
		return float64(seed) / (1 << 32)
	}
	pick := func(n int) int { return int(random() * float64(n)) }
	glow := func(x, center, radius int) float64 {
		d := float64(x-center) / float64(radius)
		return math.Exp(-d * d)
	}
	stops := [...]struct {
		y   int
		ink duskRGB
	}{
		{0, duskRGB{22, 17, 42}}, {12, duskRGB{28, 20, 52}}, {25, duskRGB{37, 22, 61}},
		{36, duskRGB{49, 24, 66}}, {45, duskRGB{68, 27, 69}}, {54, duskRGB{82, 32, 72}}, {65, duskRGB{81, 36, 61}},
	}
	for i, b := range stops[1:] {
		a := stops[i]
		for y := a.y; y <= b.y; y++ {
			sky := a.ink.mix(b.ink, float64(y-a.y)/float64(b.y-a.y))
			haze := min(1., max(0., float64(y-12)/36))
			for x := range art[y] {
				u := x / 6 * 6
				light := glow(u, 25, 48) + .54*glow(u, 122, 26)
				art[y][x] = sky.add(duskRGB{14, 3, 2}, light*haze)
			}
		}
	}
	for _, p := range [...][2]int{
		{19, 1}, {48, 2}, {72, 4}, {108, 4}, {131, 2}, {143, 4},
		{27, 8}, {42, 20}, {49, 9}, {56, 17}, {62, 12}, {68, 7}, {92, 11}, {103, 16}, {109, 8}, {119, 13}, {139, 16},
		{26, 30}, {29, 23}, {42, 27}, {56, 32}, {61, 29}, {66, 23}, {89, 34}, {103, 26}, {124, 27}, {132, 31}, {143, 25},
	} {
		x, y := p[0], p[1]
		art[y][x] = art[y][x].add(duskRGB{25, 18, 36}, .45+random()*.65)
	}
	for _, star := range [...][2]int{{88, 2}, {37, 13}, {127, 11}} {
		x, y := star[0], star[1]
		glint := duskRGB{78, 60, 73}
		sky := art[y][x]
		box(x-1, y, 3, 1, sky.add(glint, .23))
		box(x, y-1, 1, 3, sky.add(glint, .23))
		art[y][x] = sky.add(glint, .82)
	}
	if detail == starsOnly {
		return art
	}
	for _, cloud := range [...][3]int{
		{0, 39, 21}, {11, 38, 6}, {5, 41, 24}, {54, 42, 14}, {57, 41, 8},
		{89, 39, 10}, {88, 41, 22}, {95, 40, 7}, {129, 36, 24}, {137, 35, 9},
	} {
		for x := cloud[0]; x < cloud[0]+cloud[2]; x++ {
			c := &art[cloud[1]][x]
			*c = c.add(duskRGB{8, 2, 4}, 1)
		}
	}

	// Two receding layers of low rooftops behind the lit towers.
	for layer, palette := range [...][2]duskRGB{{{48, 24, 63}, {65, 30, 71}}, {{34, 20, 53}, {46, 24, 62}}} {
		for x := -1; x < skyCols; {
			w := 3 + pick(6)
			rise := math.Round(5*glow(x, 42, 25) + 5*glow(x, 117, 27))
			top := h - 5 - pick(8) + 3*layer - int(rise)
			c := palette[0].mix(palette[1], random())
			box(x, top, w, h-top, c)
			if w > 4 && pick(3) > 0 {
				box(x+1, top-2, w-3, 2, c)
			}
			if layer == 0 {
				box(x, top, 1, h-top, c.add(duskRGB{8, 4, 6}, 1))
			}
			x += w
		}
	}
	const (
		flat = iota
		stepped
		hotel
		antenna
	)
	pink, blue, violet := duskRGB{109, 47, 91}, duskRGB{47, 75, 105}, duskRGB{92, 54, 109}
	// Leave the right-hand column of actions clear of the tallest spire.
	hotelX, towerX := 97, 136
	if detail == insetTowers {
		hotelX, towerX = 136, 96
	}
	for _, tower := range [...]struct {
		x, w, height, style int
		light               duskRGB
	}{
		{-1, 7, 14, flat, violet}, {7, 6, 11, hotel, pink}, {13, 5, 8, flat, blue}, {25, 6, 9, flat, violet},
		{27, 9, 18, stepped, blue}, {37, 8, 15, hotel, pink}, {48, 4, 10, flat, violet}, {61, 6, 9, flat, violet},
		{69, 7, 10, antenna, blue}, {81, 5, 9, flat, violet}, {89, 6, 11, flat, blue}, {hotelX, 8, 14, hotel, pink},
		{105, 4, 11, flat, blue}, {117, 9, 8, flat, violet}, {128, 7, 15, antenna, pink}, {towerX, 9, 22, stepped, blue},
		{146, 6, 14, hotel, violet}, {152, 5, 10, flat, blue},
	} {
		x, w, y := tower.x, tower.w, h-tower.height
		wall, face, light := duskRGB{25, 16, 44}, duskRGB{32, 21, 54}, tower.light
		edge := x
		if x >= skyCols/2 {
			edge = x + w - 1
		}
		box(x, y, w, h-y, wall)
		box(x+1, y+1, w-3, h-y-1, face)
		box(edge, y+1, 1, h-y-1, wall.mix(light, .28))
		windows := y + 2
		switch tower.style {
		case stepped:
			box(x+1, y-2, w-2, 2, wall)
			box(x+2, y-4, w-4, 2, wall)
			box(x+2, y-4, w-4, 1, wall.mix(light, .77))
			box(x+1, y-2, w-2, 1, wall.mix(light, .47))
			box(x+w/2, y-7, 1, 3, wall)
			box(x+w/2, y-8, 1, 1, duskRGB{140, 56, 94})
		case hotel:
			box(x+1, y-1, w-3, 1, wall)
			box(x, y+1, w, 1, wall.mix(light, .85))
			box(x, y+3, w, 1, wall.mix(light, .5))
			windows = y + 5
		case antenna:
			box(x+1, y-2, w-4, 2, wall)
			box(edge, y, 1, min(tower.height, 11), wall.mix(light, .8))
			box(x+2, y-5, 1, 3, wall)
			box(x+2, y-6, 1, 1, light)
		}
		for j := windows; j < h-2; j += 2 {
			for i := x + 1; i < x+w-1; i += 2 {
				switch r := random(); {
				case r < .095:
					box(i, j, 1, 1, face.mix(duskRGB{103, 54, 78}, .65))
				case r < .15:
					box(i, j, 1, 1, face.mix(light, .65))
				case r < .44:
					box(i, j, 1, 1, face.mix(light, .32))
				}
			}
		}
	}
	shore := duskRGB{20, 14, 38}
	for x := -1; x < skyCols; {
		height, w := 1+pick(4), 3+pick(7)
		box(x, h-height, w, height, shore)
		if pick(2) > 0 {
			box(x+1, h-height-1, w-2, 1, shore)
		}
		x += w
	}
	return art
}
