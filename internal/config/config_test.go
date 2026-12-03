// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/paulo-sampaio/g-tux/internal/rgb"
)

func TestParseDefaultConfigTOML(t *testing.T) {
	cfg, err := ParseConfigText(DefaultConfigTOML)
	if err != nil {
		t.Fatalf("ParseConfigText(DefaultConfigTOML) failed: %v", err)
	}
	if cfg.RGB.Mode != "solid" || cfg.RGB.Brightness != 80 || cfg.RGB.Color != (rgb.Color{R: 0, G: 170, B: 255}) {
		t.Fatalf("unexpected RGB defaults: %+v", cfg.RGB)
	}
	if len(cfg.RGB.LEDs) != 9 {
		t.Fatalf("expected 9 LEDs, got %d", len(cfg.RGB.LEDs))
	}
	if cfg.RGB.Battery.TriggerButton == nil || *cfg.RGB.Battery.TriggerButton != 4 || cfg.RGB.Battery.DisplaySeconds != 5.0 || !cfg.RGB.Battery.AlwaysBlinkCritical {
		t.Fatalf("unexpected battery defaults: %+v", cfg.RGB.Battery)
	}
	if !slices.Equal(cfg.Daemon.ActiveProfiles, []int{2}) || cfg.Daemon.FPS != 30 || cfg.Daemon.BatteryPollSeconds != 60 {
		t.Fatalf("unexpected daemon defaults: %+v", cfg.Daemon)
	}
}

func TestCustomOverridesAndRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "g-tux.conf")
	if err := WriteDefault(p, false); err != nil {
		t.Fatalf("WriteDefault failed: %v", err)
	}
	if err := WriteDefault(p, false); err == nil {
		t.Fatal("expected WriteDefault without overwrite to fail on existing file")
	}

	custom := `
[rgb]
mode = "breathing"
color = "ff0055"
brightness = 50

[rgb.battery]
trigger_button = "back"
display_seconds = 3.5
always_blink_critical = false

[daemon]
fps = 45
active_profiles = [2, 3]
`
	if err := WriteDefault(p, true); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseConfigText(custom)
	if err != nil {
		t.Fatalf("ParseConfigText failed: %v", err)
	}
	if cfg.RGB.Mode != "breathing" || cfg.RGB.Color != (rgb.Color{R: 255, G: 0, B: 85}) || cfg.RGB.Brightness != 50 {
		t.Fatalf("unexpected custom RGB: %+v", cfg.RGB)
	}
	if cfg.RGB.Battery.TriggerButton == nil || *cfg.RGB.Battery.TriggerButton != 3 || cfg.RGB.Battery.AlwaysBlinkCritical {
		t.Fatalf("unexpected custom battery: %+v", cfg.RGB.Battery)
	}
	if !slices.Equal(cfg.Daemon.ActiveProfiles, []int{2, 3}) || cfg.Daemon.FPS != 45 {
		t.Fatalf("unexpected custom daemon: %+v", cfg.Daemon)
	}

	noneCfg, err := ParseConfigText("[rgb.battery]\ntrigger_button = \"none\"\n[daemon]\nactive_profiles = []\n")
	if err != nil {
		t.Fatalf("ParseConfigText none failed: %v", err)
	}
	if noneCfg.RGB.Battery.TriggerButton != nil || len(noneCfg.Daemon.ActiveProfiles) != 0 {
		t.Fatalf("expected nil trigger_button and empty active_profiles: %+v", noneCfg)
	}
}

func TestInvalidConfigsRejected(t *testing.T) {
	bad := []string{
		`[rgb]` + "\n" + `mode = "invalid"`,
		`[rgb]` + "\n" + `color = "zzzzzz"`,
		`[rgb.battery]` + "\n" + `trigger_button = "nope"`,
		`[daemon]` + "\n" + `active_profiles = [0]`,
		`[daemon]` + "\n" + `active_profiles = [6]`,
	}
	for _, txt := range bad {
		if _, err := ParseConfigText(txt); err == nil {
			t.Fatalf("expected error for invalid config:\n%s", txt)
		}
	}
}

