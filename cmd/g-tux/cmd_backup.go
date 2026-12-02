// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"

	"github.com/paulo-sampaio/g-tux/internal/backup"
	"github.com/paulo-sampaio/g-tux/internal/config"
	"github.com/paulo-sampaio/g-tux/internal/hidpp"
)

func cmdBackup(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: g-tux backup <create|list|show|restore> [options]")
	}
	sub := args[0]
	fs := flag.NewFlagSet("backup "+sub, flag.ExitOnError)
	devPath := fs.String("device", "", "Path to hidraw device")
	devIndex := fs.Int("dev-index", -1, "HID++ device index")
	bdir := fs.String("dir", backup.DefaultBackupDir(), "Backup directory")
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config path")
	overwrite := fs.Bool("overwrite", false, "Overwrite existing snapshot")
	skipFlash := fs.Bool("skip-flash", false, "Do not write onboard flash")
	skipConfig := fs.Bool("skip-config", false, "Do not overwrite g-tux.conf")
	dryRun := fs.Bool("dry-run", false, "Validate and print restore plan only")
	yes := fs.Bool("yes", false, "Confirm flashing onboard memory / config")
	_ = fs.Parse(args[1:])

	switch sub {
	case "create":
		name := ""
		if fs.NArg() > 0 {
			name = fs.Arg(0)
		}
		path, _, devIdx, err := selectDevice(*devPath, *devIndex)
		if err != nil {
			return err
		}
		dev, err := hidpp.Open(path, hidpp.DefaultSwID, nil)
		if err != nil {
			return err
		}
		defer dev.Close()
		out, err := backup.CreateBackup(dev, devIdx, name, *bdir, *cfgPath, *overwrite)
		if err != nil {
			return err
		}
		fmt.Printf("Created backup snapshot: %s\n", out)
	case "list":
		items, err := backup.ListBackups(*bdir)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			fmt.Printf("No backups found in %s\n", *bdir)
			return nil
		}
		for _, item := range items {
			tag := ""
			if item.HasConfig {
				tag = " +conf"
			}
			fmt.Printf("%s  %s  sectors=%v%s  (%s)\n", item.Name, item.CreatedAt, item.Sectors, tag, item.Path)
		}
	case "show":
		if fs.NArg() == 0 {
			return errors.New("snapshot name or path is required")
		}
		snapPath, err := backup.ResolveBackupPath(fs.Arg(0), *bdir)
		if err != nil {
			return err
		}
		snap, err := backup.LoadBackup(snapPath)
		if err != nil {
			return err
		}
		fmt.Printf("Snapshot:       %s (%s)\n", snap.Name, snapPath)
		fmt.Printf("Created:        %s\n", snap.CreatedAt)
		fmt.Printf("Device:         %s\n", snap.DeviceName)
		fmt.Printf("Sector size:    %d bytes\n", snap.SectorSize)
		fmt.Printf("Sectors:        %d\n", len(snap.Sectors))
		if snap.ConfigTOML != nil {
			fmt.Println("Config stored:  yes")
		} else {
			fmt.Println("Config stored:  no")
		}
	case "restore":
		if fs.NArg() == 0 {
			return errors.New("snapshot name or path is required")
		}
		snapPath, err := backup.ResolveBackupPath(fs.Arg(0), *bdir)
		if err != nil {
			return err
		}
		if *dryRun || !*yes {
			plan, err := backup.RestoreBackup(nil, 1, snapPath, *bdir, *cfgPath, *skipFlash, *skipConfig, true)
			if err != nil {
				return err
			}
			enc, _ := json.MarshalIndent(plan, "", "  ")
			fmt.Println(string(enc))
			if !*dryRun && !*yes {
				return &exitError{
					code: 1,
					msg:  "\nPass --yes to execute restore (a pre-restore safety backup will be created first).",
				}
			}
			return nil
		}
		var dev *hidpp.Device
		var devIdx byte = 1
		if !*skipFlash {
			path, _, idx, err := selectDevice(*devPath, *devIndex)
			if err != nil {
				return err
			}
			dev, err = hidpp.Open(path, hidpp.DefaultSwID, nil)
			if err != nil {
				return err
			}
			defer dev.Close()
			devIdx = idx
		}
		plan, err := backup.RestoreBackup(dev, devIdx, snapPath, *bdir, *cfgPath, *skipFlash, *skipConfig, false)
		if err != nil {
			return err
		}
		enc, _ := json.MarshalIndent(plan, "", "  ")
		fmt.Println(string(enc))
	default:
		return fmt.Errorf("unknown backup subcommand %q", sub)
	}
	return nil
}
