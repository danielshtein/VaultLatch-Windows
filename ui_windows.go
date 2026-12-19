package main

import (
	"errors"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var user = windows.NewLazySystemDLL("user32.dll")
var kernel = windows.NewLazySystemDLL("kernel32.dll")

func ui(name string, args ...uintptr) uintptr { r, _, _ := user.NewProc(name).Call(args...); return r }
func ptr[T any](p *T) uintptr                 { return uintptr(unsafe.Pointer(p)) }
func message(text string, style uintptr) uintptr {
	t, c := u(text), u("VaultLatch · Windows")
	var pin runtime.Pinner
	pin.Pin(t)
	pin.Pin(c)
	defer pin.Unpin()
	r := ui("MessageBoxW", 0, ptr(t), ptr(c), style|0x10000|0x40000)
	runtime.KeepAlive(t)
	runtime.KeepAlive(c)
	return r
}
func module() uintptr { r, _, _ := kernel.NewProc("GetModuleHandleW").Call(0); return r }
func icon() uintptr {
	n := ui("GetSystemMetrics", 49)
	return ui("LoadImageW", module(), 1, 1, n, n, 0x8000)
}

type point struct{ X, Y int32 }
type msgT struct {
	HWND    uintptr
	Msg     uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}
type notifyIcon struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, Mask         uint32
	Info                [256]uint16
	Timeout             uint32
	Title               [64]uint16
	InfoFlags           uint32
	GUID                windows.GUID
	Balloon             uintptr
}

var shell = windows.NewLazySystemDLL("shell32.dll")
var wts = windows.NewLazySystemDLL("wtsapi32.dll")
var askClose func(bool)
var legacyMenu func() bool
var oldProc uintptr

// Zero until the elevated dialog has finished choosing the initial timeout.
var activeMinutes atomic.Uint32
var sessionEnded <-chan struct{}

var trayProc = syscall.NewCallback(func(h, m, w, l uintptr) uintptr {
	switch m {
	case 0x8001:
		if l == 0x205 || l == 0x202 {
			menu := ui("CreatePopupMenu")
			appendItem(menu, 0, 1, "Заблокировать LockedNotes")
			ui("AppendMenuW", menu, 0x800, 0, 0)
			if minutes := activeMinutes.Load(); minutes != 0 {
				it := timeoutFor(uint64(minutes))
				if sub := timeoutMenu(it); sub != 0 && !appendItem(menu, 0x10, sub, "Автоблокировка · "+it.label) {
					ui("DestroyMenu", sub)
				}
			}
			appendItem(menu, 0, 2, "Управление BitLocker…")
			if legacyMenu() {
				appendItem(menu, 0, 3, "Переместить LockedNotes в корень тома…")
			}
			var pt point
			var pin runtime.Pinner
			pin.Pin(&pt)
			defer pin.Unpin()
			ui("GetCursorPos", ptr(&pt))
			ui("SetForegroundWindow", h)
			cmd := ui("TrackPopupMenu", menu, 0x102, uintptr(pt.X), uintptr(pt.Y), 0, h, 0)
			ui("DestroyMenu", menu)
			if cmd >= firstTimeoutID {
				it := selectTimeout(cmd, timeoutFor(uint64(activeMinutes.Load())))
				activeMinutes.Store(it.minutes)
				return 0
			}
			switch cmd {
			case 1:
				askClose(false)
			case 3:
				go func() {
					if message("Закрыть окно LockedNotes, перенести папку из\n"+legacy+"\nв "+vault+" и заблокировать диск?\n\nДождитесь завершения Sync. При следующем открытии выберите новый путь в Obsidian. Настройки Obsidian автоматически не меняются.", 0x124) == 6 {
						askClose(true)
					}
				}()
			case 2:
				sys, err := windows.GetSystemDirectory()
				if err == nil {
					err = windows.ShellExecute(0, nil, u(sys+"\\control.exe"), u("/name Microsoft.BitLockerDriveEncryption"), nil, 1)
				}
				if err != nil {
					go message(err.Error(), 0x10)
				}
			}
		}
		return 0
	case 0x02B1:
		if w == 7 || w == 2 || w == 4 {
			askClose(false)
		}
		return 0
	case 0x218: // WM_POWERBROADCAST
		if lockOnPower(w) {
			askClose(false)
			// Bound the suspend handler. The main goroutine and the storage
			// process continue independently if Windows suspends them.
			if w == suspend && activeMinutes.Load() != 0 {
				select {
				case <-sessionEnded:
				case <-time.After(1500 * time.Millisecond):
				}
			}
		}
		return 1
	case 0x11:
		askClose(false)
		return 1
	case 0x10:
		askClose(false)
		return 0
	case 0x8002:
		ui("PostQuitMessage", 0)
		return 0
	}
	return ui("CallWindowProcW", oldProc, h, m, w, l)
})

func tray(closeApp func(bool), showLegacy func() bool, ended <-chan struct{}) (func(), error) {
	ready := make(chan uintptr, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		class := u("STATIC")
		h := ui("CreateWindowExW", 0, ptr(class), 0, 0x80000000, 0, 0, 0, 0, 0, 0, module(), 0)
		runtime.KeepAlive(class)
		if h == 0 {
			ready <- 0
			return
		}
		defer ui("DestroyWindow", h)
		askClose = closeApp
		legacyMenu = showLegacy
		sessionEnded = ended
		oldProc = ui("SetWindowLongPtrW", h, ^uintptr(3), trayProc)
		if oldProc == 0 {
			ready <- 0
			return
		}
		registered, _, _ := wts.NewProc("WTSRegisterSessionNotification").Call(h, 0)
		if registered == 0 {
			ready <- 0
			return
		}
		defer wts.NewProc("WTSUnRegisterSessionNotification").Call(h)
		subscription := ui("RegisterSuspendResumeNotification", h, 0)
		if subscription == 0 {
			ready <- 0
			return
		}
		defer ui("UnregisterSuspendResumeNotification", subscription)
		n := notifyIcon{Window: h, ID: 1, Flags: 7, Callback: 0x8001, Icon: icon()}
		n.Size = uint32(unsafe.Sizeof(n))
		copy(n.Tip[:], windows.StringToUTF16("VaultLatch · LockedNotes"))
		var pin runtime.Pinner
		pin.Pin(&n)
		defer pin.Unpin()
		notify := shell.NewProc("Shell_NotifyIconW")
		ok, _, _ := notify.Call(0, ptr(&n))
		if ok == 0 {
			ready <- 0
			return
		}
		defer notify.Call(2, ptr(&n))
		ready <- h
		var m msgT
		pin.Pin(&m)
		for int32(ui("GetMessageW", ptr(&m), 0, 0, 0)) > 0 {
			ui("TranslateMessage", ptr(&m))
			ui("DispatchMessageW", ptr(&m))
		}
	}()
	h := <-ready
	if h == 0 {
		return nil, errors.New("Не удалось создать значок или подписаться на события сеанса и питания Windows.")
	}
	return func() { ui("PostMessageW", h, 0x8002, 0, 0) }, nil
}
