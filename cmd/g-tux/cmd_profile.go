// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/paulo-sampaio/g-tux/internal/backup"
	"github.com/paulo-sampaio/g-tux/internal/config"
	"github.com/paulo-sampaio/g-tux/internal/devices"
	"github.com/paulo-sampaio/g-tux/internal/hidpp"
	"github.com/paulo-sampaio/g-tux/internal/profiles"
)

func resolveProfileLayout(dev *hidpp.Device, devIdx, feat8100 byte, usbPID string) (profiles.ProfileDescription, profiles.ProfileLayout, error) {
	desc, err := profiles.GetDescription(dev, devIdx, feat8100)
	if err != nil {
		return profiles.ProfileDescription{}, profiles.ProfileLayout{}, err
	}
	var devName string
	var wpid uint16
	if f0005, err := dev.GetFeature(devIdx, 0x0005); err == nil && f0005 != nil {
		devName, _ = dev.GetDeviceName(devIdx, f0005.Index)
	}
	if f0003, err := dev.GetFeature(devIdx, 0x0003); err == nil && f0003 != nil {
		if fw, err := dev.GetFirmwareInfo(devIdx, f0003.Index); err == nil {
			wpid = hidpp.WirelessPID(fw)
		}
	}
	spec := devices.Lookup(devName, usbPID, wpid, desc.ButtonCount)
	layout := profiles.LayoutForFormat(desc.ProfileFormatID, spec.ButtonNames)
	return desc, layout, nil
}

func applyProfileRemaps(
	dev *hidpp.Device,
	devIdx, featIdx byte,
	usbPID string,
	slot int,
	primary, gshift map[string]string,
	backupDir, cfgPath string,
	dryRun, yes bool,
) error {
	if slot < 1 || slot > 5 {
		return fmt.Errorf("slot must be 1..5, got %d", slot)
	}
	if len(primary) == 0 && len(gshift) == 0 {
		return errors.New("no button remaps specified")
	}
	desc, layout, err := resolveProfileLayout(dev, devIdx, featIdx, usbPID)
	if err != nil {
		return err
	}
	sectorSize := desc.SectorSize
	dirRaw, err := profiles.ReadSector(dev, devIdx, featIdx, 0, sectorSize)
	if err != nil {
		return err
	}
	secID := slot
	for _, e := range profiles.ParseDirectory(dirRaw) {
		if e.Slot == slot {
			secID = e.Sector
			break
		}
	}
	raw, err := profiles.ReadSector(dev, devIdx, featIdx, secID, sectorSize)
	if err != nil {
		return err
	}
	if !profiles.VerifySectorCRC(raw) {
		return fmt.Errorf("existing Profile %d (sector %d) failed CRC-16/CCITT check; aborting", slot, secID)
	}
	oldProf, err := profiles.ParseProfileSectorWithLayout(raw, slot, layout)
	if err != nil {
		return err
	}
	patched, err := profiles.PatchProfileSectorWithLayout(raw, layout, primary, gshift)
	if err != nil {
		return err
	}
	newProf, err := profiles.ParseProfileSectorWithLayout(patched, slot, layout)
	if err != nil {
		return err
	}

	oldCRC := binary.BigEndian.Uint16(raw[len(raw)-2:])
	newCRC := binary.BigEndian.Uint16(patched[len(patched)-2:])
	fmt.Printf("Profile %d (sector %d, format %d) remap plan (CRC 0x%04X -> 0x%04X):\n", slot, secID, layout.FormatID, oldCRC, newCRC)
	for _, name := range layout.ButtonNames {
		if _, ok := primary[strings.ToLower(name)]; ok || oldProf.Buttons[name] != newProf.Buttons[name] {
			fmt.Printf("  [primary] %-14s %s -> %s\n", name, oldProf.Buttons[name], newProf.Buttons[name])
		}
		if _, ok := gshift[strings.ToLower(name)]; ok || oldProf.GShiftButtons[name] != newProf.GShiftButtons[name] {
			fmt.Printf("  [gshift]  %-14s %s -> %s\n", name, oldProf.GShiftButtons[name], newProf.GShiftButtons[name])
		}
	}

	if dryRun || !yes {
		if slot == 1 {
			fmt.Println("Note: Profile 1 is your stock profile (use --slot 2 to keep Profile 1 untouched).")
		}
		if !dryRun && !yes {
			return &exitError{
				code: 1,
				msg:  "Pass --yes to flash onboard memory (a pre-remap safety backup will be created first).",
			}
		}
		return nil
	}

	safetyName := "pre-remap-" + time.Now().UTC().Format("20060102T150405Z")
	safetyPath, err := backup.CreateBackup(dev, devIdx, safetyName, backupDir, cfgPath, true)
	if err != nil {
		return fmt.Errorf("failed to create pre-remap safety backup: %w", err)
	}
	fmt.Printf("Saved pre-remap safety backup: %s\n", safetyPath)
	if err := profiles.WriteSector(dev, devIdx, featIdx, secID, patched); err != nil {
		return err
	}
	fmt.Printf("Flashed remapped Profile %d (sector %d) successfully.\n", slot, secID)
	return nil
}

