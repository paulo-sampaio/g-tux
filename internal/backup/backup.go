// SPDX-License-Identifier: GPL-3.0-or-later
// Package backup manages named JSON snapshots of onboard flash sectors, DPI, and g-tux.conf.
package backup

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/paulo-sampaio/g-tux/internal/hidpp"
	"github.com/paulo-sampaio/g-tux/internal/profiles"
)

var validNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// DefaultBackupDir returns ~/.config/g-tux/backups.
func DefaultBackupDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".config/g-tux/backups"
	}
	return filepath.Join(home, ".config", "g-tux", "backups")
}

// Snapshot matches the JSON snapshot schema shared with the Python CLI.
type Snapshot struct {
	SchemaVersion int                       `json:"schema_version"`
	Name          string                    `json:"name"`
	CreatedAt     string                    `json:"created_at"`
	DeviceName    string                    `json:"device_name"`
	SectorSize    int                       `json:"sector_size"`
	OnboardMode   *int                      `json:"onboard_mode"`
	ActiveProfile *int                      `json:"active_profile"`
	CurrentDPI    *int                      `json:"current_dpi"`
	Directory     []profiles.DirectoryEntry `json:"directory"`
	SectorCRCOK   map[string]bool           `json:"sector_crc_ok"`
	Sectors       map[string]string         `json:"sectors"`
	ConfigTOML    *string                   `json:"config_toml"`
}

// Summary describes a saved snapshot in ListBackups.
type Summary struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	CreatedAt  string `json:"created_at"`
	DeviceName string `json:"device_name"`
	Sectors    []int  `json:"sectors"`
	HasConfig  bool   `json:"has_config"`
}

// RestorePlan describes a planned or executed restore.
type RestorePlan struct {
	Snapshot         string  `json:"snapshot"`
	Name             string  `json:"name"`
	DryRun           bool    `json:"dry_run"`
	SectorsToRestore []int   `json:"sectors_to_restore"`
	ActiveProfile    *int    `json:"active_profile"`
	OnboardMode      *int    `json:"onboard_mode"`
	CurrentDPI       *int    `json:"current_dpi"`
	ConfigToRestore  bool    `json:"config_to_restore"`
	ConfigPath       string  `json:"config_path"`
	SafetyBackup     *string `json:"safety_backup"`
}

// SanitizeSnapshotName validates a snapshot name against path traversal.
func SanitizeSnapshotName(name string) (string, error) {
	cleaned := strings.TrimSpace(name)
	if cleaned == "" || cleaned == "." || cleaned == ".." || !validNameRe.MatchString(cleaned) {
		return "", fmt.Errorf("invalid snapshot name %q: use only letters, digits, '.', '_', '-'", name)
	}
	return cleaned, nil
}

