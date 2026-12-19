package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

var canceled = errors.New("Операция отменена.")

func processPath(h windows.Handle) string {
	var short [512]uint16
	path := short[:]
	n := uint32(len(path))
	err := windows.QueryFullProcessImageName(h, 0, &path[0], &n)
	if errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
		path = make([]uint16, 32768)
		n = uint32(len(path))
		err = windows.QueryFullProcessImageName(h, 0, &path[0], &n)
	}
	if err != nil {
		return ""
	}
	return windows.UTF16ToString(path[:n])
}
func obsidian() (string, error) {
	for _, dir := range []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"), os.Getenv("ProgramFiles")} {
		exe := filepath.Join(dir, "Obsidian", "Obsidian.exe")
		if st, e := os.Stat(exe); e == nil && st.Mode().IsRegular() {
			return exe, nil
		}
	}
	return "", errors.New("Не найден Obsidian.exe в стандартных папках установки.")
}
func config() []byte {
	raw, _ := os.ReadFile(filepath.Join(os.Getenv("APPDATA"), "obsidian", "obsidian.json"))
	return raw
}
func chooseVault() (string, error) {
	found := ""
	for _, dir := range []string{vault, legacy} {
		st, e := os.Lstat(dir)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return "", e
		}
		if e = checkNotesPath(dir); e != nil {
			return "", fmt.Errorf("Проверка %s · %w", dir, e)
		}
		if !st.IsDir() {
			return "", fmt.Errorf("Ожидалась папка %s.", dir)
		}
		if found != "" {
			return "", errors.New("Обнаружены две папки LockedNotes в образе. Автоматический выбор и объединение отменены.")
		}
		found = dir
	}
	if found == "" {
		return "", errors.New("В подключённом образе не найдена папка LockedNotes.")
	}
	d, e := os.Open(found)
	if e != nil {
		return "", e
	}
	d.Close()
	return found, nil
}

// Only the session goroutine enumerates windows. EnumWindows calls back
// synchronously. Restrict results to windows of this installation.
var snapshot windowSet
var obsidianPath string

func windowInfo(hwnd uintptr) (windowKey, string) {
	if ui("IsWindowVisible", hwnd) == 0 {
		return windowKey{}, ""
	}
	var class [64]uint16
	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(&class[0])
	if ui("GetClassNameW", hwnd, ptr(&class[0]), 64) == 0 || windows.UTF16ToString(class[:]) != "Chrome_WidgetWin_1" {
		return windowKey{}, ""
	}
	var pid uint32
	pin.Pin(&pid)
	ui("GetWindowThreadProcessId", hwnd, ptr(&pid))
	proc, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return windowKey{}, ""
	}
	defer windows.CloseHandle(proc)
	if !strings.EqualFold(processPath(proc), obsidianPath) {
		return windowKey{}, ""
	}
	var title [2048]uint16
	pin.Pin(&title[0])
	ui("GetWindowTextW", hwnd, ptr(&title[0]), 2048)
	return windowKey{hwnd, pid}, titleVault(windows.UTF16ToString(title[:]))
}

var enumVault = syscall.NewCallback(func(hwnd, l uintptr) uintptr {
	if key, name := windowInfo(hwnd); key.pid != 0 {
		snapshot[key] = name
	}
	return 1
})

func listWindows() (windowSet, error) {
	snapshot = windowSet{}
	ok, _, e := user.NewProc("EnumWindows").Call(enumVault, 0)
	if ok == 0 {
		return nil, e
	}
	return snapshot, nil
}

