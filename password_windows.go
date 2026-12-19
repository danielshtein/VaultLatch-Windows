package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"vaultlatch/internal/skin"
)

var gdiDLL = windows.NewLazySystemDLL("gdi32.dll")

func gdi(n string, args ...uintptr) uintptr { r, _, _ := gdiDLL.NewProc(n).Call(args...); return r }
func darkTheme() bool {
	k, e := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer k.Close()
	v, _, e := k.GetIntegerValue("AppsUseLightTheme")
	return e == nil && v == 0
}

type rectangle struct{ Left, Top, Right, Bottom int32 }
type drawItem struct {
	Kind, ID, Index, Action, State uint32
	Window, DC                     uintptr
	Rect                           rectangle
	Data                           uintptr
}
type paintStruct struct {
	DC              uintptr
	Erase           int32
	Rect            rectangle
	Restore, Update int32
	Reserved        [32]byte
}
type bitmap struct {
	Size          uint32
	Width, Height int32
	Planes, Depth uint16
	Rest          [6]uint32
}

func colorRef(c uint32) uintptr { return uintptr(c>>16 | c&0xff00 | (c&255)<<16) }
func imageToDC(dc uintptr, im *image.RGBA) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	info := bitmap{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Depth: 32}
	pixels := im.Pix
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
	}
	var pin runtime.Pinner
	pin.Pin(&info)
	pin.Pin(&pixels[0])
	defer pin.Unpin()
	gdi("SetDIBitsToDevice", dc, 0, 0, uintptr(w), uintptr(h), 0, 0, 0, uintptr(h), ptr(&pixels[0]), ptr(&info), 0)
}

type form struct {
	skin.Layout
	win, brush uintptr
	timeout    interval
	hovered    int
	animate    bool
	scale      float64
	logo       image.Image
	fonts      map[[2]int]uintptr
	show       [2]bool
	result     []byte
	job        func() error
	completed  chan error
	jobErr     error

	aborted func() bool
}

var current *form

