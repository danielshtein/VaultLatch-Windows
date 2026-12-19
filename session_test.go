package main

import (
	"os"
	"strings"
	"testing"
)

func TestVaultSelection(t *testing.T) {
	for _, x := range []struct{ cfg, want string }{
		{"{}", ""},
		{"invalid", ""},
		{`{"vaults":{"1234567890abcdef":{"path":"V:/other/LockedNotes"}}}`, ""},
		{`{"vaults":{"1234567890abcdef":{"path":"V:/VaultLatch/LockedNotes "}}}`, ""},
		{`{"vaults":{"1234567890abcdef&file=other":{"path":"V:/VaultLatch/LockedNotes"}}}`, ""},
		{`{"vaults":{"1234567890abcdef":{"path":"v:/vaultlatch/lockednotes/"}}}`, "obsidian://open?vault=1234567890abcdef"},
		{`{"vaults":{"fedcba0987654321":{"path":"V:\\VaultLatch\\LockedNotes"}}}`, "obsidian://open?vault=fedcba0987654321"},
	} {
		got := vaultArgs([]byte(x.cfg), `V:\VaultLatch\LockedNotes`)
		if strings.Join(got, "") != x.want {
			t.Fatal(x, got)
		}
	}
}
func TestStorageChannel(t *testing.T) {
	ok := strings.Repeat("a", 64)
	if !validToken(ok) || validToken(ok+"b") || validToken(ok[:63]) || validToken(ok[:60]+"|cmd") {
		t.Fatal("helper token")
	}
}
func TestVolumeGuards(t *testing.T) {
	d, e := os.ReadFile("Volume.ps1")
	if e != nil {
		t.Fatal(e)
	}
	s := string(d)
	for _, cmd := range []string{"-ForceDismount", "Clear-Disk", "Remove-Partition", "Remove-Item", "Disable-BitLocker", "-AsPlainText", "Enable-BitLockerAutoUnlock"} {
		if strings.Contains(s, cmd) {
			t.Fatal(cmd)
		}
	}
	start := strings.Index(s, "if ($env:VL_DISK_OP -eq 'new')")
	end := strings.Index(s, "Locate BitLocker volume by disk and GUID")
	for _, cmd := range []string{"Initialize-Disk", "New-Partition", "Format-Volume"} {
		i := strings.Index(s, cmd)
		if start < 0 || i < start || i > end || strings.Count(s, cmd) != 1 {
			t.Fatal("outside first-run guard", cmd)
		}
	}
	for _, part := range []string{"$d.IsBoot", "$d.IsSystem", "$i.DevicePath", "$p.DiskNumber", "$d.PartitionStyle -ne 'RAW'", "Invoke-Volume Lock @{ForceDismount=$false}", "-MethodName ProtectKeyWithPassphrase", "KeyProtectorType=[uint32]8", "EncryptionMethod=[uint32]7", "IsAutoUnlockEnabled", "OpenStandardInput()", "$env:VL_EXPECTED_VOLUME", "$env:VL_DISK_OP -in @('new','retry')"} {
		if !strings.Contains(s, part) {
			t.Fatal(part)
		}
	}
}
func TestPasswordEntry(t *testing.T) {
	for _, n := range []int{1, 5, 8, 11, 12, 16, 256} {
		p := make([]byte, n*2)
		for i := 0; i < n; i++ {
			p[2*i] = 'x'
		}
		if err, _ := validatePassword(p, p, true); (err == "") != (n >= 8) {
			t.Fatalf("new password length %d", n)
		}
		if err, _ := validatePassword(p, nil, false); err != "" {
			t.Fatal(err)
		}
	}
	if err, id := validatePassword(nil, nil, true); err == "" || id != 101 {
		t.Fatal("empty accepted")
	}
	if err, id := validatePassword([]byte("aabbccddeeffgghh"), []byte("aabbccddeeffggii"), true); err == "" || id != 102 {
		t.Fatal("mismatch")
	}
	if err, _ := validatePassword(make([]byte, 514), nil, false); err == "" {
		t.Fatal("overlong")
	}
}

func TestObsidianTitle(t *testing.T) {
	for _, x := range []struct{ title, want string }{
		{"LockedNotes - Obsidian v1.8.9", "LockedNotes"},
		{"2026 - отчёт - LockedNotes - Obsidian 1.10.1", "LockedNotes"},
		{"Запись — LockedNotes — Obsidian", "LockedNotes"},
		{"LockedNotes - Work - Obsidian v1.8.9", "Work"},
		{"NotLockedNotes - Obsidian", "NotLockedNotes"},
		{"LockedNotes", ""},
		{"Obsidian", ""},
		{"LockedNotes - Not Obsidian", ""},
	} {
		if got := titleVault(x.title); got != x.want {
			t.Fatal(x, got)
		}
	}
}

