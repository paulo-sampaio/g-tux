// SPDX-License-Identifier: GPL-3.0-or-later
// Package config parses ~/.config/g-tux/g-tux.conf (TOML) with zero external dependencies.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	gtux "github.com/paulo-sampaio/g-tux"
	"github.com/paulo-sampaio/g-tux/internal/devices"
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
var DefaultConfigTOML = string(gtux.DefaultConfig)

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

// DBusConfig holds [dbus] session-bus API settings.
type DBusConfig struct {
	Enabled              bool
	AllowInactiveProfile bool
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
	DBus     DBusConfig
	Profiles map[int]ProfileRemapConfig
}

// DefaultConfigPath returns ~/.config/g-tux/g-tux.conf.
func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".config/g-tux/g-tux.conf"
	}
	return filepath.Join(home, ".config", "g-tux", "g-tux.conf")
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

	for secName := range tables {
		if secName == "" {
			return AppConfig{}, fmt.Errorf("keys must be placed inside a [section]")
		}
		if secName != "rgb" && secName != "rgb.battery" && secName != "daemon" && secName != "dbus" && !strings.HasPrefix(secName, "profile.") {
			return AppConfig{}, fmt.Errorf("unknown config section [%s]", secName)
		}
	}

	if rgbTbl := tables["rgb"]; rgbTbl != nil {
		for key, rawVal := range rgbTbl {
			switch key {
			case "mode":
				m, ok := rawVal.(string)
				if !ok {
					return AppConfig{}, fmt.Errorf("rgb.mode must be a string")
				}
				mode := strings.ToLower(strings.TrimSpace(m))
				if !ValidRGBModes[mode] {
					return AppConfig{}, fmt.Errorf("invalid rgb.mode %q", mode)
				}
				cfg.RGB.Mode = mode
			case "brightness":
				b, ok := asInt(rawVal)
				if !ok {
					return AppConfig{}, fmt.Errorf("rgb.brightness must be an integer")
				}
				if b < 0 {
					b = 0
				} else if b > 100 {
					b = 100
				}
				cfg.RGB.Brightness = b
			case "color":
				cStr, ok := rawVal.(string)
				if !ok {
					return AppConfig{}, fmt.Errorf("rgb.color must be a hex string")
				}
				c, err := rgb.ParseHex(cStr)
				if err != nil {
					return AppConfig{}, err
				}
				cfg.RGB.Color = c
			case "breathing_period_s":
				p, ok := asFloat(rawVal)
				if !ok {
					return AppConfig{}, fmt.Errorf("rgb.breathing_period_s must be a number")
				}
				if p < 0.5 {
					p = 0.5
				}
				cfg.RGB.BreathingPeriodS = p
			case "leds":
				arr, ok := rawVal.([]any)
				if !ok {
					return AppConfig{}, fmt.Errorf("rgb.leds must be an array of hex strings")
				}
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
			default:
				return AppConfig{}, fmt.Errorf("unknown key [rgb].%s", key)
			}
		}
	}

	if battTbl := tables["rgb.battery"]; battTbl != nil {
		parseCol := func(key string, rawVal any, target *rgb.Color) error {
			s, ok := rawVal.(string)
			if !ok {
				return fmt.Errorf("rgb.battery.%s must be a hex string", key)
			}
			c, err := rgb.ParseHex(s)
			if err != nil {
				return err
			}
			*target = c
			return nil
		}
		for key, rawVal := range battTbl {
			switch key {
			case "high_color":
				if err := parseCol(key, rawVal, &cfg.RGB.Battery.HighColor); err != nil {
					return AppConfig{}, err
				}
			case "mid_color":
				if err := parseCol(key, rawVal, &cfg.RGB.Battery.MidColor); err != nil {
					return AppConfig{}, err
				}
			case "low_color":
				if err := parseCol(key, rawVal, &cfg.RGB.Battery.LowColor); err != nil {
					return AppConfig{}, err
				}
			case "critical_color":
				if err := parseCol(key, rawVal, &cfg.RGB.Battery.CriticalColor); err != nil {
					return AppConfig{}, err
				}
			case "critical_threshold":
				ct, ok := asInt(rawVal)
				if !ok {
					return AppConfig{}, fmt.Errorf("rgb.battery.critical_threshold must be an integer")
				}
				if ct < 1 {
					ct = 1
				} else if ct > 100 {
					ct = 100
				}
				cfg.RGB.Battery.CriticalThreshold = ct
			case "trigger_button":
				var bitPtr *int
				var err error
				switch v := rawVal.(type) {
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
			case "display_seconds":
				ds, ok := asFloat(rawVal)
				if !ok {
					return AppConfig{}, fmt.Errorf("rgb.battery.display_seconds must be a number")
				}
				if ds < 0.5 {
					ds = 0.5
				}
				cfg.RGB.Battery.DisplaySeconds = ds
			case "always_blink_critical":
				ab, ok := rawVal.(bool)
				if !ok {
					return AppConfig{}, fmt.Errorf("rgb.battery.always_blink_critical must be a boolean")
				}
				cfg.RGB.Battery.AlwaysBlinkCritical = ab
			default:
				return AppConfig{}, fmt.Errorf("unknown key [rgb.battery].%s", key)
			}
		}
	}

	if dTbl := tables["daemon"]; dTbl != nil {
		for key, rawVal := range dTbl {
			switch key {
			case "active_profiles":
				arr, ok := rawVal.([]any)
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
			case "battery_poll_seconds":
				poll, ok := asInt(rawVal)
				if !ok {
					return AppConfig{}, fmt.Errorf("daemon.battery_poll_seconds must be an integer")
				}
				if poll < 5 {
					poll = 5
				}
				cfg.Daemon.BatteryPollSeconds = poll
			case "fps":
				fps, ok := asInt(rawVal)
				if !ok {
					return AppConfig{}, fmt.Errorf("daemon.fps must be an integer")
				}
				if fps < 1 {
					fps = 1
				} else if fps > 60 {
					fps = 60
				}
				cfg.Daemon.FPS = fps
			case "device":
				dev, ok := rawVal.(string)
				if !ok {
					return AppConfig{}, fmt.Errorf("daemon.device must be a string")
				}
				cfg.Daemon.Device = dev
			case "dev_index":
				di, ok := asInt(rawVal)
				if !ok {
					return AppConfig{}, fmt.Errorf("daemon.dev_index must be an integer")
				}
				cfg.Daemon.DevIndex = &di
			default:
				return AppConfig{}, fmt.Errorf("unknown key [daemon].%s", key)
			}
		}
	}

	if dbusTbl := tables["dbus"]; dbusTbl != nil {
		for key, rawVal := range dbusTbl {
			switch key {
			case "enabled":
				v, ok := rawVal.(bool)
				if !ok {
					return AppConfig{}, fmt.Errorf("dbus.enabled must be a boolean")
				}
				cfg.DBus.Enabled = v
			case "allow_inactive_profile":
				v, ok := rawVal.(bool)
				if !ok {
					return AppConfig{}, fmt.Errorf("dbus.allow_inactive_profile must be a boolean")
				}
				cfg.DBus.AllowInactiveProfile = v
			default:
				return AppConfig{}, fmt.Errorf("unknown key [dbus].%s", key)
			}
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
			if !devices.IsKnownButtonName(btn) {
				return AppConfig{}, fmt.Errorf("[%s]: unknown button %q", secName, btn)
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
