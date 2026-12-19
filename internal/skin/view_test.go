package skin

import "testing"

func TestLayouts(t *testing.T) {
	for _, s := range []float64{1, 1.25, 1.5, 1.75, 2, 2.25, 2.5, 3} {
		logo := Icon(Area(LogoSize, s))
		for _, l := range []Layout{{Busy: true}, {Busy: true, New: true, Dark: true}, {Focus: 101}, {New: true, Dark: true, Focus: 102}} {
			bg := l.Background(s, logo)
			if bg.Bounds().Dy() != Area(l.Height(), s) {
				t.Fatal("height")
			}
			for _, id := range []int{1, 2, 201, 202, SelectID} {
				l.Button(s, id, true, true, false, true)
			}
		}
	}
}

func TestControlsAndError(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := Palette(dark)
		for _, create := range []bool{false, true} {
			l := Layout{Dark: dark, New: create, Focus: 101}
			for _, bad := range []bool{false, true} {
				want := p.Focus
				if bad {
					l.Invalid = 101
					l.Error = "Введите пароль."
					want = p.Error
				}
				im := l.Background(1, Icon(LogoSize))
				c := im.RGBAAt(Margin+12, FieldTop+FieldHeight-1)
				if c != rgbColor(want) {
					t.Fatal("input state", c, want)
				}
				if l.Settings() < FieldTop+l.Extra()+FieldHeight+24 || l.Bottom() <= l.Settings()+SelectHeight+3 || l.Bottom()+ButtonHeight > l.Height() {
					t.Fatal("overlap")
				}
				if SelectX+SelectWidth != Width-Margin || Margin+ButtonWidth*2+8 != Width-Margin {
					t.Fatal("alignment")
				}
			}
		}
	}
}
