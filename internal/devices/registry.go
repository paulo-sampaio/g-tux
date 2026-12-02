// SPDX-License-Identifier: GPL-3.0-or-later
// Package devices provides a registry of supported Logitech G HID++ 2.0 mice.
package devices

import (
	"fmt"
	"strconv"
	"strings"
)

// DeviceSpec describes a Logitech G mouse model's identifiers and button layout.
type DeviceSpec struct {
	ID             string
	Name           string
	NameSubstrings []string
	WiredPIDs      []string
	WirelessPIDs   []uint16
	ButtonNames    []string
	SpyBitMap      map[string]int
}

var g502XButtons = []string{
	"left", "right", "middle", "back", "dpi_shift", "forward",
	"dpi_down", "dpi_up", "profile_cycle", "wheel_left", "wheel_right",
}

var g502XBitMap = map[string]int{
	"left": 0, "right": 1, "middle": 2, "back": 3, "dpi_shift": 4, "forward": 5,
	"wheel_left": 6, "wheel_right": 7, "profile_cycle": 8, "dpi_up": 9, "dpi_down": 10,
}

var g502HeroButtons = []string{
	"left", "right", "middle", "back", "forward", "dpi_shift",
	"dpi_down", "dpi_up", "profile_cycle", "wheel_left", "wheel_right",
}

var gProButtons = []string{
	"left", "right", "middle", "back", "forward", "dpi_cycle", "right_back", "right_forward",
}

var gProSuperlightButtons = []string{
	"left", "right", "middle", "back", "forward",
}

var g305Buttons = []string{
	"left", "right", "middle", "back", "forward", "dpi_cycle",
}

var g903Buttons = []string{
	"left", "right", "middle", "back", "forward", "dpi_down", "dpi_up",
	"right_back", "right_forward", "wheel_left", "wheel_right",
}

// AllSpecs lists all built-in Logitech G mouse definitions.
var AllSpecs = []DeviceSpec{
	{
		ID:             "g502x-plus",
		Name:           "Logitech G502 X Plus",
		NameSubstrings: []string{"G502 X PLUS"},
		WiredPIDs:      []string{"c095"},
		WirelessPIDs:   []uint16{0x4099},
		ButtonNames:    g502XButtons,
		SpyBitMap:      g502XBitMap,
	},
	{
		ID:             "g502x-lightspeed",
		Name:           "Logitech G502 X Lightspeed",
		NameSubstrings: []string{"G502 X LIGHTSPEED"},
		WiredPIDs:      []string{"c094"},
		WirelessPIDs:   []uint16{0x4098},
		ButtonNames:    g502XButtons,
		SpyBitMap:      g502XBitMap,
	},
	{
		ID:             "g502x",
		Name:           "Logitech G502 X",
		NameSubstrings: []string{"G502 X"},
		WiredPIDs:      []string{"c099"},
		ButtonNames:    g502XButtons,
		SpyBitMap:      g502XBitMap,
	},
	{
		ID:             "g502-lightspeed",
		Name:           "Logitech G502 Lightspeed",
		NameSubstrings: []string{"G502 LIGHTSPEED"},
		WiredPIDs:      []string{"c08d"},
		WirelessPIDs:   []uint16{0x407f},
		ButtonNames:    g502HeroButtons,
	},
	{
		ID:             "g502-hero",
		Name:           "Logitech G502 Hero",
		NameSubstrings: []string{"G502 HERO"},
		WiredPIDs:      []string{"c08b"},
		ButtonNames:    g502HeroButtons,
	},
	{
		ID:             "g-pro-x-superlight-2",
		Name:           "Logitech G Pro X Superlight 2",
		NameSubstrings: []string{"PRO X SUPERLIGHT 2", "SUPERLIGHT 2"},
		WiredPIDs:      []string{"c09b"},
		WirelessPIDs:   []uint16{0x40a4},
		ButtonNames:    gProSuperlightButtons,
	},
	{
		ID:             "g-pro-x-superlight",
		Name:           "Logitech G Pro X Superlight",
		NameSubstrings: []string{"PRO X SUPERLIGHT", "SUPERLIGHT"},
		WirelessPIDs:   []uint16{0x4093},
		ButtonNames:    gProSuperlightButtons,
	},
	{
		ID:             "g-pro-wireless",
		Name:           "Logitech G Pro Wireless",
		NameSubstrings: []string{"G PRO WIRELESS", "PRO WIRELESS"},
		WiredPIDs:      []string{"c088"},
		WirelessPIDs:   []uint16{0x4079},
		ButtonNames:    gProButtons,
	},
	{
		ID:             "g305",
		Name:           "Logitech G305 / G304 Lightspeed",
		NameSubstrings: []string{"G305", "G304"},
		WirelessPIDs:   []uint16{0x4074},
		ButtonNames:    g305Buttons,
	},
	{
		ID:             "g903",
		Name:           "Logitech G903 Lightspeed",
		NameSubstrings: []string{"G903"},
		WiredPIDs:      []string{"c086", "c091"},
		ButtonNames:    g903Buttons,
	},
	{
		ID:             "g203-lightsync",
		Name:           "Logitech G203 / G102 Lightsync",
		NameSubstrings: []string{"G203", "G102"},
		WiredPIDs:      []string{"c092"},
		ButtonNames:    g305Buttons,
	},
}

// GenericSpec returns a fallback DeviceSpec with button1..buttonN names.
func GenericSpec(buttonCount int) DeviceSpec {
	if buttonCount <= 0 {
		buttonCount = 5
	}
	names := make([]string, buttonCount)
	base := []string{"left", "right", "middle", "back", "forward"}
	for i := 0; i < buttonCount; i++ {
		if i < len(base) {
			names[i] = base[i]
		} else {
			names[i] = fmt.Sprintf("button%d", i+1)
		}
	}
	return DeviceSpec{
		ID:          "generic-hidpp",
		Name:        "Generic Logitech HID++ Mouse",
		ButtonNames: names,
	}
}

// Lookup resolves a DeviceSpec by wireless PID -> device name -> wired PID -> GenericSpec.
func Lookup(deviceName, usbPID string, wirelessPID uint16, buttonCount int) DeviceSpec {
	if wirelessPID != 0 {
		for _, spec := range AllSpecs {
			for _, wpid := range spec.WirelessPIDs {
				if wpid == wirelessPID {
					return spec
				}
			}
		}
	}
	upperName := strings.ToUpper(deviceName)
	if upperName != "" {
		for _, spec := range AllSpecs {
			for _, sub := range spec.NameSubstrings {
				if strings.Contains(upperName, strings.ToUpper(sub)) {
					return spec
				}
			}
		}
	}
	lowerPID := strings.ToLower(usbPID)
	if lowerPID != "" {
		for _, spec := range AllSpecs {
			for _, p := range spec.WiredPIDs {
				if p == lowerPID {
					return spec
				}
			}
		}
	}
	return GenericSpec(buttonCount)
}

// IsKnownButtonName reports whether name matches a button in any registered DeviceSpec or button1..button16.
func IsKnownButtonName(name string) bool {
	cleaned := strings.ToLower(strings.TrimSpace(name))
	if cleaned == "" {
		return false
	}
	for _, spec := range AllSpecs {
		for _, b := range spec.ButtonNames {
			if b == cleaned {
				return true
			}
		}
	}
	if strings.HasPrefix(cleaned, "button") {
		n, err := strconv.Atoi(strings.TrimPrefix(cleaned, "button"))
		return err == nil && n >= 1 && n <= 16
	}
	return false
}