// CreateBackup captures onboard flash sectors, active mode/profile, DPI, and g-tux.conf.
func CreateBackup(dev *hidpp.Device, devIdx byte, name, backupDir, configPath string, overwrite bool) (string, error) {
	var safeName string
	if name == "" {
		safeName = "snapshot-" + time.Now().UTC().Format("20060102T150405Z")
	} else {
		var err error
		safeName, err = SanitizeSnapshotName(name)
		if err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(backupDir, safeName+".json")
	if !overwrite {
		if _, err := os.Stat(target); err == nil {
			return "", fmt.Errorf("backup already exists: %s (pass --overwrite to replace)", target)
		}
	}

	feat8100, err := dev.GetFeature(devIdx, 0x8100)
	if err != nil {
		return "", err
	}
	if feat8100 == nil {
		return "", errors.New("OnboardProfiles (0x8100) feature not supported by device")
	}

	deviceName := "Logitech G Mouse"
	if feat0005, err := dev.GetFeature(devIdx, 0x0005); err == nil && feat0005 != nil {
		if dn, err := dev.GetDeviceName(devIdx, feat0005.Index); err == nil && dn != "" {
			deviceName = dn
		}
	}

	sectorSize, err := profiles.GetSectorSize(dev, devIdx, feat8100.Index)
	if err != nil {
		return "", err
	}
	onboardInfo, err := dev.GetOnboardInfo(devIdx, feat8100.Index)
	if err != nil {
		return "", err
	}
	dirRaw, err := profiles.ReadSector(dev, devIdx, feat8100.Index, 0, sectorSize)
	if err != nil {
		return "", err
	}
	directory := profiles.ParseDirectory(dirRaw)

	sectors := map[string]string{"0": hex.EncodeToString(dirRaw)}
	crcOK := make(map[string]bool)

	for _, entry := range directory {
		key := strconv.Itoa(entry.Sector)
		if _, seen := sectors[key]; seen {
			continue
		}
		secRaw, err := profiles.ReadSector(dev, devIdx, feat8100.Index, entry.Sector, sectorSize)
		if err != nil {
			return "", err
		}
		sectors[key] = hex.EncodeToString(secRaw)
		crcOK[key] = profiles.VerifySectorCRC(secRaw)
	}

	var currentDPI *int
	if feat2201, err := dev.GetFeature(devIdx, 0x2201); err == nil && feat2201 != nil {
		if di, err := dev.GetDPI(devIdx, feat2201.Index, 0); err == nil {
			d := di.CurrentDPI
			currentDPI = &d
		}
	}

	var configTOML *string
	if data, err := os.ReadFile(configPath); err == nil {
		s := string(data)
		configTOML = &s
	}

	modeVal := onboardInfo.CurrentMode
	profVal := onboardInfo.CurrentProfile
	snap := Snapshot{
		SchemaVersion: 1,
		Name:          safeName,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		DeviceName:    deviceName,
		SectorSize:    sectorSize,
		OnboardMode:   &modeVal,
		ActiveProfile: &profVal,
		CurrentDPI:    currentDPI,
		Directory:     directory,
		SectorCRCOK:   crcOK,
		Sectors:       sectors,
		ConfigTOML:    configTOML,
	}

	encoded, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(target, append(encoded, '\n'), 0o644); err != nil {
		return "", err
	}
	return target, nil
}

// ResolveBackupPath resolves a snapshot name or explicit .json file path.
func ResolveBackupPath(nameOrPath, backupDir string) (string, error) {
	if info, err := os.Stat(nameOrPath); err == nil && !info.IsDir() {
		return nameOrPath, nil
	}
	trimmed := strings.TrimSuffix(nameOrPath, ".json")
	safe, err := SanitizeSnapshotName(trimmed)
	if err != nil {
		return "", err
	}
	resolved := filepath.Join(backupDir, safe+".json")
	if _, err := os.Stat(resolved); err != nil {
		return "", fmt.Errorf("backup snapshot not found: %s", resolved)
	}
	return resolved, nil
}

// LoadBackup loads and validates a snapshot file, including CRC-16/CCITT of profile sectors.
func LoadBackup(path string) (Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, err
	}
	if snap.SchemaVersion != 1 || snap.SectorSize <= 0 || snap.Sectors["0"] == "" {
		return Snapshot{}, fmt.Errorf("unsupported or invalid backup schema in %s", path)
	}
	for secKey, hexVal := range snap.Sectors {
		raw, err := hex.DecodeString(hexVal)
		if err != nil {
			return Snapshot{}, fmt.Errorf("invalid hex in sector %s: %w", secKey, err)
		}
		if len(raw) != snap.SectorSize {
			return Snapshot{}, fmt.Errorf("sector %s length mismatch: expected %d, got %d", secKey, snap.SectorSize, len(raw))
		}
		if secKey != "0" && !profiles.VerifySectorCRC(raw) {
			return Snapshot{}, fmt.Errorf("CRC-16/CCITT check failed for profile sector %s", secKey)
		}
	}
	return snap, nil
}

