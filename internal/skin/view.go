package skin

import (
	"image"
	"image/color"
	"image/draw"
	"math"
)

const (
	Width        = 416
	Margin       = 24
	LogoSize     = 54
	FieldTop     = 112
	FieldStep    = 76
	FieldHeight  = 38
	EyeSize      = 32
	ButtonWidth  = (Width - 2*Margin - 8) / 2
	ButtonHeight = 34
	SelectWidth  = 120
	SelectHeight = 34
	SelectX      = Width - Margin - SelectWidth
	SelectID     = 301
	HintX        = Width - Margin - 150
	EyeX         = Width - Margin - EyeSize - 4
)

type Theme struct{ BG, Text, Muted, Input, Line, Focus, Action, Secondary, Error, Accent, Footer, Base uint32 }

func Palette(dark bool) Theme {
	if dark {
		return Theme{0x272727, 0xffffff, 0xc8c8c8, 0x1e1e1e, 0x4b4b4b, 0x60cdff, 0x60cdff, 0x383838, 0xff99a4, 0x002334, 0x202020, 0xa0a0a0}
	}
	return Theme{0xfafafa, 0x1a1a1a, 0x565656, 0xffffff, 0xd8d8d8, 0x0067c0, 0x0067c0, 0xffffff, 0xb10e1c, 0xffffff, 0xf2f2f2, 0x787878}
}

type Layout struct {
	Busy, New, Dark bool
	Focus           int
	Error           string
	Invalid         int
	Caps            bool
	Phase           int
}

func (l Layout) Extra() int {
	if l.New {
		return FieldStep
	}
	return 0
}
func (l Layout) Settings() int { return FieldTop + l.Extra() + FieldHeight + 32 }
func (l Layout) Bottom() int   { return l.Settings() + 78 }
func (l Layout) Height() int {
	if l.Busy {
		return 108
	}
	return l.Bottom() + ButtonHeight + 20
}
func (l Layout) Action() string {
	if l.New {
		return "Создать"
	}
	return "Разблокировать"
}

type Label struct {
	X, Y, Size, Weight int
	Text               string
	Color              uint32
}

