// SPDX-License-Identifier: GPL-3.0-or-later
// Package config parses ~/.config/logi/g502x.conf (TOML) with zero external dependencies.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/paulo-sampaio/g-tux/internal/profiles"
	"github.com/paulo-sampaio/g-tux/internal/rgb"
)

// ValidRGBModes lists supported [rgb].mode values.
var ValidRGBModes = map[string]bool{
	"battery":   true,
	"solid":     true,
	"per_led":   true,
	"breathing": true,
	"off":       true,
}

// DefaultConfigTOML is the default commented configuration written by init-config.
const DefaultConfigTOML = `# Logitech G502 X Plus configuration (~/.config/logi/g502x.conf)
# Reloaded automatically by g502x daemon.

[rgb]
# Normal RGB mode: "solid", "breathing", "per_led", "battery", "off"
mode = "solid"
brightness = 80

# Used by "solid" and "breathing" modes
color = "#00aaff"
breathing_period_s = 4.0

# Used by "per_led" mode (9 zones: 8 LightSync strip LEDs + 1 status LED)
leds = [
  "#ff0000", "#ff7700", "#ffff00", "#00ff00",
  "#00ffff", "#0077ff", "#7700ff", "#ff00ff",
  "#ffffff",
]

[rgb.battery]
# Show battery gauge on demand when pressing thumb button ("dpi_shift", "back", "forward", or "none")
trigger_button = "dpi_shift"
display_seconds = 5.0
always_blink_critical = true

# 1 LED per 10% (10%=1 LED ... 100%=9 LEDs), blinking red below critical_threshold
high_color = "#00ff00"       # >= 60%
mid_color = "#ffd000"        # 30-59%
low_color = "#ff6600"        # 10-29%
critical_color = "#ff0000"   # < 10% (blinks all LEDs)
critical_threshold = 10

[daemon]
# Only apply custom RGB when one of these onboard profiles is active (empty [] = all profiles).
# Keep Profile 1 stock and switch to Profile 2 (G9 button or g502x profile switch 2) to enable custom RGB.
active_profiles = [2]
battery_poll_seconds = 60
fps = 30
# Optional overrides:
# device = "/dev/hidraw6"
# dev_index = 1

# Optional onboard button remaps applied via: g502x profile apply --slot 2 --yes
# [profile.2.buttons]
# dpi_up = "play_pause"
# dpi_down = "ctrl+c"
#
# [profile.2.gshift]
# back = "vol_down"
# forward = "vol_up"
`

// RGBConfig holds [rgb] settings.
type RGBConfig struct {
	Mode             string
	Color            rgb.Color
	LEDs             []rgb.Color
	Brightness       int
	BreathingPeriodS float64
	Battery          rgb.BatteryConfig
}

// DaemonConfig holds [daemon] settings.
type DaemonConfig struct {
	ActiveProfiles     []int
	BatteryPollSeconds int
	FPS                int
	Device             string
	DevIndex           *int
}

// ProfileRemapConfig holds onboard button remaps for a profile slot.
type ProfileRemapConfig struct {
	Buttons map[string]string
	GShift  map[string]string
}

// AppConfig is the top-level parsed configuration.
type AppConfig struct {
	RGB      RGBConfig
	Daemon   DaemonConfig
	Profiles map[int]ProfileRemapConfig
}

// DefaultConfigPath returns ~/.config/logi/g502x.conf.
func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".config/logi/g502x.conf"
	}
	return filepath.Join(home, ".config", "logi", "g502x.conf")
}

// Default returns the default AppConfig.
func Default() AppConfig {
	return AppConfig{
		RGB: RGBConfig{
			Mode:             "solid",
			Color:            rgb.Color{R: 0, G: 170, B: 255},
			Brightness:       80,
			BreathingPeriodS: 4.0,
			Battery:          rgb.DefaultBatteryConfig(),
		},
		Daemon: DaemonConfig{
			ActiveProfiles:     []int{2},
			BatteryPollSeconds: 60,
			FPS:                30,
		},
	}
}

func stripComment(line string) string {
	inQuote := false
	var quoteChar byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQuote {
			if c == '\\' && i+1 < len(line) {
				i++
				continue
			}
			if c == quoteChar {
				inQuote = false
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = true
			quoteChar = c
			continue
		}
		if c == '#' {
			return line[:i]
		}
	}
	return line
}