func TestProfileRemapSections(t *testing.T) {
	txt := `
[profile.2.buttons]
dpi_up = "play_pause"
dpi_down = "ctrl+c"

[profile.2.gshift]
back = "vol_down"
forward = "vol_up"
`
	cfg, err := ParseConfigText(txt)
	if err != nil {
		t.Fatalf("ParseConfigText failed: %v", err)
	}
	p2 := cfg.Profiles[2]
	if p2.Buttons["dpi_up"] != "play_pause" || p2.Buttons["dpi_down"] != "ctrl+c" {
		t.Fatalf("unexpected profile 2 buttons: %+v", p2.Buttons)
	}
	if p2.GShift["back"] != "vol_down" || p2.GShift["forward"] != "vol_up" {
		t.Fatalf("unexpected profile 2 gshift: %+v", p2.GShift)
	}

	for _, bad := range []string{
		"[profile.9.buttons]\ndpi_up = \"play_pause\"\n",
		"[profile.2.buttons]\nbogus_btn = \"play_pause\"\n",
		"[profile.2.buttons]\ndpi_up = \"not_a_valid_action\"\n",
	} {
		if _, err := ParseConfigText(bad); err == nil {
			t.Fatalf("expected error for invalid profile config:\n%s", bad)
		}
	}
}

func TestStrictValidationAndMultiMouseButtons(t *testing.T) {
	multiMouse := `
[profile.2.buttons]
dpi_cycle = "play_pause"
right_back = "ctrl+c"
button6 = "mute"
`
	cfg, err := ParseConfigText(multiMouse)
	if err != nil {
		t.Fatalf("expected non-G502 X buttons to be accepted, got: %v", err)
	}
	if cfg.Profiles[2].Buttons["dpi_cycle"] != "play_pause" || cfg.Profiles[2].Buttons["right_back"] != "ctrl+c" || cfg.Profiles[2].Buttons["button6"] != "mute" {
		t.Fatalf("unexpected multi-mouse buttons: %+v", cfg.Profiles[2].Buttons)
	}

	strictBad := []string{
		"mode = \"solid\"\n",
		"[rgbb]\nmode = \"solid\"\n",
		"[rgb]\nbrighness = 50\n",
		"[rgb]\nbrightness = \"high\"\n",
		"[rgb]\nmode = 123\n",
		"[rgb]\nleds = \"#ff0000\"\n",
		"[rgb.battery]\nunknown_key = true\n",
		"[rgb.battery]\nalways_blink_critical = \"yes\"\n",
		"[daemon]\nunknown_key = 1\n",
		"[daemon]\nfps = \"fast\"\n",
		"[daemon]\ndev_index = \"one\"\n",
	}
	for _, txt := range strictBad {
		if _, err := ParseConfigText(txt); err == nil {
			t.Fatalf("expected strict validation error for:\n%s", txt)
		}
	}
}

func TestDBusConfigSection(t *testing.T) {
	defCfg, err := ParseConfigText(DefaultConfigTOML)
	if err != nil {
		t.Fatalf("ParseConfigText(DefaultConfigTOML) failed: %v", err)
	}
	if defCfg.DBus.Enabled || defCfg.DBus.AllowInactiveProfile {
		t.Fatalf("expected [dbus] disabled by default, got %+v", defCfg.DBus)
	}

	enabledCfg, err := ParseConfigText("[dbus]\nenabled = true\nallow_inactive_profile = true\n")
	if err != nil {
		t.Fatalf("ParseConfigText([dbus]) failed: %v", err)
	}
	if !enabledCfg.DBus.Enabled || !enabledCfg.DBus.AllowInactiveProfile {
		t.Fatalf("expected [dbus] enabled and allow_inactive_profile=true, got %+v", enabledCfg.DBus)
	}

	for _, bad := range []string{
		"[dbus]\nenabled = \"yes\"\n",
		"[dbus]\nallow_inactive_profile = 1\n",
		"[dbus]\nunknown_key = true\n",
	} {
		if _, err := ParseConfigText(bad); err == nil {
			t.Fatalf("expected error for invalid [dbus] config:\n%s", bad)
		}
	}
}