func run() error {
	if windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("Запускайте VaultLatch обычным двойным щелчком. Повышение прав запрашивается отдельно для диска.")
	}
	mutex, e := windows.CreateMutex(nil, false, u("Local\\VaultLatch-Session-07"))
	if e != nil {
		return errors.New("VaultLatch уже работает.")
	}
	defer windows.CloseHandle(mutex)
	exe, e := obsidian()
	if e != nil {
		return e
	}
	obsidianPath = exe
	if sameNameElsewhere(config()) {
		return errors.New("В Obsidian зарегистрировано другое хранилище LockedNotes. По заголовку окна нельзя безопасно различить два хранилища.")
	}
	requests := make(chan bool, 1)
	ended := make(chan struct{})
	defer close(ended)
	var oldLayout atomic.Bool
	stop, e := tray(func(move bool) {
		select {
		case requests <- move:
		default:
		}
	}, oldLayout.Load, ended)
	if e != nil {
		return e
	}
	defer stop()
	helper, shutdown, e := mount(requests)
	if e != nil {
		return e
	}
	defer func() {
		windows.SetEvent(shutdown)
		windows.WaitForSingleObject(helper, windows.INFINITE)
		windows.CloseHandle(shutdown)
		windows.CloseHandle(helper)
	}()
	select {
	case <-requests:
		return canceled
	default:
	}
	dir, e := chooseVault()
	if e != nil {
		return fmt.Errorf("Доступ к хранилищу от имени пользователя · %w", e)
	}
	activeMinutes.Store(readTimeout().minutes)
	defer activeMinutes.Store(0)
	oldLayout.Store(dir == legacy)
	args := vaultArgs(config(), dir)
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	if e = cmd.Start(); e != nil {
		return fmt.Errorf("Запуск Obsidian · %w", e)
	}
	// Electron may hand off the URI to an already running instance.
	go cmd.Wait()
	if len(args) == 0 {
		go message("В Obsidian выберите «Открыть папку как хранилище» и укажите\n\n"+dir+"\n\nНа открытие окна LockedNotes отведено 2 минуты.", 0x40)
	}

	var state watch
	var closing, move, warned bool
	sent := map[windowKey]bool{}
	deadline := time.Now().Add(2 * time.Minute)
	var warnAt time.Time
	var inputErrors int
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	requestLock := func(shorten bool) {
		tick.Reset(100 * time.Millisecond)
		closing = true
		move = move || shorten
		sent = map[windowKey]bool{}
		warnAt = time.Now().Add(12 * time.Second)
		warned = false
	}
	for {
		select {
		case shorten := <-requests:
			requestLock(shorten)
		case <-tick.C:
			if !closing {
				idle, err := isIdle(activeMinutes.Load())
				if err != nil {
					inputErrors++
				} else {
					inputErrors = 0
				}
				if idle || inputErrors >= 3 {
					requestLock(false)
					if inputErrors >= 3 {
						go message("Windows не сообщает время последнего ввода. Запрошена блокировка LockedNotes.", 0x30)
					}
				}
			}
		}
		code, err := windows.WaitForSingleObject(helper, 0)
		if err != nil || code == windows.WAIT_OBJECT_0 {
			return errors.New("Процесс управления VHDX завершился досрочно. Проверьте состояние тома и последние изменения.")
		}
		all, err := listWindows()
		if err != nil {
			return fmt.Errorf("Проверка окон Obsidian · %w", err)
		}
		closed := state.update(all)
		if closed || (closing && state.readyToLock(move)) {
			if move && dir == legacy {
				if !state.seen || !closed {
					return errors.New("Перенос отменён. Не удалось подтвердить закрытие окна LockedNotes.")
				}
				if sameNameElsewhere(config()) {
					return errors.New("Перенос отменён. Обнаружено другое хранилище LockedNotes.")
				}
				if err = checkNotesPath(legacy); err != nil {
					return fmt.Errorf("Проверка старой папки · %w", err)
				}
				// Same-volume rename only, never replace another directory.
				if err = windows.MoveFile(u(legacy), u(vault)); err != nil {
					return fmt.Errorf("Перенос в %s не выполнен · %w", vault, err)
				}
			}
			return nil
		}
		if closing {
			if sameNameElsewhere(config()) {
				return errors.New("Два хранилища с именем LockedNotes. Запрос закрытия окон отменён.")
			}
			for k := range state.tracked {
				if sent[k] {
					continue
				}
				key, name := windowInfo(k.handle)
				if key == k && strings.EqualFold(name, "LockedNotes") {
					sent[k] = ui("PostMessageW", k.handle, 0x10, 0, 0) != 0
				}
			}
			if !warned && time.Now().After(warnAt) {
				warned = true
				tick.Reset(time.Second)
				go message("Том остаётся открыт. Сохраните изменения и закройте окно LockedNotes.", 0x30)
			}
		}
		if !state.seen && time.Now().After(deadline) {
			return errors.New("За 2 минуты окно LockedNotes не найдено. Проверьте путь и стандартный заголовок окна Obsidian. Запрошена блокировка тома.")
		}
	}
}
func sameNameElsewhere(raw []byte) bool {
	var buf [1024]uint16
	_, err := windows.QueryDosDevice(u("V:"), &buf[0], uint32(len(buf)))
	return nameConflict(raw, errors.Is(err, windows.ERROR_FILE_NOT_FOUND))
}
func main() {
	local, lookupErr := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if lookupErr != nil || !filepath.IsAbs(local) {
		message("Не удалось определить папку LocalAppData.", 0x10)
		return
	}
	setPaths(local)
	var err error
	if len(os.Args) == 4 && os.Args[1] == "--storage" {
		parent, e := strconv.ParseUint(os.Args[2], 10, 32)
		if e != nil {
			return
		}
		err = storage(uint32(parent), os.Args[3])
	} else if len(os.Args) == 1 {
		err = run()
	} else {
		return
	}
	if err != nil && !errors.Is(err, canceled) {
		message(err.Error(), 0x10)
	}
}
