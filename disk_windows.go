package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio/vhd"
	"golang.org/x/sys/windows"
)

//go:embed Volume.ps1
var script string

func u(s string) *uint16 { return windows.StringToUTF16Ptr(s) }
func checkPath(p string) error {
	for {
		a, e := windows.GetFileAttributes(u(p))
		if e != nil {
			return e
		}
		if a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return errors.New("Ссылки и точки перенаправления запрещены.")
		}
		parent := filepath.Dir(p)
		if parent == p {
			return nil
		}
		p = parent
	}
}
func imageName() (string, error) {
	dir, e := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if e != nil {
		return "", e
	}
	dir = filepath.Join(dir, "VaultLatch")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	if e = checkPath(dir); e != nil {
		return "", e
	}
	return filepath.Join(dir, "Notes.vhdx"), nil
}
func proofName(token, id string) *uint16 {
	return u(fmt.Sprintf("Local\\VL-%s-%x", token, sha256.Sum256([]byte(strings.ToLower(id)))))
}

var policyError = errors.New("BitLocker отклонил настройку. Проверьте пароль.")
var rejected = errors.New("BitLocker не разблокировал том. Проверьте пароль и раскладку.")

func diskCommand(mode, file, number string, pw []byte, volume *string) error {
	sys, e := windows.GetSystemDirectory()
	if e != nil {
		return e
	}
	command := filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(command, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Dir = sys
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(), "VL_DISK_OP="+mode, "VL_DISK_NUMBER="+number, "VL_DISK_FILE="+file)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Env = append(cmd.Env, "VL_EXPECTED_VOLUME="+*volume)
	cmd.Stdin = bytes.NewReader(pw)
	var diag bytes.Buffer
	cmd.Stderr = &diag
	if e = cmd.Run(); e != nil {
		if mode != "open" && mode != "close" && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 24 {
			return policyError
		}
		if mode == "open" && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 23 {
			return rejected
		}
		msg := strings.TrimSpace(diag.String())
		if len(msg) > 900 {
			msg = msg[:900]
		}
		return fmt.Errorf("BitLocker · %s · %w\n%s", mode, e, strings.ToValidUTF8(msg, "?"))
	}
	if mode != "close" {
		id := strings.TrimSpace(output.String())
		if !validVolumeID(id) {
			return errors.New("Не получен идентификатор тома BitLocker.")
		}
		*volume = id
	}
	return nil
}
func event(token, kind string) *uint16 { return u("Local\\VaultLatch-" + token + "-" + kind) }
func sameUserProcess(pid uint32) (windows.Handle, error) {
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if e != nil {
		return 0, e
	}
	var t windows.Token
	if e = windows.OpenProcessToken(h, windows.TOKEN_QUERY, &t); e != nil {
		windows.CloseHandle(h)
		return 0, e
	}
	defer t.Close()
	who, e := t.GetTokenUser()
	me, e2 := windows.GetCurrentProcessToken().GetTokenUser()
	exe, _ := os.Executable()
	if e != nil || e2 != nil || !me.User.Sid.Equals(who.User.Sid) || !strings.EqualFold(processPath(h), exe) {
		windows.CloseHandle(h)
		return 0, errors.New("Подтвердите UAC под той же учётной записью администратора.")
	}
	return h, nil
}
func storage(pid uint32, token string) error {
	if !windows.GetCurrentProcessToken().IsElevated() || !validToken(token) {
		return canceled
	}
	client, e := sameUserProcess(pid)
	if e != nil {
		return fmt.Errorf("Проверка пользователя UAC · %w", e)
	}
	defer windows.CloseHandle(client)
	signal, e := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, event(token, "ready"))
	if e != nil {
		return fmt.Errorf("Открытие канала готовности · %w", e)
	}
	defer windows.CloseHandle(signal)
	stop, e := windows.OpenEvent(windows.SYNCHRONIZE, false, event(token, "stop"))
	if e != nil {
		return fmt.Errorf("Открытие канала блокировки · %w", e)
	}
	defer windows.CloseHandle(stop)
	file, e := imageName()
	if e != nil {
		return e
	}
	_, e = os.Lstat(file)
	creating := os.IsNotExist(e)
	if e != nil && !creating {
		return e
	}
	op := "open"
	if creating {
		op = "new"
	}
	aborted := func() bool {
		n, err := windows.WaitForMultipleObjects([]windows.Handle{client, stop}, false, 0)
		return err != nil || n != uint32(windows.WAIT_TIMEOUT)
	}
	if aborted() {
		return canceled
	}
	pw, e := password(creating, "", aborted)
	if e != nil {
		return e
	}
	defer func() { clear(pw) }()
	if aborted() {
		return canceled
	}
	if creating {
		// CreateVhdx never overwrites an existing file. Reopen for attachment.
		if e = vhd.CreateVhdx(file, 5, 2); e != nil {
			return fmt.Errorf("Создание Notes.vhdx · %w", e)
		}
	}
	if e = checkPath(file); e != nil {
		return fmt.Errorf("Проверка пути Notes.vhdx · %w", e)
	}
	info, e := os.Lstat(file)
	if e != nil || !info.Mode().IsRegular() {
		return errors.New("Ожидался обычный файл Notes.vhdx.")
	}
	handle, e := vhd.OpenVirtualDisk(file, vhd.VirtualDiskAccessNone, vhd.OpenVirtualDiskFlagNone)
	if e != nil {
		return fmt.Errorf("Открытие Notes.vhdx · %w", e)
	}
	defer syscall.CloseHandle(handle)
	if e = vhd.AttachVirtualDisk(handle, vhd.AttachVirtualDiskFlagNoDriveLetter, &vhd.AttachVirtualDiskParameters{Version: 1}); e != nil {
		return fmt.Errorf("Подключение VHDX · %w", e)
	}
	phys, e := vhd.GetVirtualDiskPhysicalPath(handle)
	if e != nil {
		return fmt.Errorf("Проверка номера диска · %w", e)
	}
	num := regexp.MustCompile("[0-9]+$").FindString(phys)
	if num == "" || !strings.EqualFold(phys, "\\\\.\\PhysicalDrive"+num) {
		return errors.New("Не удалось проверить диск.")
	}
	var volume string
	for {
		e = progress(creating, func() error { return diskCommand(op, file, num, pw, &volume) })
		clear(pw)
		if creating && errors.Is(e, policyError) {
			op = "retry"
			pw, e = password(true, policyError.Error(), aborted)
			if e != nil {
				return fmt.Errorf("Создание не завершено. Пустой образ остался в %s. Проверьте его и переместите перед повторной настройкой.", file)
			}
		} else if errors.Is(e, rejected) {
			pw, e = password(false, "Проверьте пароль и раскладку клавиатуры.", aborted)
		} else {
			break
		}
		if e != nil {
			return e
		}
	}
	if e != nil {
		if creating {
			return fmt.Errorf("%w\nНастройка прервана. Пустой образ сохранён в %s. Данные в него не импортировались. Проверьте его и при необходимости переименуйте перед повторной настройкой.", e, file)
		}
		return e
	}
	clear(pw)
	// From here, always try to lock the verified volume, including when
	// publishing the folder, creating the ACL or notifying the client fails.
	return serveVolume(file, num, volume, token, client, stop, signal, handle, creating)
}
func serveVolume(file, num, volume, token string, client, stop, signal windows.Handle, handle syscall.Handle, creating bool) (result error) {
	published := false
	defer func() {
		for {
			err := diskCommand("close", file, num, nil, &volume)
			if err == nil {
				break
			}
			if !published || verifyMount(volume) != nil {
				result = fmt.Errorf("Не удалось подтвердить блокировку тома · %w", err)
				return
			}
			message("Не удалось заблокировать LockedNotes. Закройте файлы хранилища и нажмите OK для повтора.\n"+err.Error(), 0x30)
		}
		if published {
			if err := unpublishVolume(volume); err != nil {
				result = errors.Join(result, fmt.Errorf("Том заблокирован. Проверьте точку подключения %s · %w", mountDir, err))
			}
		}
		if err := vhd.DetachVirtualDisk(handle); err != nil {
			result = errors.Join(result, fmt.Errorf("BitLocker заблокирован. Проверьте отключение образа · %w", err))
		}
	}()
	if creating {
		if err := createNotes(volume); err != nil {
			return fmt.Errorf("Создание LockedNotes · %w", err)
		}
	}
	if n, err := windows.WaitForMultipleObjects([]windows.Handle{client, stop}, false, 0); err != nil || n != uint32(windows.WAIT_TIMEOUT) {
		return canceled
	}
	if err := publishVolume(volume); err != nil {
		return fmt.Errorf("Подключение в %s · %w", mountDir, err)
	}
	published = true
	if err := verifyMount(volume); err != nil {
		return err
	}
	proof := proofName(token, volume)
	owner, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return e
	}
	sd, e := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + owner.User.Sid.String() + ")")
	if e != nil {
		return e
	}
	var sa windows.SecurityAttributes
	sa.Length = uint32(unsafe.Sizeof(sa))
	sa.SecurityDescriptor = sd
	guard, e := windows.CreateEvent(&sa, 1, 1, proof)
	if e != nil {
		return fmt.Errorf("Подтверждение идентификатора диска · %w", e)
	}
	defer windows.CloseHandle(guard)
	if e = windows.SetEvent(signal); e != nil {
		return fmt.Errorf("Сигнал готовности диска · %w", e)
	}
	if _, e = windows.WaitForMultipleObjects([]windows.Handle{client, stop}, false, windows.INFINITE); e != nil {
		return e
	}
	return nil
}