func TestWindowSession(t *testing.T) {
	a, b, c := windowKey{10, 91}, windowKey{11, 91}, windowKey{12, 91}
	var w watch
	for i, all := range []windowSet{
		{a: "Work"}, {a: "Work"}, {a: "Work"},
		{a: "Work", b: "LockedNotes"}, {a: "Work", b: ""}, {a: "Work", b: "LockedNotes", c: "LockedNotes"},
		{a: "Work", c: "LockedNotes"}, {a: "Work"}, {a: "Work"}, {a: "Work", c: "LockedNotes"},
		{a: "Work"}, {a: "Work"},
	} {
		if w.update(all) {
			t.Fatal("premature lock", i)
		}
		if _, found := w.tracked[a]; found {
			t.Fatal("unrelated window")
		}
		if i >= 3 && i <= 6 && len(w.tracked) == 0 {
			t.Fatal("missed vault", i)
		}
	}
	if !w.update(windowSet{a: "Work"}) {
		t.Fatal("the Electron process and unrelated windows must not hold the volume open")
	}
}
func TestNameClash(t *testing.T) {
	setPaths(`C:\Users\User\AppData\Local`)
	old := []byte(`{"vaults":{"a":{"path":"V:/LockedNotes"},"b":{"path":"V:/VaultLatch/LockedNotes"}}}`)
	if !nameConflict([]byte(`{"vaults":{"a":{"path":"D:/LockedNotes"}}}`), true) || nameConflict(old, true) || !nameConflict(old, false) {
		t.Fatal("ambiguous vault")
	}
}
func TestFolderMigration(t *testing.T) {
	setPaths(`C:\Users\Тест 1\AppData\Local\`)
	config := []byte(`{"vaults":{"1234aaaabbbbcccc":{"path":"V:/LockedNotes"},"1234567890abcdef":{"path":"C:/Users/Тест 1/AppData/Local/VaultLatch/Mounted/LockedNotes"},"1020304050607080":{"path":"C:/Users/Тест 1/AppData/Local/VaultLatch/Mounted/VaultLatch/LockedNotes"}}}`)
	if nameConflict(config, true) || strings.Join(vaultArgs(config, vault), "") != "obsidian://open?vault=1234567890abcdef" || strings.Join(vaultArgs(config, legacy), "") != "obsidian://open?vault=1020304050607080" {
		t.Fatal("wrong mapping", vault, legacy)
	}
	if vaultArgs([]byte(`{"vaults":{"1234aaaabbbbcccc":{"path":"V:/LockedNotes"}}}`), vault) != nil {
		t.Fatal("selected old drive")
	}
}
func TestVolumeIdentity(t *testing.T) {
	good := `\\?\Volume{d42a8431-3a8b-4977-be62-c2294d060e29}\`
	if !validVolumeID(good) {
		t.Fatal("volume GUID")
	}
	for _, bad := range []string{"", good + "x", good + good, good[:len(good)-1], "V:\\", strings.Replace(good, "d42a", "----", 1), strings.Replace(good, "Volume", "share", 1)} {
		if validVolumeID(bad) {
			t.Fatal("unexpected id", bad)
		}
	}
}
func TestMountOrder(t *testing.T) {
	raw, err := os.ReadFile("Volume.ps1")
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, bad := range []string{"-NewDriveLetter", "-AssignDriveLetter", "-DriveLetter ", "V:", "Add-PartitionAccessPath", "Set-Partition"} {
		if strings.Contains(s, bad) {
			t.Fatal("drive letter command", bad)
		}
	}
	last := -1
	for _, token := range []string{"Get-VolumeIdentity", "$_.DeviceID -eq $id", "-MethodName UnlockWithPassphrase", "$result.ReturnValue -eq 2150694951", "(Invoke-Volume GetLockStatus).LockStatus -ne 0", "Invoke-Volume GetProtectionStatus", "Invoke-Volume GetEncryptionMethod", "[Console]::Out.Write($id)"} {
		i := strings.Index(s, token)
		if i < 0 || i <= last {
			t.Fatal("incorrect mount order", token)
		}
		last = i
	}
	for _, name := range []string{"main_windows.go", "ui_windows.go", "disk_windows.go", "folder_windows.go", "password_windows.go", "Volume.ps1"} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, cmd := range []string{"explorer.exe", "u(vault), nil, nil", "TerminateProcess", "taskkill", "Stop-Process", "Invoke-Item", "QueryCancelAutoPlay", "NoDriveAutoRun"} {
			if strings.Contains(string(b), cmd) {
				t.Fatal(name, cmd)
			}
		}
	}
}
