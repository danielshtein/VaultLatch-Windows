package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Access the new folder by volume GUID before exposing a path to Obsidian.
// Never create an empty replacement vault on an existing image.
func createNotes(volume string) error {
	if !validVolumeID(volume) {
		return errors.New("Некорректный идентификатор тома.")
	}
	owner, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	dacl := "D:P(A;OICI;FA;;;" + owner.User.Sid.String() + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	sd, err := windows.SecurityDescriptorFromString(dacl)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	return windows.CreateDirectory(u(volume+"LockedNotes"), &sa)
}

func mountedID() (string, error) {
	if err := checkPath(filepath.Dir(mountDir)); err != nil {
		return "", err
	}
	var id [128]uint16
	if err := windows.GetVolumeNameForVolumeMountPoint(u(mountDir+"\\"), &id[0], uint32(len(id))); err != nil {
		return "", err
	}
	value := windows.UTF16ToString(id[:])
	if !validVolumeID(value) {
		return "", errors.New("Неверный идентификатор точки подключения.")
	}
	return value, nil
}
func verifyMount(expected string) error {
	id, err := mountedID()
	if err != nil {
		return err
	}
	if !strings.EqualFold(id, expected) {
		return errors.New("Папка подключения указывает на другой том.")
	}
	return nil
}
func publishVolume(id string) error {
	if !validVolumeID(id) {
		return errors.New("Некорректный путь тома.")
	}
	if err := checkPath(filepath.Dir(mountDir)); err != nil {
		return err
	}
	err := os.Mkdir(mountDir, 0700)
	if err != nil && !os.IsExist(err) {
		return err
	}
	a, err := windows.GetFileAttributes(u(mountDir))
	if err != nil {
		return err
	}
	if a&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return errors.New("Ожидалась папка Mounted.")
	}
	if a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		// A crash may leave this exact mount point behind. Never replace
		// a pre-existing link or disconnect a different volume.
		return verifyMount(id)
	}
	entries, err := os.ReadDir(mountDir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("Папка Mounted не пуста. Её содержимое оставлено без изменений.")
	}
	if err = checkPath(mountDir); err != nil {
		return err
	}
	if err = windows.SetVolumeMountPoint(u(mountDir+"\\"), u(id)); err != nil {
		return fmt.Errorf("Для подключения нужна пустая папка на NTFS · %w", err)
	}
	return nil
}
func unpublishVolume(id string) error {
	if err := verifyMount(id); err != nil {
		return err
	}
	return windows.DeleteVolumeMountPoint(u(mountDir + "\\"))
}

// The only allowed reparse point is the verified NTFS mount itself.
func checkNotesPath(path string) error {
	if path != vault && path != legacy {
		return errors.New("Неизвестный путь хранилища.")
	}
	for path != mountDir {
		a, err := windows.GetFileAttributes(u(path))
		if err != nil {
			return err
		}
		if a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || a&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return errors.New("Ожидалась обычная папка без перенаправлений.")
		}
		path = filepath.Dir(path)
	}
	return verifyMount(sessionVolume)
}

var sessionVolume string
