// SPDX-License-Identifier: GPL-3.0-or-later
// Package rgb implements PerKeyLightingV2 (0x8081) control and frame generators.
package rgb

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/paulo-sampaio/g-tux/internal/hidpp"
)

// Color represents an 8-bit RGB color.
type Color struct {
	R uint8
	G uint8
	B uint8
}

// Hex returns the lowercase #rrggbb string representation.
func (c Color) Hex() string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// ButtonBitMap maps logical G502 X Plus button names to big-endian 0x8110 bit indices.
var ButtonBitMap = map[string]int{
	"left":          0,
	"right":         1,
	"middle":        2,
	"back":          3,
	"dpi_shift":     4,
	"forward":       5,
	"wheel_left":    6,
	"wheel_right":   7,
	"profile_cycle": 8,
	"dpi_up":        9,
	"dpi_down":      10,
}

// BatteryConfig configures on-demand battery-gauge RGB rendering.
type BatteryConfig struct {
	HighColor           Color
	MidColor            Color
	LowColor            Color
	CriticalColor       Color
	CriticalThreshold   int
	TriggerButton       *int
	DisplaySeconds      float64
	AlwaysBlinkCritical bool
}

// DefaultBatteryConfig returns the default battery-gauge settings.
func DefaultBatteryConfig() BatteryConfig {
	trig := 4 // dpi_shift
	return BatteryConfig{
		HighColor:           Color{0, 255, 0},
		MidColor:            Color{255, 208, 0},
		LowColor:            Color{255, 102, 0},
		CriticalColor:       Color{255, 0, 0},
		CriticalThreshold:   10,
		TriggerButton:       &trig,
		DisplaySeconds:      5.0,
		AlwaysBlinkCritical: true,
	}
}

// ParseHex parses a 6-digit hex color string (with or without leading '#').
func ParseHex(s string) (Color, error) {
	cleaned := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(cleaned) != 6 {
		return Color{}, fmt.Errorf("invalid hex color %q: expected 6 hex digits", s)
	}
	v, err := strconv.ParseUint(cleaned, 16, 32)
	if err != nil {
		return Color{}, fmt.Errorf("invalid hex color %q: %w", s, err)
	}
	return Color{
		R: uint8((v >> 16) & 0xFF),
		G: uint8((v >> 8) & 0xFF),
		B: uint8(v & 0xFF),
	}, nil
}

// ParseButtonBit parses a button name ("dpi_shift", "none") or bit index (0..15).
func ParseButtonBit(s string) (*int, error) {
	cleaned := strings.ToLower(strings.TrimSpace(s))
	switch cleaned {
	case "", "none", "off", "disabled":
		return nil, nil
	}
	if bit, ok := ButtonBitMap[cleaned]; ok {
		b := bit
		return &b, nil
	}
	if idx, err := strconv.Atoi(cleaned); err == nil && idx >= 0 && idx <= 15 {
		return &idx, nil
	}
	return nil, fmt.Errorf("unknown button %q", s)
}

// DecodeButtonMask decodes the big-endian uint16 button bitmask from a 0x8110 event.
func DecodeButtonMask(payload []byte) uint16 {
	if len(payload) < 2 {
		return 0
	}
	return (uint16(payload[0]) << 8) | uint16(payload[1])
}

// ParseZonePresence parses 0x8081 fn 0 (get_rgb_zone_presence) 14-byte bitmask into 0-indexed zone IDs.
func ParseZonePresence(payload []byte, page int) []int {
	if len(payload) < 3 {
		return nil
	}
	end := 16
	if len(payload) < end {
		end = len(payload)
	}
	bitmask := payload[2:end]
	var zones []int
	for byteIdx, b := range bitmask {
		if b == 0 {
			continue
		}
		for bitIdx := 0; bitIdx < 8; bitIdx++ {
			if (b & (1 << bitIdx)) != 0 {
				zoneID := page*112 + byteIdx*8 + bitIdx
				if zoneID != 0xFF {
					zones = append(zones, zoneID)
				}
			}
		}
	}
	return zones
}

