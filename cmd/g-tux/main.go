// SPDX-License-Identifier: GPL-3.0-or-later
// Command g-tux is a zero-dependency HID++ 2.0 userspace driver, CLI, and RGB daemon for Logitech G mice.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"

	"github.com/paulo-sampaio/g-tux/internal/hidpp"
	"github.com/paulo-sampaio/g-tux/internal/rgb"
)

var version = "0.1.0"

const officialManualURL = "https://www.logitech.com/assets/66193/g502-x-artanis-web-qsg.pdf"

const udevHint = `Permission denied on HID++ hidraw device. Install the embedded udev rules and re-plug/trigger:
  sudo g-tux install --udev-only`

func printHelp(w io.Writer) {
	fmt.Fprintf(w, `g-tux %s — Logitech G HID++ 2.0 driver (config-as-code)

All device configuration is managed via ~/.config/g-tux/g-tux.conf.

Install:
  install     [--udev-only] [--force]   Install binary, systemd user service, and default config
  uninstall                             Remove installed binary and systemd user service

Config-as-code:
  init-config [--path PATH] [--force]   Write default ~/.config/g-tux/g-tux.conf
  apply       [--config PATH]           Apply RGB config from g-tux.conf once
  profile apply --slot N [--dry-run] [--yes]
                                        Apply [profile.N.buttons/gshift] from g-tux.conf
  daemon      [--config PATH] [--debug] Run profile-aware live RGB & thumb-button daemon

Backups:
  backup create [NAME] [--overwrite]    Save onboard flash, DPI, and g-tux.conf snapshot
  backup list                           List saved snapshots
  backup show   <NAME|PATH>             Validate and inspect a snapshot
  backup restore <NAME|PATH> [--dry-run] [--yes]
                                        Restore a saved snapshot

Read-only inspection:
  list                                  List detected Logitech hidraw nodes
  probe         [--json]                Dump HID++ 2.0 features, firmware, and state
  battery                               Read battery percentage and charging status
  dpi                                   Read active/default DPI
  rgb zones                             List addressable LED zone IDs
  profile list                          List onboard profile slots (1-5) and active slot
  profile show  [--slot N]              Decode and print an onboard profile
  spy           [--map] [--out PATH]    Monitor button events or map physical buttons

Docs & info:
  help, --help, -h                      Show this help message
  version, --version, -v                Show version
  manual        [--print]               Open (or print) the official Logitech G502 X manual:
                                        %s
`, version, officialManualURL)
}

func cmdManual(args []string) error {
	fs := flag.NewFlagSet("manual", flag.ExitOnError)
	printOnly := fs.Bool("print", false, "Only print the manual URL without opening a browser")
	_ = fs.Parse(args)

	fmt.Printf("Logitech G502 X Official Manual:\n  %s\n", officialManualURL)
	if *printOnly {
		return nil
	}
	if err := exec.Command("xdg-open", officialManualURL).Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Note: could not launch browser via xdg-open (%v); open the URL above manually.\n", err)
	}
	return nil
}

type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string {
	return e.msg
}

func selectDevice(devicePath string, devIndex int) (path, usbPID string, devIdx byte, err error) {
	hidrawList, err := hidpp.DiscoverDevices("", "")
	if err != nil {
		return "", "", 0, err
	}
	if devicePath != "" {
		for _, d := range hidrawList {
			if d.Path == devicePath {
				usbPID = d.PID
				break
			}
		}
		if devIndex >= 0 {
			return devicePath, usbPID, byte(devIndex), nil
		}
		if hidpp.WiredPIDs[usbPID] {
			return devicePath, usbPID, 0xFF, nil
		}
		return devicePath, usbPID, 1, nil
	}
	if len(hidrawList) == 0 {
		return "", "", 0, errors.New("no supported Logitech G or Lightspeed Receiver hidraw devices found")
	}
	target := hidrawList[0]
	idx := byte(1)
	if devIndex >= 0 {
		idx = byte(devIndex)
	} else if hidpp.WiredPIDs[target.PID] {
		idx = 0xFF
	}
	return target.Path, target.PID, idx, nil
}

func makeRGBBackend(dev *hidpp.Device, devIdx byte) (rgb.Backend, error) {
	return rgb.AutoSelectBackend(dev, devIdx)
}

func main() {
	if len(os.Args) < 2 {
		printHelp(os.Stderr)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "help", "--help", "-h":
		printHelp(os.Stdout)
		return
	case "version", "--version", "-v":
		fmt.Printf("g-tux %s\n", version)
		return
	case "manual":
		err = cmdManual(os.Args[2:])
	case "install":
		err = cmdInstall(os.Args[2:])
	case "uninstall":
		err = cmdUninstall(os.Args[2:])
	case "list":
		err = cmdList(os.Args[2:])
	case "probe":
		err = cmdProbe(os.Args[2:])
	case "battery":
		err = cmdBattery(os.Args[2:])
	case "dpi":
		err = cmdDPI(os.Args[2:])
	case "rgb":
		err = cmdRGB(os.Args[2:])
	case "profile":
		err = cmdProfile(os.Args[2:])
	case "backup":
		err = cmdBackup(os.Args[2:])
	case "init-config":
		err = cmdInitConfig(os.Args[2:])
	case "apply":
		err = cmdApply(os.Args[2:])
	case "daemon":
		err = cmdDaemon(os.Args[2:])
	case "spy":
		err = cmdSpy(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q (run `g-tux --help`)", os.Args[1])
	}
	if err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			if ee.msg != "" {
				fmt.Fprintln(os.Stderr, ee.msg)
			}
			os.Exit(ee.code)
		}
		if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) {
			fmt.Fprintln(os.Stderr, udevHint)
		} else {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		os.Exit(1)
	}
}
