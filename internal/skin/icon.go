// The Windows icon is rendered directly at each target size. Small variants
// have a wider arch and keyway for the taskbar and notification area.
package skin

import (
	"image"
	"image/color"
	"math"
)

func blend(a, b uint32, t float64) uint32 {
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	var n uint32
	for i := 0; i <= 16; i += 8 {
		n |= uint32(float64(a>>i&255)*(1-t)+float64(b>>i&255)*t+.5) << i
	}
	return n
}
func sq(x float64) float64 { return x * x }
func round(x, y, w, h, r float64) float64 {
	u, v := math.Abs(x)-w+r, math.Abs(y)-h+r
	return math.Sqrt(sq(max(0, u))+sq(max(0, v))) + min(0, max(u, v)) - r
}

// A single transparent silhouette for the title bar, tray and dialog.
// At 16 and 20 pixels, widen the shackle and simplify the highlights.
func pixel(x, y float64, small bool) (uint32, bool) {
	x -= 64
	w := 8.0
	if small {
		w = 10
	}
	d := math.Hypot(x, min(0, y-41)) - 29
	body := round(x, y-84, 50, 38, 15)
	if body > 0 {
		if y > 61 || math.Abs(d) > w {
			return 0, false
		}
		c := blend(0x4470a6, 0xc0eaff, (w-d)/(2*w))
		c = blend(c, 0x3072bf, max(0, (y-27)/20))
		return c, true
	}
	c := blend(0x29c3ff, 0x1446bf, (y-46)/87+(x+10)/210)
	// Layered translucent folds in the blue casing.
	c = blend(c, 0x1239ae, .36*max(0, min(1, (y-90+x*.5)/7)))
	c = blend(c, 0x51d5ff, .45*math.Exp(-sq((x+44)/46)-sq((y-52)/48)))
	c = blend(c, 0x223bc7, .55*max(0, min(1, (y-107-x*.25)/8)))
	if body > -2 {
		c = blend(c, 0xbcecff, max(0, (74-y)/64))
	}
	r := 9.4
	if small {
		r = 12
	}
	key := min(math.Hypot(x, y-78)-r, round(x, y-90, 4.2, 9, 3.8))
	if key < 0 {
		c = 0xffffff
	} else if key < 1.6 && !small {
		c = blend(c, 0x073481, .38)
	}
	return c, true
}
func Icon(n int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	s := 4
	if n < 48 {
		s = 8
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, b, a uint32
			for i := 0; i < s; i++ {
				for j := 0; j < s; j++ {
					c, ok := pixel((float64(x*s+i)+.5)*128/float64(n*s), (float64(y*s+j)+.5)*128/float64(n*s), n <= 24)
					if ok {
						r += c >> 16
						g += c >> 8 & 255
						b += c & 255
						a++
					}
				}
			}
			if a != 0 {
				img.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(255 * a / uint32(s*s))})
			}
		}
	}
	return img
}