// ListBackups returns summary metadata for all valid snapshots in backupDir, newest first.
func ListBackups(backupDir string) ([]Summary, error) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var items []Summary
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		full := filepath.Join(backupDir, entry.Name())
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		var snap Snapshot
		if err := json.Unmarshal(raw, &snap); err != nil || snap.SchemaVersion != 1 {
			continue
		}
		secs := make([]int, 0, len(snap.Sectors))
		for k := range snap.Sectors {
			if n, err := strconv.Atoi(k); err == nil {
				secs = append(secs, n)
			}
		}
		sort.Ints(secs)
		name := snap.Name
		if name == "" {
			name = strings.TrimSuffix(entry.Name(), ".json")
		}
		items = append(items, Summary{
			Name:       name,
			Path:       full,
			CreatedAt:  snap.CreatedAt,
			DeviceName: snap.DeviceName,
			Sectors:    secs,
			HasConfig:  snap.ConfigTOML != nil,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].CreatedAt > items[j].CreatedAt
	})
	return items, nil
}

// RestoreBackup validates and restores a snapshot to onboard flash and/or g-tux.conf.
func RestoreBackup(dev *hidpp.Device, devIdx byte, snapshotPath, backupDir, configPath string, skipFlash, skipConfig, dryRun bool) (RestorePlan, error) {
	snap, err := LoadBackup(snapshotPath)
	if err != nil {
		return RestorePlan{}, err
	}
	sectorIDs := make([]int, 0, len(snap.Sectors))
	for k := range snap.Sectors {
		if n, err := strconv.Atoi(k); err == nil {
			sectorIDs = append(sectorIDs, n)
		}
	}
	sort.Ints(sectorIDs)

	hasConfig := snap.ConfigTOML != nil
	plan := RestorePlan{
		Snapshot:         snapshotPath,
		Name:             snap.Name,
		DryRun:           dryRun,
		SectorsToRestore: sectorIDs,
		ActiveProfile:    snap.ActiveProfile,
		OnboardMode:      snap.OnboardMode,
		CurrentDPI:       snap.CurrentDPI,
		ConfigToRestore:  !skipConfig && hasConfig,
		ConfigPath:       configPath,
	}
	if skipFlash {
		plan.SectorsToRestore = []int{}
		plan.ActiveProfile = nil
		plan.OnboardMode = nil
		plan.CurrentDPI = nil
	}
	if dryRun {
		return plan, nil
	}

	if !skipFlash {
		if dev == nil {
			return RestorePlan{}, errors.New("hidpp device is required to restore onboard flash")
		}
		feat8100, err := dev.GetFeature(devIdx, 0x8100)
		if err != nil || feat8100 == nil {
			return RestorePlan{}, errors.New("OnboardProfiles (0x8100) feature not supported by device")
		}
		safetyName := "pre-restore-" + time.Now().UTC().Format("20060102T150405Z")
		safetyPath, err := CreateBackup(dev, devIdx, safetyName, backupDir, configPath, true)
		if err != nil {
			return RestorePlan{}, err
		}
		plan.SafetyBackup = &safetyPath

		for _, secID := range sectorIDs {
			secBytes, _ := hex.DecodeString(snap.Sectors[strconv.Itoa(secID)])
			if err := profiles.WriteSector(dev, devIdx, feat8100.Index, secID, secBytes); err != nil {
				return RestorePlan{}, err
			}
		}
		if snap.ActiveProfile != nil {
			if err := profiles.SetCurrentProfile(dev, devIdx, feat8100.Index, *snap.ActiveProfile); err != nil {
				return RestorePlan{}, err
			}
		}
		if snap.OnboardMode != nil {
			if err := profiles.SetOnboardMode(dev, devIdx, feat8100.Index, byte(*snap.OnboardMode)); err != nil {
				return RestorePlan{}, err
			}
		}
		if snap.CurrentDPI != nil && *snap.CurrentDPI > 0 {
			if feat2201, err := dev.GetFeature(devIdx, 0x2201); err == nil && feat2201 != nil {
				_ = dev.SetDPI(devIdx, feat2201.Index, *snap.CurrentDPI, 0)
			}
		}
	}

	if !skipConfig && hasConfig {
		if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
			return RestorePlan{}, err
		}
		if err := os.WriteFile(configPath, []byte(*snap.ConfigTOML), 0o644); err != nil {
			return RestorePlan{}, err
		}
	}
	return plan, nil
}