type shellInfo struct {
	Size, Mask                        uint32
	Owner                             uintptr
	Verb, File, Params, Directory     *uint16
	Show                              int32
	Instance, IDList, Class, ClassKey uintptr
	Hot                               uint32
	Icon                              uintptr
	Process                           windows.Handle
}

func mount(requests <-chan bool) (windows.Handle, windows.Handle, error) {
	var nonce [32]byte
	rand.Read(nonce[:])
	token := fmt.Sprintf("%x", nonce)
	ready, e := windows.CreateEvent(nil, 1, 0, event(token, "ready"))
	if e != nil {
		return 0, 0, e
	}
	defer windows.CloseHandle(ready)
	stop, e := windows.CreateEvent(nil, 1, 0, event(token, "stop"))
	if e != nil {
		return 0, 0, e
	}
	success := false
	defer func() {
		if !success {
			windows.SetEvent(stop)
			windows.CloseHandle(stop)
		}
	}()
	exe, e := os.Executable()
	if e != nil {
		return 0, 0, e
	}
	si := shellInfo{Mask: 0x40 | 0x100, Verb: u("runas"), File: u(exe), Params: u("--storage " + strconv.Itoa(os.Getpid()) + " " + token), Show: 1}
	si.Size = uint32(unsafe.Sizeof(si))
	ok, _, er := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&si)))
	if ok == 0 {
		if errors.Is(er, windows.ERROR_CANCELLED) {
			return 0, 0, canceled
		}
		return 0, 0, fmt.Errorf("Запуск управления диском через UAC · %w", er)
	}
	var n uint32
	for {
		select {
		case <-requests:
			// Includes a lock or suspend while the password prompt was up.
			windows.SetEvent(stop)
			windows.WaitForSingleObject(si.Process, windows.INFINITE)
			windows.CloseHandle(si.Process)
			return 0, 0, canceled
		default:
		}
		n, e = windows.WaitForMultipleObjects([]windows.Handle{ready, si.Process}, false, 150)
		if e != nil || n != uint32(windows.WAIT_TIMEOUT) {
			break
		}
	}
	if e != nil || n != 0 {
		windows.CloseHandle(si.Process)
		return 0, 0, canceled
	}
	id, e := mountedID()
	for attempt := 0; e != nil && attempt < 12; attempt++ {
		time.Sleep(250 * time.Millisecond)
		id, e = mountedID()
	}
	if e != nil {
		windows.CloseHandle(si.Process)
		return 0, 0, fmt.Errorf("Чтение идентификатора тома · %w", e)
	}
	proof, e := windows.OpenEvent(windows.SYNCHRONIZE, false, proofName(token, id))
	if e != nil {
		windows.CloseHandle(si.Process)
		return 0, 0, fmt.Errorf("Проверка соответствия папки подключённому образу · %w", e)
	}
	windows.CloseHandle(proof)

	sessionVolume = id
	success = true
	return si.Process, stop, nil
}