func (f *form) px(n int) uintptr { return uintptr(skin.Area(n, f.scale)) }
func (f *form) font(sz, weight int) uintptr {
	k := [2]int{sz, weight}
	if h := f.fonts[k]; h != 0 {
		return h
	}
	name := u("Segoe UI")
	if weight >= 600 {
		name = u("Segoe UI Semibold")
	}
	h := gdi("CreateFontW", 0-f.px(sz), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, ptr(name))
	runtime.KeepAlive(name)
	f.fonts[k] = h
	return h
}
func (f *form) text(dc uintptr, l skin.Label, center bool) {
	r := rectangle{int32(f.px(l.X)), int32(f.px(l.Y)), int32(f.px(skin.Width - 20)), int32(f.px(l.Y + l.Size + 8))}
	style := uintptr(0x20 | 0x800 | 0x8000 | 4)
	if !center && l.X == skin.HintX {
		r.Right = int32(f.px(skin.Width - skin.Margin))
		style |= 2 // DT_RIGHT
	}
	if center {
		r = rectangle{0, 0, int32(f.px(skin.ButtonWidth)), int32(f.px(skin.ButtonHeight))}
		style |= 1
	}
	var pin runtime.Pinner
	pin.Pin(&r)
	defer pin.Unpin()
	prev := gdi("SelectObject", dc, f.font(l.Size, l.Weight))
	defer gdi("SelectObject", dc, prev)
	gdi("SetBkMode", dc, 1)
	gdi("SetTextColor", dc, colorRef(l.Color))
	s := u(l.Text)
	pin.Pin(s)
	ui("DrawTextW", dc, ptr(s), ^uintptr(0), ptr(&r), style)
}
func (f *form) child(id int) uintptr { return ui("GetDlgItem", f.win, uintptr(id)) }
func (f *form) place(id, x, y, w, h int) {
	ui("SetWindowPos", f.child(id), 0, f.px(x), f.px(y), f.px(w), f.px(h), 0x14)
}
func (f *form) redraw() { ui("InvalidateRect", f.win, 0, 0) }
func (f *form) init() {
	win := f.win
	dpi := ui("GetDpiForWindow", win)
	if dpi < 96 {
		dpi = 96
	}
	f.scale = float64(dpi) / 96
	f.logo = skin.Icon(int(f.px(skin.LogoSize)))
	f.fonts = map[[2]int]uintptr{}
	palette := skin.Palette(f.Dark)
	f.brush = gdi("CreateSolidBrush", colorRef(palette.Input))
	var wr, cr rectangle
	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(&wr)
	pin.Pin(&cr)
	ui("GetWindowRect", win, ptr(&wr))
	ui("GetClientRect", win, ptr(&cr))
	dw := int(wr.Right - wr.Left - cr.Right)
	dh := int(wr.Bottom - wr.Top - cr.Bottom)
	w, h := int(f.px(skin.Width))+dw, int(f.px(f.Height()))+dh
	x, y := (int(ui("GetSystemMetrics", 0))-w)/2, (int(ui("GetSystemMetrics", 1))-h)/2
	ui("SetWindowPos", win, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x14)
	{
		mode := uint32(0)
		if f.Dark {
			mode = 1
		}
		pin.Pin(&mode)
		dwm := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
		dwm.Call(win, 20, ptr(&mode), 4)
		bg := uint32(colorRef(palette.BG))
		pin.Pin(&bg)
		dwm.Call(win, 35, ptr(&bg), 4)
	}
	ui("SendMessageW", win, 0x80, 0, icon())
	ui("SendMessageW", win, 0x80, 1, ui("LoadIconW", module(), 1))
	if f.Busy {
		ui("SetForegroundWindow", win)
		var animations uint32
		pin.Pin(&animations)
		f.animate = ui("SystemParametersInfoW", 0x1042, 0, ptr(&animations), 0) != 0 && animations != 0
		if ui("SetTimer", win, 1, 60, 0) == 0 {
			f.jobErr = errors.New("Не удалось запустить таймер окна.")
			ui("EndDialog", win, 0)
			return
		}
		go func() { f.completed <- f.job() }()
		return
	}
	for i := 0; i < 2; i++ {
		if i == 1 && !f.New {
			break
		}
		y := skin.FieldTop + i*skin.FieldStep
		edit := f.child(101 + i)
		f.place(101+i, skin.Margin+12, y+8, skin.EyeX-skin.Margin-16, 23)
		f.place(201+i, skin.EyeX, y+3, skin.EyeSize, skin.EyeSize)
		ui("SendMessageW", edit, 0x30, f.font(16, 400), 0)
		ui("SendMessageW", edit, 0xc5, 257, 0)
	}
	f.place(skin.SelectID, skin.SelectX, f.Settings()+3, skin.SelectWidth, skin.SelectHeight)
	f.place(1, skin.Margin, f.Bottom(), skin.ButtonWidth, skin.ButtonHeight)
	f.place(2, skin.Width-skin.Margin-skin.ButtonWidth, f.Bottom(), skin.ButtonWidth, skin.ButtonHeight)
	if ui("SetTimer", win, 2, 90, 0) == 0 {
		ui("EndDialog", win, 0)
		return
	}
	f.Focus = 101
	ui("SetFocus", f.child(101))
	f.redraw()
}
func (f *form) paint() {
	var ps paintStruct
	var pin runtime.Pinner
	pin.Pin(&ps)
	defer pin.Unpin()
	dc := ui("BeginPaint", f.win, ptr(&ps))
	defer ui("EndPaint", f.win, ptr(&ps))
	if f.logo == nil {
		return
	}
	mem := gdi("CreateCompatibleDC", dc)
	defer gdi("DeleteDC", mem)
	bitmap := gdi("CreateCompatibleBitmap", dc, f.px(skin.Width), f.px(f.Height()))
	defer gdi("DeleteObject", bitmap)
	old := gdi("SelectObject", mem, bitmap)
	defer gdi("SelectObject", mem, old)
	f.Caps = ui("GetKeyState", 20)&1 != 0
	imageToDC(mem, f.Background(f.scale, f.logo))
	for _, l := range f.Labels() {
		f.text(mem, l, false)
	}
	gdi("BitBlt", dc, 0, 0, f.px(skin.Width), f.px(f.Height()), mem, 0, 0, 0xcc0020)
}
func (f *form) draw(d *drawItem) {
	id := int(d.ID)
	shown := id >= 201 && id <= 202 && f.show[id-201]
	im := f.Button(f.scale, id, d.State&1 != 0, d.State&16 != 0, shown, id == f.hovered)
	imageToDC(d.DC, im)
	p := skin.Palette(f.Dark)
	if id == skin.SelectID {
		f.text(d.DC, skin.Label{X: 12, Y: 6, Size: 14, Weight: 400, Text: f.timeout.label, Color: p.Text}, false)
	}
	if id == 1 {
		f.text(d.DC, skin.Label{Size: 14, Weight: 600, Text: f.Action(), Color: p.Accent}, true)
	}
	if id == 2 {
		f.text(d.DC, skin.Label{Size: 14, Weight: 400, Text: "Отмена", Color: p.Text}, true)
	}
}
func (f *form) pickTimeout() {
	menu := timeoutMenu(f.timeout)
	if menu == 0 {
		return
	}
	defer ui("DestroyMenu", menu)
	btn := f.child(skin.SelectID)
	var r rectangle
	var pin runtime.Pinner
	pin.Pin(&r)
	defer pin.Unpin()
	if ui("GetWindowRect", btn, ptr(&r)) == 0 {
		return
	}
	cmd := ui("TrackPopupMenu", menu, 0x108, uintptr(r.Right), uintptr(r.Bottom+3), 0, f.win, 0)
	if cmd == 0 {
		return
	}
	f.timeout = selectTimeout(cmd, f.timeout)
	label := u("Автоблокировка при бездействии в Windows, " + f.timeout.label)
	ui("SetWindowTextW", btn, ptr(label))
	runtime.KeepAlive(label)
	ui("InvalidateRect", btn, 0, 0)
}
func (f *form) trackHover() {
	var pt point
	var pin runtime.Pinner
	pin.Pin(&pt)
	defer pin.Unpin()
	if ui("GetCursorPos", ptr(&pt)) == 0 {
		return
	}
	h := ui("WindowFromPoint", uintptr(uint32(pt.X))|uintptr(uint32(pt.Y))<<32)
	id := 0
	if h != 0 && ui("GetParent", h) == f.win {
		id = int(ui("GetDlgCtrlID", h))
		if id == 101 || id == 102 {
			id = 0
		}
	}
	if id == f.hovered {
		return
	}
	old := f.hovered
	f.hovered = id
	for _, i := range []int{old, id} {
		if i != 0 {
			if btn := f.child(i); btn != 0 {
				ui("InvalidateRect", btn, 0, 0)
			}
		}
	}
}
func (f *form) toggle(i int) {
	f.show[i] = !f.show[i]
	c := uintptr(0x25cf)
	label := "Показать пароль"
	if f.show[i] {
		c = 0
		label = "Скрыть пароль"
	}
	edit := f.child(101 + i)
	btn := f.child(201 + i)
	ui("SendMessageW", edit, 0xcc, c, 0)
	s := u(label)
	ui("SetWindowTextW", btn, ptr(s))
	runtime.KeepAlive(s)
	ui("InvalidateRect", edit, 0, 1)
	ui("InvalidateRect", btn, 0, 1)
	ui("SetFocus", edit)
}
func (f *form) read(id int) []byte {
	var buf [258]uint16
	defer clear(buf[:])
	var pin runtime.Pinner
	pin.Pin(&buf[0])
	defer pin.Unpin()
	n := ui("GetDlgItemTextW", f.win, uintptr(id), ptr(&buf[0]), uintptr(len(buf)))
	out := make([]byte, n*2)
	for i, c := range buf[:n] {
		binary.LittleEndian.PutUint16(out[2*i:], c)
	}
	return out
}
func (f *form) accept() {
	pw := f.read(101)
	var repeat []byte
	if f.New {
		repeat = f.read(102)
		defer clear(repeat)
	}
	reason, focus := validatePassword(pw, repeat, f.New)
	if reason != "" {
		clear(pw)
		f.Error = reason
		f.Invalid = focus
		ui("SetFocus", f.child(focus))
		ui("SendMessageW", f.child(focus), 0xb1, 0, ^uintptr(0))
		f.redraw()
		return
	}
	f.result = pw
	ui("EndDialog", f.win, 1)
}