func parseTOMLValue(raw string) (any, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("empty value")
	}
	if s == "true" {
		return true, nil
	}
	if s == "false" {
		return false, nil
	}
	if (strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`)) || (strings.HasPrefix(s, `'`) && strings.HasSuffix(s, `'`)) {
		if s[0] == '"' {
			unq, err := strconv.Unquote(s)
			if err != nil {
				return nil, err
			}
			return unq, nil
		}
		return s[1 : len(s)-1], nil
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" {
			return []any{}, nil
		}
		var items []any
		var cur strings.Builder
		inQ := false
		var qC byte
		for i := 0; i < len(inner); i++ {
			c := inner[i]
			if inQ {
				cur.WriteByte(c)
				if c == '\\' && i+1 < len(inner) {
					i++
					cur.WriteByte(inner[i])
					continue
				}
				if c == qC {
					inQ = false
				}
				continue
			}
			if c == '"' || c == '\'' {
				inQ = true
				qC = c
				cur.WriteByte(c)
				continue
			}
			if c == ',' {
				part := strings.TrimSpace(cur.String())
				if part != "" {
					v, err := parseTOMLValue(part)
					if err != nil {
						return nil, err
					}
					items = append(items, v)
				}
				cur.Reset()
				continue
			}
			cur.WriteByte(c)
		}
		if tail := strings.TrimSpace(cur.String()); tail != "" {
			v, err := parseTOMLValue(tail)
			if err != nil {
				return nil, err
			}
			items = append(items, v)
		}
		return items, nil
	}
	if strings.ContainsAny(s, ".eE") {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, err
		}
		return f, nil
	}
	n, err := strconv.ParseInt(s, 0, 64)
	if err != nil {
		return nil, err
	}
	return n, nil
}

func parseTOMLMap(text string) (map[string]map[string]any, error) {
	tables := make(map[string]map[string]any)
	section := ""
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(stripComment(lines[i]))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			if tables[section] == nil {
				tables[section] = make(map[string]any)
			}
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			return nil, fmt.Errorf("invalid config line %d: %q", i+1, line)
		}
		key := strings.TrimSpace(line[:eq])
		valStr := strings.TrimSpace(line[eq+1:])
		for strings.HasPrefix(valStr, "[") && !strings.HasSuffix(valStr, "]") {
			i++
			if i >= len(lines) {
				return nil, fmt.Errorf("unterminated array for key %q", key)
			}
			next := strings.TrimSpace(stripComment(lines[i]))
			if next != "" {
				valStr += " " + next
			}
		}
		val, err := parseTOMLValue(valStr)
		if err != nil {
			return nil, fmt.Errorf("invalid value for %s.%s: %w", section, key, err)
		}
		if tables[section] == nil {
			tables[section] = make(map[string]any)
		}
		tables[section][key] = val
	}
	return tables, nil
}

func asInt(v any) (int, bool) {
	switch t := v.(type) {
	case int64:
		return int(t), true
	case int:
		return t, true
	case float64:
		return int(t), true
	default:
		return 0, false
	}
}

func asFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int64:
		return float64(t), true
	case int:
		return float64(t), true
	default:
		return 0, false
	}
}

// ParseConfigText parses TOML text into an AppConfig.
func ParseConfigText(text string) (AppConfig, error) {
	tables, err := parseTOMLMap(text)
	if err != nil {
		return AppConfig{}, err
	}
	cfg := Default()

	if rgbTbl := tables["rgb"]; rgbTbl != nil {
		if m, ok := rgbTbl["mode"].(string); ok {
			mode := strings.ToLower(strings.TrimSpace(m))
			if !ValidRGBModes[mode] {
				return AppConfig{}, fmt.Errorf("invalid rgb.mode %q", mode)
			}
			cfg.RGB.Mode = mode
		}
		if b, ok := asInt(rgbTbl["brightness"]); ok {
			if b < 0 {
				b = 0
			} else if b > 100 {
				b = 100
			}
			cfg.RGB.Brightness = b
		}
		if cStr, ok := rgbTbl["color"].(string); ok {
			c, err := rgb.ParseHex(cStr)
			if err != nil {
				return AppConfig{}, err
			}
			cfg.RGB.Color = c
		}
		if p, ok := asFloat(rgbTbl["breathing_period_s"]); ok {
			if p < 0.5 {
				p = 0.5
			}
			cfg.RGB.BreathingPeriodS = p
		}
		if arr, ok := rgbTbl["leds"].([]any); ok {
			leds := make([]rgb.Color, 0, len(arr))
			for _, item := range arr {
				s, ok := item.(string)
				if !ok {
					return AppConfig{}, fmt.Errorf("rgb.leds entries must be hex strings")
				}
				c, err := rgb.ParseHex(s)
				if err != nil {
					return AppConfig{}, err
				}
				leds = append(leds, c)
			}
			cfg.RGB.LEDs = leds
		}
	}

	if battTbl := tables["rgb.battery"]; battTbl != nil {
		parseCol := func(key string, target *rgb.Color) error {
			if s, ok := battTbl[key].(string); ok {
				c, err := rgb.ParseHex(s)
				if err != nil {
					return err
				}
				*target = c
			}
			return nil
		}
		if err := parseCol("high_color", &cfg.RGB.Battery.HighColor); err != nil {
			return AppConfig{}, err
		}
		if err := parseCol("mid_color", &cfg.RGB.Battery.MidColor); err != nil {
			return AppConfig{}, err
		}
		if err := parseCol("low_color", &cfg.RGB.Battery.LowColor); err != nil {
			return AppConfig{}, err
		}
		if err := parseCol("critical_color", &cfg.RGB.Battery.CriticalColor); err != nil {
			return AppConfig{}, err
		}
		if ct, ok := asInt(battTbl["critical_threshold"]); ok {
			if ct < 1 {
				ct = 1
			} else if ct > 100 {
				ct = 100
			}
			cfg.RGB.Battery.CriticalThreshold = ct
		}
		if tb, exists := battTbl["trigger_button"]; exists {
			var bitPtr *int
			var err error
			switch v := tb.(type) {
			case string:
				bitPtr, err = rgb.ParseButtonBit(v)
			case int64:
				bitPtr, err = rgb.ParseButtonBit(strconv.FormatInt(v, 10))
			default:
				err = fmt.Errorf("invalid trigger_button type")
			}
			if err != nil {
				return AppConfig{}, err
			}
			cfg.RGB.Battery.TriggerButton = bitPtr
		}
		if ds, ok := asFloat(battTbl["display_seconds"]); ok {
			if ds < 0.5 {
				ds = 0.5
			}
			cfg.RGB.Battery.DisplaySeconds = ds
		}
		if ab, ok := battTbl["always_blink_critical"].(bool); ok {
			cfg.RGB.Battery.AlwaysBlinkCritical = ab
		}
	}

	if dTbl := tables["daemon"]; dTbl != nil {
		if ap, exists := dTbl["active_profiles"]; exists {
			arr, ok := ap.([]any)
			if !ok {
				return AppConfig{}, fmt.Errorf("daemon.active_profiles must be a list")
			}
			slots := make([]int, 0, len(arr))
			for _, item := range arr {
				slot, ok := asInt(item)
				if !ok || slot < 1 || slot > 5 {
					return AppConfig{}, fmt.Errorf("invalid profile slot %v in daemon.active_profiles; expected 1..5", item)
				}
				slots = append(slots, slot)
			}
			cfg.Daemon.ActiveProfiles = slots
		}
		if poll, ok := asInt(dTbl["battery_poll_seconds"]); ok {
			if poll < 5 {
				poll = 5
			}
			cfg.Daemon.BatteryPollSeconds = poll
		}
		if fps, ok := asInt(dTbl["fps"]); ok {
			if fps < 1 {
				fps = 1
			} else if fps > 60 {
				fps = 60
			}
			cfg.Daemon.FPS = fps
		}
		if dev, ok := dTbl["device"].(string); ok {
			cfg.Daemon.Device = dev
		}
		if di, ok := asInt(dTbl["dev_index"]); ok {
			cfg.Daemon.DevIndex = &di
		}
	}

	cfg.Profiles = make(map[int]ProfileRemapConfig)
	for secName, tbl := range tables {
		if !strings.HasPrefix(secName, "profile.") {
			continue
		}
		parts := strings.Split(secName, ".")
		if len(parts) != 3 || (parts[2] != "buttons" && parts[2] != "gshift") {
			return AppConfig{}, fmt.Errorf("invalid profile section [%s]; expected [profile.<1-5>.buttons] or [profile.<1-5>.gshift]", secName)
		}
		slot, err := strconv.Atoi(parts[1])
		if err != nil || slot < 1 || slot > 5 {
			return AppConfig{}, fmt.Errorf("invalid profile slot in [%s]; expected 1..5", secName)
		}
		pCfg := cfg.Profiles[slot]
		if pCfg.Buttons == nil {
			pCfg.Buttons = make(map[string]string)
		}
		if pCfg.GShift == nil {
			pCfg.GShift = make(map[string]string)
		}
		for btn, rawVal := range tbl {
			if _, err := profiles.ButtonIndex(btn); err != nil {
				return AppConfig{}, fmt.Errorf("[%s]: %w", secName, err)
			}
			spec, ok := rawVal.(string)
			if !ok {
				return AppConfig{}, fmt.Errorf("[%s].%s must be a string action", secName, btn)
			}
			if _, err := profiles.EncodeBinding(spec); err != nil {
				return AppConfig{}, fmt.Errorf("[%s].%s: %w", secName, btn, err)
			}
			key := strings.ToLower(strings.TrimSpace(btn))
			if parts[2] == "buttons" {
				pCfg.Buttons[key] = spec
			} else {
				pCfg.GShift[key] = spec
			}
		}
		cfg.Profiles[slot] = pCfg
	}

	return cfg, nil
}

// Load reads and parses a TOML config file.
func Load(path string) (AppConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return AppConfig{}, err
	}
	return ParseConfigText(string(data))
}

// WriteDefault writes DefaultConfigTOML to path.
func WriteDefault(path string, overwrite bool) error {
	if !overwrite {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("config file already exists: %s", path)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(DefaultConfigTOML), 0o644)
}
