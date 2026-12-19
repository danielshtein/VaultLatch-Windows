package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf16"
)

var vaultID = regexp.MustCompile("^[0-9a-f]{16}$")
var tokenID = regexp.MustCompile("^[0-9a-f]{64}$")

func validToken(s string) bool { return tokenID.MatchString(s) }
func vaultArgs(raw []byte, target string) []string {
	var cfg struct {
		Vaults map[string]struct{ Path string }
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return nil
	}
	normalize := func(p string) string { return strings.TrimRight(strings.ReplaceAll(p, "/", "\\"), "\\") }
	for id, v := range cfg.Vaults {
		if vaultID.MatchString(id) && strings.EqualFold(normalize(v.Path), normalize(target)) {
			return []string{"obsidian://open?vault=" + id}
		}
	}
	return nil
}

// Count Unicode scalar values in place without retaining a plaintext string.
// Reject malformed UTF-16, including an unpaired surrogate after truncation.
func passwordLength(p []byte) int {
	n := 0
	for len(p) >= 2 {
		r := rune(binary.LittleEndian.Uint16(p))
		p = p[2:]
		if utf16.IsSurrogate(r) {
			if len(p) < 2 || utf16.DecodeRune(r, rune(binary.LittleEndian.Uint16(p))) == '\uFFFD' {
				return -1
			}
			p = p[2:]
		}
		n++
	}
	if len(p) != 0 {
		return -1
	}
	return n
}

func validatePassword(pw, confirm []byte, newVolume bool) (string, int) {
	if len(pw) == 0 {
		return "Введите пароль.", 101
	}
	if len(pw) > 512 {
		return "Пароль превышает предел в 256 единиц UTF-16.", 101
	}
	if newVolume {
		n := passwordLength(pw)
		if n < 0 {
			return "Проверьте символы пароля.", 101
		}
		if n < 8 {
			return "Пароль должен содержать не менее 8 символов.", 101
		}
	}
	if newVolume && !bytes.Equal(pw, confirm) {
		return "Пароли не совпадают.", 102
	}
	return "", 0
}

var volumePattern = regexp.MustCompile(`(?i)^\\\\\?\\Volume\{[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}\}\\$`)

func validVolumeID(id string) bool { return volumePattern.MatchString(id) }

const priorVault = `V:\LockedNotes`
const priorLegacy = `V:\VaultLatch\LockedNotes`

var mountDir, vault, legacy string

func setPaths(dataDir string) {
	mountDir = strings.TrimRight(dataDir, `\`) + `\VaultLatch\Mounted`
	vault = mountDir + `\LockedNotes`
	legacy = mountDir + `\VaultLatch\LockedNotes`
}

// Match only the vault component in standard desktop Obsidian titles.
var obsidianSuffix = regexp.MustCompile("(?i) - Obsidian( v?[0-9][0-9a-z. +_-]*)?$")

func titleVault(title string) string {
	title = strings.NewReplacer(" — ", " - ", " – ", " - ").Replace(strings.TrimSpace(title))
	suffix := obsidianSuffix.FindStringIndex(title)
	if suffix == nil {
		return ""
	}
	stem := title[:suffix[0]]
	if last := strings.LastIndex(stem, " - "); last >= 0 {
		stem = stem[last+3:]
	}
	return strings.TrimSpace(stem)
}
func nameConflict(raw []byte, oldDriveFree bool) bool {
	var cfg struct {
		Vaults map[string]struct{ Path string }
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return false
	}
	for _, v := range cfg.Vaults {
		path := strings.TrimRight(strings.ReplaceAll(v.Path, "/", "\\"), "\\")
		if oldDriveFree && (strings.EqualFold(path, priorVault) || strings.EqualFold(path, priorLegacy)) {
			continue
		}
		if strings.EqualFold(path[strings.LastIndex(path, "\\")+1:], "LockedNotes") &&
			!strings.EqualFold(path, legacy) && !strings.EqualFold(path, vault) {
			return true
		}
	}
	return false
}

type windowKey struct {
	handle uintptr
	pid    uint32
}
type windowSet map[windowKey]string
type watch struct {
	seen    bool
	absent  int
	tracked windowSet
}

// Hold a briefly untitled window across note switches. A replacement
// window gets three samples to appear before requesting a clean lock.
func (s *watch) update(all windowSet) bool {
	next := windowSet{}
	for k, name := range all {
		_, known := s.tracked[k]
		if strings.EqualFold(name, "LockedNotes") || (known && name == "") {
			next[k] = name
		}
	}
	s.tracked = next
	if len(next) > 0 {
		s.seen = true
		s.absent = 0
	} else {
		s.absent++
	}
	return s.seen && s.absent >= 3
}

// Automatic closure still needs three samples. For an explicit lock we
// check twice at the faster rate. Migration always needs the full guard.
func (s *watch) readyToLock(move bool) bool {
	if len(s.tracked) != 0 {
		return false
	}
	if !s.seen {
		return true
	}
	return !move && s.absent >= 2
}