var dialogProc = syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
	f := current
	if f == nil {
		return 0
	}
	if f.Busy {
		switch {
		case msg == 0x113 && wp == 1:
			select {
			case f.jobErr = <-f.completed:
				ui("KillTimer", hwnd, 1)
				ui("EndDialog", hwnd, 1)
			default:
				if f.animate {
					f.Phase = (f.Phase + 1) % 48
					f.redraw()
				}
			}
			return 1
		case msg == 0x10 || msg == 0x111:
			return 1
		}
	}
	switch msg {
	case 0x113:
		if wp == 2 && !f.Busy {
			f.trackHover()
			if f.Caps != (ui("GetKeyState", 20)&1 != 0) {
				f.redraw()
			}
		}
		if wp == 2 && !f.Busy && f.aborted != nil && f.aborted() {
			ui("EndMenu")
			ui("EndDialog", hwnd, 0)
			return 1
		}
	case 0x110:
		f.win = hwnd
		f.init()
		return 0
	case 0x14:
		return 1
	case 0xf:
		if f.win != 0 {
			f.paint()
			return 1
		}
	case 0x133:
		p := skin.Palette(f.Dark)
		gdi("SetBkColor", wp, colorRef(p.Input))
		gdi("SetTextColor", wp, colorRef(p.Text))
		return f.brush
	case 0x2b:
		if lp != 0 && f.logo != nil {
			item := *(**drawItem)(unsafe.Pointer(&lp))
			f.draw(item)
			return 1
		}
	case 0x111:
		id := int(wp & 65535)
		code := wp >> 16
		if id == 101 || id == 102 {
			switch code {
			case 0x100:
				f.Focus = id
			case 0x200:
				f.Focus = 0
			case 0x300:
				f.Error = ""
				f.Invalid = 0
			default:
				return 0
			}
			f.redraw()
			return 1
		}
		if code != 0 {
			return 0
		}
		switch id {
		case 1:
			f.accept()
		case 2:
			ui("EndDialog", hwnd, 0)
		case skin.SelectID:
			f.pickTimeout()
		case 201, 202:
			f.toggle(id - 201)
		}
		return 1
	case 0x10:
		ui("EndDialog", hwnd, 0)
		return 1
	}
	return 0
})

