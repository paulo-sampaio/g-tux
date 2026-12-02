// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/paulo-sampaio/g-tux"
)

func TestPrintHelpIncludesManualAndConfigAsCode(t *testing.T) {
	var buf bytes.Buffer
	printHelp(&buf)
	out := buf.String()
	for _, want := range []string{
		"~/.config/g-tux/g-tux.conf",
		"init-config",
		"apply",
		"install",
		"uninstall",
		"profile apply",
		"daemon",
		"backup restore",
		"version",
		"manual",
		officialManualURL,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "/home/") || strings.Contains(udevHint, "/home/") {
		t.Fatal("help or udevHint must not contain hardcoded /home/ paths")
	}
}

func TestCmdManualPrint(t *testing.T) {
	if err := cmdManual([]string{"--print"}); err != nil {
		t.Fatalf("cmdManual --print failed: %v", err)
	}
}

func TestImperativeCommandsRejected(t *testing.T) {
	if err := cmdRGB([]string{"solid", "--color", "ff0000"}); err == nil {
		t.Fatal("expected imperative rgb solid to be rejected")
	}
	if err := cmdRGB([]string{"off"}); err == nil {
		t.Fatal("expected imperative rgb off to be rejected")
	}
	if err := cmdProfile([]string{"remap", "--slot", "2"}); err == nil {
		t.Fatal("expected imperative profile remap to be rejected")
	}
	if err := cmdProfile([]string{"switch", "2"}); err == nil {
		t.Fatal("expected imperative profile switch to be rejected")
	}
}

func TestEmbeddedAssetsNonEmpty(t *testing.T) {
	if !bytes.Contains(gtux.SystemdService, []byte("ExecStart=")) {
		t.Fatal("embedded SystemdService missing ExecStart=")
	}
	if !bytes.Contains(gtux.UdevRules, []byte(`ATTRS{idVendor}=="046d"`)) {
		t.Fatal("embedded UdevRules missing Logitech vendor ID")
	}
	if !bytes.Contains(gtux.DefaultConfig, []byte("trigger_button")) {
		t.Fatal("embedded DefaultConfig missing trigger_button")
	}
}

func TestInstallAndUninstallInTempDir(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	unitDir := filepath.Join(tmp, "systemd")
	cfgPath := filepath.Join(tmp, "config", "g-tux.conf")
	udevPath := filepath.Join(tmp, "udev", "99-logitech-g-tux.rules")

	if err := cmdInstall([]string{
		"--bin-dir", binDir,
		"--unit-dir", unitDir,
		"--config", cfgPath,
		"--udev-path", udevPath,
		"--no-systemd",
	}); err != nil {
		t.Fatalf("cmdInstall failed: %v", err)
	}

	binInfo, err := os.Stat(filepath.Join(binDir, "g-tux"))
	if err != nil || (binInfo.Mode()&0o111) == 0 {
		t.Fatalf("expected executable binary in %s, err=%v mode=%v", binDir, err, binInfo)
	}
	unitBytes, err := os.ReadFile(filepath.Join(unitDir, "g-tux.service"))
	if err != nil || !strings.Contains(string(unitBytes), filepath.Join(binDir, "g-tux")) {
		t.Fatalf("unexpected installed unit: %q err=%v", string(unitBytes), err)
	}

	// Custom config must be preserved when --force is not set
	if err := os.WriteFile(cfgPath, []byte("[rgb]\nmode = \"off\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdInstall([]string{
		"--bin-dir", binDir,
		"--unit-dir", unitDir,
		"--config", cfgPath,
		"--udev-path", udevPath,
		"--no-systemd",
	}); err != nil {
		t.Fatalf("second cmdInstall failed: %v", err)
	}
	kept, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(kept), `mode = "off"`) {
		t.Fatalf("expected existing config to be preserved, got %q", string(kept))
	}

	// --force overwrites config
	if err := cmdInstall([]string{
		"--bin-dir", binDir,
		"--unit-dir", unitDir,
		"--config", cfgPath,
		"--udev-path", udevPath,
		"--no-systemd",
		"--force",
	}); err != nil {
		t.Fatalf("cmdInstall --force failed: %v", err)
	}
	overwritten, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(overwritten), `mode = "solid"`) {
		t.Fatalf("expected --force to restore default config, got %q", string(overwritten))
	}

	// --udev-only writes udev rules
	if err := cmdInstall([]string{"--udev-only", "--udev-path", udevPath}); err != nil {
		t.Fatalf("cmdInstall --udev-only failed: %v", err)
	}
	udevBytes, err := os.ReadFile(udevPath)
	if err != nil || !bytes.Equal(udevBytes, gtux.UdevRules) {
		t.Fatalf("udev rules mismatch: err=%v", err)
	}

	// Uninstall removes binary and unit while keeping config
	if err := cmdUninstall([]string{"--bin-dir", binDir, "--unit-dir", unitDir, "--no-systemd"}); err != nil {
		t.Fatalf("cmdUninstall failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(binDir, "g-tux")); !os.IsNotExist(err) {
		t.Fatal("expected binary to be removed")
	}
	if _, err := os.Stat(filepath.Join(unitDir, "g-tux.service")); !os.IsNotExist(err) {
		t.Fatal("expected unit to be removed")
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatal("expected config to be preserved after uninstall")
	}
}

func TestExitError(t *testing.T) {
	err := error(&exitError{code: 1, msg: "confirmation required"})
	if err.Error() != "confirmation required" {
		t.Fatalf("unexpected Error(): %q", err.Error())
	}
}
