package main

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestUnicodeMinimum(t *testing.T) {
	for _, tc := range []struct {
		s      string
		accept bool
	}{
		{"шесть7я", false}, {"пароль12", true}, {"123456🔐", false}, {"1234567🔐", true}, {"🔐🔐🔐🔐", false},
	} {
		var p []byte
		for _, u := range utf16.Encode([]rune(tc.s)) {
			p = binary.LittleEndian.AppendUint16(p, u)
		}
		if reason, _ := validatePassword(p, p, true); (reason == "") != tc.accept {
			t.Fatal(tc.s, reason)
		}
		if reason, _ := validatePassword(p, nil, false); reason != "" {
			t.Fatal("old passwords must work", reason)
		}
	}
}
func TestTimeoutSelection(t *testing.T) {
	if len(intervals) != 6 {
		t.Fatal(intervals)
	}
	for i, m := range []uint32{10, 15, 30, 60, 300, 720} {
		if intervals[i].minutes != m || timeoutFor(uint64(m)) != intervals[i] || intervals[i].label == "" {
			t.Fatal(m)
		}
		now := uint32(1000)
		for _, dt := range []uint32{0, m*60000 - 1, m * 60000, m*60000 + 1} {
			if idleExpired(now, now-dt, m) != (dt >= m*60000) {
				t.Fatal("tick wrap", m, dt)
			}
		}
	}
	for _, m := range []uint64{0, 1, 16, 721, 1<<32 + 720} {
		if timeoutFor(m).minutes != 15 {
			t.Fatal(m)
		}
	}
}
func TestPowerEvents(t *testing.T) {
	for _, event := range []uintptr{4, 7, 18} {
		if !lockOnPower(event) {
			t.Fatal(event)
		}
	}
	for _, event := range []uintptr{0, 10, 0x8013} {
		if lockOnPower(event) {
			t.Fatal(event)
		}
	}
}

func TestCloseWithOtherVaultOpen(t *testing.T) {
	var s watch
	target, other := windowKey{44, 8}, windowKey{45, 8}
	both := windowSet{target: "LockedNotes", other: "Work"}
	rest := windowSet{other: "Work"}
	for _, windows := range []windowSet{both, {target: "", other: "Work"}, both, rest, both, rest} {
		if s.update(windows) || s.readyToLock(false) {
			t.Fatal("closed early")
		}
	}
	if s.update(rest) || !s.readyToLock(false) || s.readyToLock(true) {
		t.Fatal("explicit close or migration guard")
	}
	if !s.update(rest) {
		t.Fatal("normal close")
	}
	if _, ok := s.tracked[other]; ok {
		t.Fatal("other vault selected")
	}
}

func TestMalformedNewPassword(t *testing.T) {
	for _, tail := range [][]byte{{1}, {0, 0xd8}, {0, 0xdc, 0, 0xd8}} {
		p := append(make([]byte, 16), tail...)
		if reason, id := validatePassword(p, p, true); reason == "" || id != 101 {
			t.Fatal("missing validation")
		}
	}
}
