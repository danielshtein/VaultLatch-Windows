package main

import (
	"errors"
	"golang.org/x/sys/windows/registry"
	"runtime"
	"unsafe"
)

const settingsKey = `Software\VaultLatch`
const idleValue = "IdleMinutes"
const firstTimeoutID = 10

func readTimeout() interval {
	k, err := registry.OpenKey(registry.CURRENT_USER, settingsKey, registry.QUERY_VALUE)
	if err != nil {
		return timeoutFor(0)
	}
	defer k.Close()
	v, kind, err := k.GetIntegerValue(idleValue)
	if err != nil || kind != registry.DWORD {
		return timeoutFor(0)
	}
	return timeoutFor(v)
}
func writeTimeout(it interval) error {
	if timeoutFor(uint64(it.minutes)) != it {
		return errors.New("Недопустимый интервал.")
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, settingsKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetDWordValue(idleValue, it.minutes)
}
func selectTimeout(cmd uintptr, previous interval) interval {
	if cmd < firstTimeoutID || cmd >= firstTimeoutID+uintptr(len(intervals)) {
		return previous
	}
	it := intervals[cmd-firstTimeoutID]
	if err := writeTimeout(it); err != nil {
		message("Не удалось сохранить время автоблокировки. Прежняя настройка сохранена.\n"+err.Error(), 0x30)
		return previous
	}
	return it
}
func appendItem(menu, flags, id uintptr, label string) bool {
	p := u(label)
	ok := ui("AppendMenuW", menu, flags, id, ptr(p))
	runtime.KeepAlive(p)
	return ok != 0
}
func timeoutMenu(selected interval) uintptr {
	m := ui("CreatePopupMenu")
	if m == 0 {
		return 0
	}
	var checked uintptr
	for i, it := range intervals {
		id := uintptr(firstTimeoutID + i)
		if !appendItem(m, 0, id, it.label) {
			ui("DestroyMenu", m)
			return 0
		}
		if it == selected {
			checked = id
		}
	}
	ui("CheckMenuRadioItem", m, firstTimeoutID, firstTimeoutID+uintptr(len(intervals))-1, checked, 0)
	return m
}

var getLastInput = user.NewProc("GetLastInputInfo")
var ticks = kernel.NewProc("GetTickCount64")

func isIdle(minutes uint32) (bool, error) {
	var last struct{ size, time uint32 }
	last.size = uint32(unsafe.Sizeof(last))
	ok, _, err := getLastInput.Call(uintptr(unsafe.Pointer(&last)))
	if ok == 0 {
		return false, err
	}
	now, _, _ := ticks.Call()
	return idleExpired(uint32(now), last.time, minutes), nil
}
