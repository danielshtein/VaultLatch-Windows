package main

import (
	"runtime"
	"testing"
)

// Exercise the actual user32 APIs in a Windows desktop session without
// touching a vault, opening Obsidian or writing user preferences.
func TestWindowsAutolockAPI(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := isIdle(15); err != nil {
		t.Fatal(err)
	}
	class := u("STATIC")
	h := ui("CreateWindowExW", 0, ptr(class), 0, 0x80000000, 0, 0, 0, 0, 0, 0, module(), 0)
	runtime.KeepAlive(class)
	if h == 0 {
		t.Fatal("window")
	}
	defer ui("DestroyWindow", h)
	registration := ui("RegisterSuspendResumeNotification", h, 0)
	if registration == 0 {
		t.Fatal("power notifications")
	}
	defer ui("UnregisterSuspendResumeNotification", registration)
	for i, it := range intervals {
		m := timeoutMenu(it)
		if m == 0 {
			t.Fatal("popup")
		}
		if ui("GetMenuItemCount", m) != 6 {
			t.Error("menu size")
		}
		for j := range intervals {
			if (ui("GetMenuState", m, uintptr(firstTimeoutID+j), 0)&8 != 0) != (j == i) {
				t.Error("menu selection", i, j)
			}
		}
		ui("DestroyMenu", m)
	}
}