func cmdProfile(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: g-tux profile <list|show|apply> [options]")
	}
	sub := args[0]
	fs := flag.NewFlagSet("profile "+sub, flag.ExitOnError)
	devPath := fs.String("device", "", "Path to hidraw device")
	devIndex := fs.Int("dev-index", -1, "HID++ device index")
	slot := fs.Int("slot", 1, "Profile slot (1-5)")
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config path for profile apply")
	bdir := fs.String("dir", backup.DefaultBackupDir(), "Backup directory for pre-remap safety backup")
	dryRun := fs.Bool("dry-run", false, "Validate and preview remap without writing flash")
	yes := fs.Bool("yes", false, "Confirm flashing onboard memory")
	_ = fs.Parse(args[1:])

	path, usbPID, devIdx, err := selectDevice(*devPath, *devIndex)
	if err != nil {
		return err
	}
	dev, err := hidpp.Open(path, hidpp.DefaultSwID, nil)
	if err != nil {
		return err
	}
	defer dev.Close()

	feat, err := dev.GetFeature(devIdx, 0x8100)
	if err != nil || feat == nil {
		return errors.New("OnboardProfiles (0x8100) feature not supported by device")
	}

	switch sub {
	case "list":
		info, err := dev.GetOnboardInfo(devIdx, feat.Index)
		if err != nil {
			return err
		}
		desc, err := profiles.GetDescription(dev, devIdx, feat.Index)
		if err != nil {
			return err
		}
		dirRaw, err := profiles.ReadSector(dev, devIdx, feat.Index, 0, desc.SectorSize)
		if err != nil {
			return err
		}
		for _, entry := range profiles.ParseDirectory(dirRaw) {
			state := "disabled"
			if entry.Enabled {
				state = "enabled"
			}
			marker := "  "
			activeTag := ""
			if entry.Slot == info.CurrentProfile {
				marker = "* "
				activeTag = " [active]"
			}
			fmt.Printf("%sProfile %d (sector %d): %s%s\n", marker, entry.Slot, entry.Sector, state, activeTag)
		}
	case "show":
		desc, layout, err := resolveProfileLayout(dev, devIdx, feat.Index, usbPID)
		if err != nil {
			return err
		}
		dirRaw, err := profiles.ReadSector(dev, devIdx, feat.Index, 0, desc.SectorSize)
		if err != nil {
			return err
		}
		secID := *slot
		for _, e := range profiles.ParseDirectory(dirRaw) {
			if e.Slot == *slot {
				secID = e.Sector
				break
			}
		}
		raw, err := profiles.ReadSector(dev, devIdx, feat.Index, secID, desc.SectorSize)
		if err != nil {
			return err
		}
		prof, err := profiles.ParseProfileSectorWithLayout(raw, *slot, layout)
		if err != nil {
			return err
		}
		fmt.Printf("Profile %d (sector %d, format %d):\n", prof.Slot, secID, layout.FormatID)
		fmt.Printf("  Report rate: %d Hz\n", prof.ReportRateHz)
		fmt.Printf("  DPI stages:  %v (default index=%d, shift index=%d)\n", prof.DPIStages, prof.DefaultDPIIndex, prof.SwitchedDPIIndex)
		fmt.Printf("  RGB timers:  dim=%ds, off=%ds\n", prof.DimTimeoutS, prof.OffTimeoutS)
		fmt.Println("  Buttons:")
		for _, name := range layout.ButtonNames {
			fmt.Printf("    %-14s -> %-16s (G-Shift: %s)\n", name, prof.Buttons[name], prof.GShiftButtons[name])
		}
	case "apply":
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			return err
		}
		pCfg, ok := cfg.Profiles[*slot]
		if !ok || (len(pCfg.Buttons) == 0 && len(pCfg.GShift) == 0) {
			return fmt.Errorf("no [profile.%d.buttons] or [profile.%d.gshift] remaps found in %s", *slot, *slot, *cfgPath)
		}
		return applyProfileRemaps(dev, devIdx, feat.Index, usbPID, *slot, pCfg.Buttons, pCfg.GShift, *bdir, *cfgPath, *dryRun, *yes)
	case "switch", "remap":
		return fmt.Errorf("imperative `profile %s` is disabled (config-as-code); edit ~/.config/g-tux/g-tux.conf and run `g-tux profile apply --slot %d --yes`", sub, *slot)
	default:
		return fmt.Errorf("unknown profile subcommand %q", sub)
	}
	return nil
}
