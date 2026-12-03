//go:build windows

package desktop

// Pixel-art emotes give the pal expressions without new character art: a
// sparkle when something is saved, "!" when the copy was already saved, a
// heart when it is clicked, and drifting z's when it has been idle a while.

import (
	"image"
	"image/color"
	"math"
	"time"
)

type palEmote uint8

const (
	emoteNone palEmote = iota
	emoteSparkle
	emoteSurprise
	emoteHeart
	emoteSleep
)

var emoteArt = map[palEmote][]string{
	emoteSparkle: {
		"...#...",
		"...#...",
		"..###..",
		"#######",
		"..###..",
		"...#...",
		"...#...",
	},
	emoteSurprise: {
		"##",
		"##",
		"##",
		"##",
		"..",
		"##",
	},
	emoteHeart: {
		".##.##.",
		"#######",
		"#######",
		".#####.",
		"..###..",
		"...#...",
	},
	emoteSleep: {
		"####",
		"..#.",
		".#..",
		"####",
	},
}

var emoteColor = map[palEmote]color.NRGBA{
	emoteSparkle:  {0xFF, 0xC9, 0x3C, 0xFF},
	emoteSurprise: {0xFF, 0x5A, 0x3C, 0xFF},
	emoteHeart:    {0xFF, 0x5C, 0x7A, 0xFF},
	emoteSleep:    {0x8F, 0xA8, 0xD8, 0xFF},
}

var emoteOutline = color.NRGBA{0x22, 0x22, 0x28, 0xFF}

const (
	emoteFor   = 1600 * time.Millisecond
	palIdleFor = 4 * time.Minute
)

// drawPixelArt paints a pattern with a one-cell dark outline, matching the
// sprite's own pixel style. (x, y) is the top-left in canvas pixels.
func drawPixelArt(canvas *image.RGBA, art []string, x, y, cell float64, fill color.NRGBA, alpha float64) {
	plot := func(cx, cy int, c color.NRGBA) {
		x0, y0 := int(math.Round(x+float64(cx)*cell)), int(math.Round(y+float64(cy)*cell))
		x1, y1 := int(math.Round(x+float64(cx+1)*cell)), int(math.Round(y+float64(cy+1)*cell))
		for py := y0; py < y1; py++ {
			for px := x0; px < x1; px++ {
				if image.Pt(px, py).In(canvas.Bounds()) {
					blendPixel(canvas, px, py, c, alpha)
				}
			}
		}
	}
	filled := func(cx, cy int) bool {
		return cy >= 0 && cy < len(art) && cx >= 0 && cx < len(art[cy]) && art[cy][cx] == '#'
	}
	for cy := -1; cy <= len(art); cy++ {
		for cx := -1; cx <= 8; cx++ {
			if filled(cx, cy) {
				continue
			}
			if filled(cx-1, cy) || filled(cx+1, cy) || filled(cx, cy-1) || filled(cx, cy+1) {
				plot(cx, cy, emoteOutline)
			}
		}
	}
	for cy, row := range art {
		for cx := range row {
			if filled(cx, cy) {
				plot(cx, cy, fill)
			}
		}
	}
}

// drawEmote renders the current emote above the character's head. head is
// the top-right area of the sprite in canvas pixels.
func (p *pixelPal) drawEmote(canvas *image.RGBA, headX, headY, scale float64, now time.Time) {
	kind := p.emote
	cell := math.Max(2, math.Round(2.5*scale))
	if p.sleeping {
		// Two drifting z's, bobbing slowly.
		phase := math.Mod(now.Sub(p.sleepAt).Seconds(), 2.4) / 2.4
		for i, offset := range []float64{0, 0.5} {
			t := math.Mod(phase+offset, 1)
			size := cell * (0.7 + 0.3*float64(i))
			drawPixelArt(canvas, emoteArt[emoteSleep], headX+t*8*scale, headY-t*16*scale, size, emoteColor[emoteSleep], math.Sin(t*math.Pi))
		}
		return
	}
	if kind == emoteNone {
		return
	}
	elapsed := now.Sub(p.emoteAt)
	if elapsed < 0 || elapsed > emoteFor {
		return
	}
	u := float64(elapsed) / float64(emoteFor)
	alpha := 1.0
	if u > 0.8 {
		alpha = (1 - u) / 0.2
	}
	pop := easeOutCubic(math.Min(1, float64(elapsed)/float64(140*time.Millisecond)))
	drawPixelArt(canvas, emoteArt[kind], headX, headY-u*10*scale, cell*(0.6+0.4*pop), emoteColor[kind], alpha)
}

func (p *pixelPal) emoteActive(now time.Time) bool {
	return p.emote != emoteNone && now.Sub(p.emoteAt) < emoteFor
}