func (f *form) template() []byte {
	var b bytes.Buffer
	words := func(a ...uint16) {
		for _, x := range a {
			binary.Write(&b, binary.LittleEndian, x)
		}
	}
	dword := func(x uint32) { binary.Write(&b, binary.LittleEndian, x) }
	text := func(s string) { words(windows.StringToUTF16(s)...) }
	count := uint16(5)
	if f.New {
		count = 7
	}
	if f.Busy {
		count = 0
		dword(0x82c008c0)
	} else {
		dword(0x82c808c0)
	}
	dword(0)
	words(count, 0, 0, 240, 160, 0, 0)
	text("VaultLatch")
	words(10)
	text("Segoe UI")
	if f.Busy {
		return b.Bytes()
	}
	item := func(style uint32, id, class uint16, label string) {
		for b.Len()%4 != 0 {
			b.WriteByte(0)
		}
		dword(0x50010000 | style)
		dword(0)
		words(0, 0, 1, 1, id, 65535, class)
		text(label)
		words(0)
	}
	item(0xa0, 101, 0x81, "")
	item(0xb, 201, 0x80, "Показать пароль")
	if f.New {
		item(0xa0, 102, 0x81, "")
		item(0xb, 202, 0x80, "Показать пароль")
	}
	item(0xb, skin.SelectID, 0x80, "Автоблокировка при бездействии в Windows, "+f.timeout.label)
	item(0xb, 1, 0x80, f.Action())
	item(0xb, 2, 0x80, "Отмена")
	return b.Bytes()
}
func password(create bool, reason string, aborted func() bool) ([]byte, error) {
	f := &form{Layout: skin.Layout{New: create, Dark: darkTheme(), Error: reason, Invalid: 101}, aborted: aborted, timeout: readTimeout()}
	err := f.dialog()
	return f.result, err
}
func progress(create bool, job func() error) error {
	f := &form{Layout: skin.Layout{New: create, Dark: darkTheme(), Busy: true}, job: job, completed: make(chan error, 1)}
	err := f.dialog()
	if f.jobErr != nil {
		return f.jobErr
	}
	return err
}
func (f *form) dialog() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	current = f
	defer func() {
		current = nil
		for _, h := range f.fonts {
			gdi("DeleteObject", h)
		}
		if f.brush != 0 {
			gdi("DeleteObject", f.brush)
		}
	}()
	tpl := f.template()
	var pin runtime.Pinner
	pin.Pin(&tpl[0])
	defer pin.Unpin()
	result := ui("DialogBoxIndirectParamW", module(), ptr(&tpl[0]), 0, dialogProc, 0)
	if result == ^uintptr(0) {
		return errors.New("Не удалось открыть окно VaultLatch.")
	}
	if result != 1 {
		return canceled
	}
	return nil
}
