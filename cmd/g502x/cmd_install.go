// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/paulo-sampaio/g-tux"
	"github.com/paulo-sampaio/g-tux/internal/config"
)

const defaultUdevPath = "/etc/udev/rules.d/99-logitech-g502x.rules"

func defaultBinDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".local/bin"
	}
	return filepath.Join(home, ".local", "bin")
}

func defaultUnitDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".config/systemd/user"
	}
	return filepath.Join(home, ".config", "systemd", "user")
}

func copyFileAtomic(srcPath, dstPath string, mode os.FileMode) error {
	srcReal, _ := filepath.EvalSymlinks(srcPath)
	dstReal, _ := filepath.EvalSymlinks(dstPath)
	if srcReal != "" && srcReal == dstReal {
		return nil
	}

	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".g502x-install-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func renderSystemdUnit(binDir string) []byte {
	if binDir == defaultBinDir() {
		return g502x.SystemdService
	}
	execLine := fmt.Sprintf("ExecStart=%s daemon", filepath.Join(binDir, "g502x"))
	return bytes.Replace(
		g502x.SystemdService,
		[]byte("ExecStart=%h/.local/bin/g502x daemon"),
		[]byte(execLine),
		1,
	)
}

func cmdInstall(args []string) error {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	binDir := fs.String("bin-dir", defaultBinDir(), "Binary installation directory")
	unitDir := fs.String("unit-dir", defaultUnitDir(), "systemd user unit directory")
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config file path")
	udevPath := fs.String("udev-path", defaultUdevPath, "udev rules target path")
	udevOnly := fs.Bool("udev-only", false, "Only install udev rules and reload udev")
	noSystemd := fs.Bool("no-systemd", false, "Skip systemctl --user daemon-reload / enable")
	force := fs.Bool("force", false, "Overwrite existing config file")
	_ = fs.Parse(args)

	if *udevOnly {
		if err := os.MkdirAll(filepath.Dir(*udevPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(*udevPath, g502x.UdevRules, 0o644); err != nil {
			return err
		}
		fmt.Printf("Installed udev rules: %s\n", *udevPath)
		if *udevPath == defaultUdevPath {
			if out, err := exec.Command("udevadm", "control", "--reload-rules").CombinedOutput(); err != nil {
				return fmt.Errorf("udevadm control --reload-rules failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
			if out, err := exec.Command("udevadm", "trigger").CombinedOutput(); err != nil {
				return fmt.Errorf("udevadm trigger failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
			fmt.Println("Reloaded udev rules.")
		}
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	dstBin := filepath.Join(*binDir, "g502x")
	if err := copyFileAtomic(exePath, dstBin, 0o755); err != nil {
		return fmt.Errorf("failed to install binary to %s: %w", dstBin, err)
	}
	fmt.Printf("Installed binary:     %s\n", dstBin)

	if err := os.MkdirAll(*unitDir, 0o755); err != nil {
		return err
	}
	dstUnit := filepath.Join(*unitDir, "g502x.service")
	if err := os.WriteFile(dstUnit, renderSystemdUnit(*binDir), 0o644); err != nil {
		return fmt.Errorf("failed to install systemd unit to %s: %w", dstUnit, err)
	}
	fmt.Printf("Installed unit:       %s\n", dstUnit)

	_, statErr := os.Stat(*cfgPath)
	if *force || os.IsNotExist(statErr) {
		if err := os.MkdirAll(filepath.Dir(*cfgPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(*cfgPath, g502x.DefaultConfig, 0o644); err != nil {
			return fmt.Errorf("failed to write config %s: %w", *cfgPath, err)
		}
		fmt.Printf("Installed config:     %s\n", *cfgPath)
	} else {
		fmt.Printf("Kept existing config: %s (pass --force to overwrite)\n", *cfgPath)
	}

	if !*noSystemd {
		if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "Note: systemctl --user daemon-reload failed: %v (%s)\n", err, strings.TrimSpace(string(out)))
		} else if out, err := exec.Command("systemctl", "--user", "enable", "--now", "g502x.service").CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "Note: systemctl --user enable --now g502x.service failed: %v (%s)\n", err, strings.TrimSpace(string(out)))
		} else {
			fmt.Println("Enabled and started g502x.service.")
		}
	}

	if _, err := os.Stat(*udevPath); os.IsNotExist(err) {
		fmt.Printf("\nIf hidraw permissions are missing, install embedded udev rules:\n  sudo %s install --udev-only\n", dstBin)
	}
	return nil
}

func cmdUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	binDir := fs.String("bin-dir", defaultBinDir(), "Binary installation directory")
	unitDir := fs.String("unit-dir", defaultUnitDir(), "systemd user unit directory")
	noSystemd := fs.Bool("no-systemd", false, "Skip systemctl --user disable")
	_ = fs.Parse(args)

	if !*noSystemd {
		_ = exec.Command("systemctl", "--user", "disable", "--now", "g502x.service").Run()
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	}

	dstUnit := filepath.Join(*unitDir, "g502x.service")
	if err := os.Remove(dstUnit); err == nil {
		fmt.Printf("Removed unit:   %s\n", dstUnit)
	}
	dstBin := filepath.Join(*binDir, "g502x")
	if err := os.Remove(dstBin); err == nil {
		fmt.Printf("Removed binary: %s\n", dstBin)
	}
	fmt.Println("Preserved ~/.config/logi/g502x.conf and backups.")
	return nil
}
