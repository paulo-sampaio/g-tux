// SPDX-License-Identifier: GPL-3.0-or-later

package backup

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/paulo-sampaio/g-tux/internal/profiles"
)

var realSector1Hex = "0102002003b00440066009800cffffff" +
	"ff00ffffffffffffffffffff3c002c01" +
	"80010001800100028001000480010008" +
	"90070000800100109001000090020000" +
	"900a00009003000090040000ffffffff" +
	strings.Repeat("ff", 16*8) +
	"0f000000000000006400000f00000000" +
	"00000064000010000000000000006400" +
	"0010000000000000006400000394fb"

func writeTestSnapshot(t *testing.T, path, name string, corruptCRC bool) {
	t.Helper()
	sec0 := make([]byte, 255)
	for i := range sec0 {
		sec0[i] = 0xFF
	}
	copy(sec0, []byte{0x00, 0x01, 0x01, 0xFF, 0x00, 0x02, 0x00, 0xFF})
	sec1, _ := hex.DecodeString(realSector1Hex)
	if corruptCRC {
		sec1[len(sec1)-1] ^= 0xFF
	}
	mode, prof, dpi := 1, 1, 1200
	cfg := "[rgb]\nmode = \"solid\"\n"
	snap := Snapshot{
		SchemaVersion: 1,
		Name:          name,
		CreatedAt:     "2026-12-02T14:00:00Z",
		DeviceName:    "G502 X PLUS",
		SectorSize:    255,
		OnboardMode:   &mode,
		ActiveProfile: &prof,
		CurrentDPI:    &dpi,
		Directory:     []profiles.DirectoryEntry{{Slot: 1, Sector: 1, Enabled: true, Reserved: 0xFF}},
		Sectors:       map[string]string{"0": hex.EncodeToString(sec0), "1": hex.EncodeToString(sec1)},
		ConfigTOML:    &cfg,
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSanitizeSnapshotName(t *testing.T) {
	if got, err := SanitizeSnapshotName("factory-1.0"); err != nil || got != "factory-1.0" {
		t.Fatalf("unexpected sanitize result: %q %v", got, err)
	}
	for _, bad := range []string{"", ".", "..", "../evil", "a/b", "a\\b", "bad name"} {
		if _, err := SanitizeSnapshotName(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestLoadBackupRejectsCorruptCRC(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "bad.json")
	writeTestSnapshot(t, p, "bad", true)
	if _, err := LoadBackup(p); err == nil {
		t.Fatal("expected LoadBackup to reject corrupt CRC")
	}
}

func TestListAndRestoreDryRunAndSkipFlash(t *testing.T) {
	tmp := t.TempDir()
	bdir := filepath.Join(tmp, "backups")
	if err := os.MkdirAll(bdir, 0o755); err != nil {
		t.Fatal(err)
	}
	snapPath := filepath.Join(bdir, "good.json")
	writeTestSnapshot(t, snapPath, "good", false)
	cfgPath := filepath.Join(tmp, "g-tux.conf")

	listed, err := ListBackups(bdir)
	if err != nil || len(listed) != 1 || listed[0].Name != "good" {
		t.Fatalf("unexpected ListBackups: %+v err=%v", listed, err)
	}

	dry, err := RestoreBackup(nil, 1, snapPath, bdir, cfgPath, false, false, true)
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if !dry.DryRun || !slices.Equal(dry.SectorsToRestore, []int{0, 1}) {
		t.Fatalf("unexpected dry-run plan: %+v", dry)
	}
	if _, err := os.Stat(cfgPath); err == nil {
		t.Fatal("dry-run should not write config file")
	}

	res, err := RestoreBackup(nil, 1, snapPath, bdir, cfgPath, true, false, false)
	if err != nil {
		t.Fatalf("skip-flash restore failed: %v", err)
	}
	if len(res.SectorsToRestore) != 0 {
		t.Fatalf("expected no sectors restored on skipFlash, got %v", res.SectorsToRestore)
	}
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil || !strings.Contains(string(cfgBytes), `mode = "solid"`) {
		t.Fatalf("expected restored config file, got %q err=%v", string(cfgBytes), err)
	}
}