// ScaleColor scales c by a 0..100 brightness percentage.
func ScaleColor(c Color, brightness float64) Color {
	factor := brightness / 100.0
	if factor < 0 {
		factor = 0
	} else if factor > 1 {
		factor = 1
	}
	return Color{
		R: clampByte(math.Round(float64(c.R) * factor)),
		G: clampByte(math.Round(float64(c.G) * factor)),
		B: clampByte(math.Round(float64(c.B) * factor)),
	}
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

// ComputeSolidFrame computes a uniform solid-color frame for all zones.
func ComputeSolidFrame(zones []int, c Color, brightness int) map[int]Color {
	scaled := ScaleColor(c, float64(brightness))
	frame := make(map[int]Color, len(zones))
	for _, z := range zones {
		frame[z] = scaled
	}
	return frame
}

// ComputePerLEDFrame computes a per-LED frame; zones without a color are turned off.
func ComputePerLEDFrame(zones []int, colors []Color, brightness int) map[int]Color {
	frame := make(map[int]Color, len(zones))
	for i, z := range zones {
		var raw Color
		if i < len(colors) {
			raw = colors[i]
		}
		frame[z] = ScaleColor(raw, float64(brightness))
	}
	return frame
}

// ComputeBreathingColor computes a gamma-corrected (2.2) cosine breathing color with zero heap allocations.
func ComputeBreathingColor(c Color, phase float64, brightness, minBrightness int) Color {
	p := phase - math.Floor(phase)
	linear := 0.5 * (1.0 - math.Cos(2.0*math.Pi*p))
	wave := math.Pow(linear, 2.2)

	maxB := brightness
	if maxB < 0 {
		maxB = 0
	} else if maxB > 100 {
		maxB = 100
	}
	eff := float64(minBrightness) + float64(maxB-minBrightness)*wave
	if brightness <= 0 {
		eff = 0
	}
	return ScaleColor(c, eff)
}

// ComputeBreathingFrame computes a gamma-corrected (2.2) cosine breathing frame.
func ComputeBreathingFrame(zones []int, c Color, phase float64, brightness, minBrightness int) map[int]Color {
	scaled := ComputeBreathingColor(c, phase, brightness, minBrightness)
	frame := make(map[int]Color, len(zones))
	for _, z := range zones {
		frame[z] = scaled
	}
	return frame
}

// ComputeBatteryFrame computes a battery-gauge frame (1 LED per 10%, red blink < threshold).
func ComputeBatteryFrame(zones []int, level int, chargingCode byte, phase float64, cfg BatteryConfig, brightness int) map[int]Color {
	frame := make(map[int]Color, len(zones))
	if len(zones) == 0 {
		return frame
	}
	p := phase - math.Floor(phase)

	if level < cfg.CriticalThreshold {
		var crit Color
		if p < 0.5 {
			crit = ScaleColor(cfg.CriticalColor, float64(brightness))
		}
		for _, z := range zones {
			frame[z] = crit
		}
		return frame
	}

	litCount := level / 10
	if litCount < 1 {
		litCount = 1
	}
	if litCount > len(zones) {
		litCount = len(zones)
	}

	base := cfg.LowColor
	if level >= 60 {
		base = cfg.HighColor
	} else if level >= 30 {
		base = cfg.MidColor
	}

	litColor := ScaleColor(base, float64(brightness))
	for i, z := range zones {
		if i < litCount {
			frame[z] = litColor
		} else {
			frame[z] = Color{}
		}
	}

	if chargingCode == 1 || chargingCode == 2 || chargingCode == 4 {
		topZone := zones[litCount-1]
		wave := 0.5 * (1.0 - math.Cos(2.0*math.Pi*p))
		pulseB := float64(brightness) * (0.2 + 0.8*wave)
		frame[topZone] = ScaleColor(base, pulseB)
	}
	return frame
}

// Backend is a unified RGB lighting interface across Logitech HID++ 2.0 features
// (0x8081 PerKeyLightingV2, 0x8071 RgbEffects, and 0x8070 ColorLedEffects).
type Backend interface {
	Name() string
	GetZones() ([]int, error)
	ClaimSwControl()
	ReleaseSwControl()
	ApplyFrame(frame map[int]Color, persist bool) error
	ApplyUniformColor(zones []int, col Color, persist bool) error
}

// Name returns the backend identifier.
func (c *Controller) Name() string {
	return "0x8081(PerKeyLightingV2)"
}

// Controller drives PerKeyLightingV2 (0x8081) on a HID++ device.
type Controller struct {
	dev                  *hidpp.Device
	devIdx               byte
	feat8081             byte
	feat8071             *byte
	zonesCache           []int
	singleValueSupported bool
}

// NewController creates a new 0x8081 RGB controller.
func NewController(dev *hidpp.Device, devIdx, feat8081 byte, feat8071 *byte) *Controller {
	return &Controller{
		dev:                  dev,
		devIdx:               devIdx,
		feat8081:             feat8081,
		feat8071:             feat8071,
		singleValueSupported: true,
	}
}

// GetZones discovers active 0-indexed LED zone IDs via 0x8081 fn 0.
func (c *Controller) GetZones() ([]int, error) {
	if c.zonesCache != nil {
		out := make([]int, len(c.zonesCache))
		copy(out, c.zonesCache)
		return out, nil
	}
	var zones []int
	for page := 0; page < 4; page++ {
		payload, err := c.dev.Request(c.devIdx, c.feat8081, 0x00, []byte{byte(page)}, time.Second, 1)
		if err != nil {
			return nil, err
		}
		pz := ParseZonePresence(payload, page)
		if len(pz) == 0 {
			break
		}
		zones = append(zones, pz...)
	}
	c.zonesCache = zones
	out := make([]int, len(zones))
	copy(out, zones)
	return out, nil
}

// ClaimSwControl best-effort claims software RGB control via 0x8071 fn 5.
func (c *Controller) ClaimSwControl() {
	if c.feat8071 != nil {
		_ = c.dev.SetSwControl(c.devIdx, *c.feat8071, true)
	}
}

// ReleaseSwControl best-effort releases software RGB control back to onboard profile.
func (c *Controller) ReleaseSwControl() {
	if c.feat8071 != nil {
		_ = c.dev.SetSwControl(c.devIdx, *c.feat8071, false)
	}
}

// ApplyFrame stages all zone colors via 0x8081 fn 1 (4 zones/packet) and commits via fn 7.
func (c *Controller) ApplyFrame(frame map[int]Color, persist bool) error {
	keys := make([]int, 0, len(frame))
	for k := range frame {
		keys = append(keys, k)
	}
	sort.Ints(keys)

	for off := 0; off < len(keys); off += 4 {
		end := off + 4
		if end > len(keys) {
			end = len(keys)
		}
		chunk := keys[off:end]
		var buf [16]byte
		for slot := 0; slot < 4; slot++ {
			z := chunk[len(chunk)-1]
			if slot < len(chunk) {
				z = chunk[slot]
			}
			col := frame[z]
			base := slot * 4
			buf[base] = byte(z & 0xFF)
			buf[base+1] = col.R
			buf[base+2] = col.G
			buf[base+3] = col.B
		}
		if _, err := c.dev.Request(c.devIdx, c.feat8081, 0x01, buf[:], time.Second, 1); err != nil {
			return err
		}
	}

	var commit byte
	if persist {
		commit = 0x01
	}
	_, err := c.dev.Request(c.devIdx, c.feat8081, 0x07, []byte{commit, 0x00, 0x00}, time.Second, 1)
	return err
}

// ApplyUniformColor sets one color across all zones via 0x8081 fn 6 (2 packets) with fn 1 fallback.
func (c *Controller) ApplyUniformColor(zones []int, col Color, persist bool) error {
	if c.singleValueSupported && len(zones) >= 1 && len(zones) <= 13 {
		var buf [16]byte
		for i := range buf {
			buf[i] = 0xFF
		}
		buf[0] = col.R
		buf[1] = col.G
		buf[2] = col.B
		for i, z := range zones {
			buf[3+i] = byte(z & 0xFF)
		}
		_, err := c.dev.Request(c.devIdx, c.feat8081, 0x06, buf[:], time.Second, 1)
		if err == nil {
			var commit byte
			if persist {
				commit = 0x01
			}
			_, err = c.dev.Request(c.devIdx, c.feat8081, 0x07, []byte{commit, 0x00, 0x00}, time.Second, 1)
			return err
		}
		var herr *hidpp.HidppError
		if errors.As(err, &herr) {
			c.singleValueSupported = false
		} else {
			return err
		}
	}

	frame := make(map[int]Color, len(zones))
	for _, z := range zones {
		frame[z] = col
	}
	return c.ApplyFrame(frame, persist)
}

// RgbEffectsController drives legacy cluster-based 0x8071 (v0/v1) RGB devices.
type RgbEffectsController struct {
	dev        *hidpp.Device
	devIdx     byte
	feat8071   byte
	zonesCache []int
}

// NewRgbEffectsController creates a 0x8071 cluster RGB controller.
func NewRgbEffectsController(dev *hidpp.Device, devIdx, feat8071 byte) *RgbEffectsController {
	return &RgbEffectsController{dev: dev, devIdx: devIdx, feat8071: feat8071}
}

func (c *RgbEffectsController) Name() string { return "0x8071(RgbEffects)" }

func (c *RgbEffectsController) GetZones() ([]int, error) {
	if c.zonesCache != nil {
		return append([]int(nil), c.zonesCache...), nil
	}
	resp, err := c.dev.Request(c.devIdx, c.feat8071, 0x00, nil, time.Second, 1)
	if err != nil {
		return nil, err
	}
	if len(resp) < 1 {
		return nil, errors.New("0x8071 getZones: empty response")
	}
	count := int(resp[0])
	zones := make([]int, count)
	for i := 0; i < count; i++ {
		zones[i] = i
	}
	c.zonesCache = zones
	return append([]int(nil), zones...), nil
}

func (c *RgbEffectsController) ClaimSwControl() {
	_, _ = c.dev.Request(c.devIdx, c.feat8071, 0x03, []byte{0x01}, time.Second, 1)
}

func (c *RgbEffectsController) ReleaseSwControl() {
	_, _ = c.dev.Request(c.devIdx, c.feat8071, 0x03, []byte{0x00}, time.Second, 1)
}

func (c *RgbEffectsController) ApplyFrame(frame map[int]Color, persist bool) error {
	keys := make([]int, 0, len(frame))
	for k := range frame {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, z := range keys {
		col := frame[z]
		params := []byte{byte(z), 0x01, col.R, col.G, col.B, 0x00, 100}
		if _, err := c.dev.Request(c.devIdx, c.feat8071, 0x02, params, time.Second, 1); err != nil {
			return err
		}
	}
	return nil
}

func (c *RgbEffectsController) ApplyUniformColor(zones []int, col Color, persist bool) error {
	frame := make(map[int]Color, len(zones))
	for _, z := range zones {
		frame[z] = col
	}
	return c.ApplyFrame(frame, persist)
}

// ColorLedController drives legacy 0x8070 (ColorLedEffects) RGB devices (G502 Hero, G Pro, G203, etc.).
type ColorLedController struct {
	dev        *hidpp.Device
	devIdx     byte
	feat8070   byte
	zonesCache []int
}

// NewColorLedController creates a 0x8070 ColorLedEffects controller.
func NewColorLedController(dev *hidpp.Device, devIdx, feat8070 byte) *ColorLedController {
	return &ColorLedController{dev: dev, devIdx: devIdx, feat8070: feat8070}
}

func (c *ColorLedController) Name() string { return "0x8070(ColorLedEffects)" }

func (c *ColorLedController) GetZones() ([]int, error) {
	if c.zonesCache != nil {
		return append([]int(nil), c.zonesCache...), nil
	}
	resp, err := c.dev.Request(c.devIdx, c.feat8070, 0x00, nil, time.Second, 1)
	if err != nil {
		return nil, err
	}
	if len(resp) < 1 {
		return nil, errors.New("0x8070 getZones: empty response")
	}
	count := int(resp[0])
	zones := make([]int, count)
	for i := 0; i < count; i++ {
		zones[i] = i
	}
	c.zonesCache = zones
	return append([]int(nil), zones...), nil
}

func (c *ColorLedController) ClaimSwControl() {
	_, _ = c.dev.Request(c.devIdx, c.feat8070, 0x08, []byte{0x01}, time.Second, 1)
}

func (c *ColorLedController) ReleaseSwControl() {
	_, _ = c.dev.Request(c.devIdx, c.feat8070, 0x08, []byte{0x00}, time.Second, 1)
}

func (c *ColorLedController) ApplyFrame(frame map[int]Color, persist bool) error {
	keys := make([]int, 0, len(frame))
	for k := range frame {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, z := range keys {
		col := frame[z]
		params := []byte{byte(z), 0x01, col.R, col.G, col.B, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
		if _, err := c.dev.Request(c.devIdx, c.feat8070, 0x03, params, time.Second, 1); err != nil {
			return err
		}
	}
	return nil
}

func (c *ColorLedController) ApplyUniformColor(zones []int, col Color, persist bool) error {
	frame := make(map[int]Color, len(zones))
	for _, z := range zones {
		frame[z] = col
	}
	return c.ApplyFrame(frame, persist)
}

// AutoSelectBackend probes 0x8081 -> 0x8071 -> 0x8070 and returns the best RGB Backend.
func AutoSelectBackend(dev *hidpp.Device, devIdx byte) (Backend, error) {
	var f8071Ptr *byte
	if f8071, err := dev.GetFeature(devIdx, 0x8071); err == nil && f8071 != nil {
		v := f8071.Index
		f8071Ptr = &v
	}
	if f8081, err := dev.GetFeature(devIdx, 0x8081); err == nil && f8081 != nil {
		return NewController(dev, devIdx, f8081.Index, f8071Ptr), nil
	}
	if f8071Ptr != nil {
		c := NewRgbEffectsController(dev, devIdx, *f8071Ptr)
		if zones, err := c.GetZones(); err == nil && len(zones) > 0 {
			return c, nil
		}
	}
	if f8070, err := dev.GetFeature(devIdx, 0x8070); err == nil && f8070 != nil {
		return NewColorLedController(dev, devIdx, f8070.Index), nil
	}
	return nil, errors.New("no supported RGB feature (0x8081, 0x8071, 0x8070) found on device")
}