func (l Layout) Labels() []Label {
	p := Palette(l.Dark)
	heading, sub, label := "LockedNotes", "Хранилище Obsidian", "Пароль BitLocker"
	if l.New {
		heading = "Новое хранилище"
		sub = "LockedNotes  ·  5 ГиБ"
		label = "Новый пароль BitLocker"
	}
	if l.Busy {
		if l.New {
			heading = "Создание хранилища"
			sub = "Настраиваем BitLocker"
		} else {
			heading = "Разблокировка"
			sub = "Подключаем LockedNotes"
		}
	}
	out := []Label{{88, 14, 21, 600, heading, p.Text}, {89, 43, 14, 400, sub, p.Muted}}
	if l.Busy {
		return out
	}
	out = append(out, Label{Margin, FieldTop - 26, 14, 400, label, p.Text})
	if l.New {
		out = append(out, Label{HintX, FieldTop - 25, 12, 400, "Минимум 8 символов", p.Muted}, Label{Margin, FieldTop + FieldStep - 26, 14, 400, "Повторите пароль", p.Text})
	}
	if l.Error != "" {
		out = append(out, Label{Margin, l.Settings() - 30, 13, 400, l.Error, p.Error})
	} else if l.Caps {
		out = append(out, Label{Margin, l.Settings() - 30, 13, 400, "Включён Caps Lock", p.Muted})
	}
	return append(out, Label{Margin + 30, l.Settings() - 1, 14, 600, "Автоблокировка", p.Text}, Label{Margin + 30, l.Settings() + 19, 12, 400, "При бездействии в Windows", p.Muted})
}
func RGB(c uint32) (r, g, b byte)   { return byte(c >> 16), byte(c >> 8), byte(c) }
func Area(n int, scale float64) int { return int(math.Round(float64(n) * scale)) }
func paint(im *image.RGBA, s float64, ox, oy, w, h int, f func(float64, float64) uint32) {
	for y := Area(oy, s); y < Area(oy+h, s); y++ {
		for x := Area(ox, s); x < Area(ox+w, s); x++ {
			c := f((float64(x)+.5)/s-float64(ox), (float64(y)+.5)/s-float64(oy))
			i := im.PixOffset(x, y)
			im.Pix[i], im.Pix[i+1], im.Pix[i+2] = RGB(c)
			im.Pix[i+3] = 255
		}
	}
}
func box(im *image.RGBA, s float64, x, y, w, h int, inside, line, bg uint32, thickness float64) {
	paint(im, s, x, y, w, h, func(a, b float64) uint32 {
		d := round(a-float64(w)/2, b-float64(h)/2, float64(w)/2, float64(h)/2, 4)
		return blend(bg, blend(line, inside, .5-s*(d+thickness)), .5-s*d)
	})
}
func (l Layout) Background(s float64, logo image.Image) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, Area(Width, s), Area(l.Height(), s)))
	p := Palette(l.Dark)
	fill := func(x, y, w, h int, c uint32) {
		draw.Draw(im, image.Rect(Area(x, s), Area(y, s), Area(x+w, s), Area(y+h, s)), image.NewUniform(rgbColor(c)), image.Point{}, draw.Src)
	}
	fill(0, 0, Width, l.Height(), p.BG)
	draw.Draw(im, logo.Bounds().Add(image.Pt(Area(20, s), Area(13, s))), logo, image.Point{}, draw.Over)
	if l.Busy {
		fill(Margin, 83, Width-2*Margin, 3, p.Line)
		start := (Width - 2*Margin - 92)
		x := int(float64(start) * (.5 - .5*math.Cos(float64(l.Phase)*math.Pi/24)))
		fill(Margin+x, 83, 92, 3, p.Focus)
		return im
	}
	for i := 0; i <= l.Extra(); i += FieldStep {
		id := 101 + i/FieldStep
		y := FieldTop + i
		line, thick := p.Base, 1
		if l.Focus == id {
			line, thick = p.Focus, 2
		}
		if l.Error != "" && l.Invalid == id {
			line, thick = p.Error, 2
		}
		box(im, s, Margin, y, Width-2*Margin, FieldHeight, p.Input, p.Line, p.BG, 1)
		fill(Margin+2, y+FieldHeight-thick, Width-2*Margin-4, thick, line)
	}
	paint(im, s, Margin, l.Settings()+9, 20, 20, func(a, b float64) uint32 {
		x, y := a-10, b-10
		d := math.Abs(math.Hypot(x, y) - 8.25)
		d = min(d, math.Hypot(x, y-min(0, max(-4.5, y))))
		t := min(1, max(0, (x*3.1+y*2.1)/14.02))
		d = min(d, math.Hypot(x-t*3.1, y-t*2.1))
		return blend(p.BG, p.Text, .5+s*(.77-d))
	})
	fill(0, l.Bottom()-20, Width, 1, p.Line)
	fill(0, l.Bottom()-19, Width, l.Height()-l.Bottom()+19, p.Footer)
	return im
}
func rgbColor(c uint32) color.RGBA { r, g, b := RGB(c); return color.RGBA{r, g, b, 255} }
func (l Layout) Button(s float64, id int, down, focus, shown, hover bool) *image.RGBA {
	p := Palette(l.Dark)
	if id == 201 || id == 202 {
		im := image.NewRGBA(image.Rect(0, 0, Area(EyeSize, s), Area(EyeSize, s)))
		paint(im, s, 0, 0, EyeSize, EyeSize, func(a, b float64) uint32 {
			x, y := a-16, b-16
			d := min(math.Abs(math.Hypot(x, math.Abs(y)+4.2)-9.8), math.Abs(math.Hypot(x, y)-2.5))
			if shown {
				d = min(d, math.Hypot(max(0, math.Abs(x+y)-14), x-y)*.707)
			}
			col, bg := p.Muted, p.Input
			if hover || down {
				bg = blend(bg, p.Text, .08)
			}
			if focus || down {
				col = p.Focus
			}
			if focus {
				d = min(d, math.Abs(round(x, y, 14, 14, 4)))
			}
			return blend(bg, col, .5+s*(.8-d))
		})
		return im
	}
	w, h, bg := ButtonWidth, ButtonHeight, p.Footer
	if id == SelectID {
		w, h, bg = SelectWidth, SelectHeight, p.BG
	}
	im := image.NewRGBA(image.Rect(0, 0, Area(w, s), Area(h, s)))
	fill, line := p.Secondary, p.Line
	if id == 1 {
		fill, line = p.Action, p.Action
	}
	if hover {
		if id == 1 {
			fill = blend(fill, bg, .07)
		} else {
			fill = blend(fill, p.Text, .05)
		}
	}
	if down {
		fill = blend(fill, bg, .2)
		if id != 1 {
			fill = blend(fill, p.Text, .1)
		}
	}
	thick := 1.
	if focus {
		line = p.Text
		thick = 2
	}
	box(im, s, 0, 0, w, h, fill, line, bg, thick)
	if focus && id == 1 {
		box(im, s, 2, 2, w-4, h-4, fill, bg, fill, 1)
	}
	if id == SelectID {
		paint(im, s, w-24, 10, 14, 14, func(a, b float64) uint32 {
			x, y := math.Abs(a-7), b-9
			t := min(4.5, max(0, (x-y)*.5))
			return blend(fill, p.Text, .5+s*(.77-math.Hypot(x-t, y+t)))
		})
	}
	return im
}
