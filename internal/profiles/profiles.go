// SPDX-License-Identifier: GPL-3.0-or-later
// Package profiles implements Logitech OnboardProfiles (0x8100, format 5) read/write, decoding, and remapping.
package profiles

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/paulo-sampaio/g-tux/internal/hidpp"
)

// ButtonNames lists the 11 physical G502 X Plus buttons in format-5 sector order.
var ButtonNames = []string{
	"left",
	"right",
	"middle",
	"back",
	"dpi_shift",
	"forward",
	"dpi_down",
	"dpi_up",
	"profile_cycle",
	"wheel_left",
	"wheel_right",
}

var mouseButtonBits = map[uint16]string{
	0x0001: "left",
	0x0002: "right",
	0x0004: "middle",
	0x0008: "back",
	0x0010: "forward",
}

var mouseButtonCodes = map[string]uint16{
	"left":    0x0001,
	"right":   0x0002,
	"middle":  0x0004,
	"back":    0x0008,
	"forward": 0x0010,
}

var specialActions = map[byte]string{
	0x01: "dpi_down",
	0x02: "dpi_up",
	0x03: "wheel_left",
	0x04: "wheel_right",
	0x05: "dpi_cycle",
	0x07: "dpi_shift",
	0x0A: "profile_cycle",
	0x0B: "g_shift",
}

var specialActionCodes = map[string]byte{
	"dpi_down":      0x01,
	"dpi_up":        0x02,
	"wheel_left":    0x03,
	"wheel_right":   0x04,
	"dpi_cycle":     0x05,
	"dpi_shift":     0x07,
	"profile_cycle": 0x0A,
	"g_shift":       0x0B,
}

var modifierBits = map[string]byte{
	"ctrl":   0x01,
	"lctrl":  0x01,
	"shift":  0x02,
	"lshift": 0x02,
	"alt":    0x04,
	"lalt":   0x04,
	"super":  0x08,
	"meta":   0x08,
	"win":    0x08,
	"lsuper": 0x08,
	"rctrl":  0x10,
	"rshift": 0x20,
	"ralt":   0x40,
	"rsuper": 0x80,
}

var consumerCodes = map[string]uint16{
	"play_pause": 0x00CD,
	"next_track": 0x00B5,
	"prev_track": 0x00B6,
	"stop":       0x00B7,
	"vol_up":     0x00E9,
	"vol_down":   0x00EA,
	"mute":       0x00E2,
}

var consumerNames = map[uint16]string{
	0x00CD: "play_pause",
	0x00B5: "next_track",
	0x00B6: "prev_track",
	0x00B7: "stop",
	0x00E9: "vol_up",
	0x00EA: "vol_down",
	0x00E2: "mute",
}

var hidKeyUsages = map[string]byte{
	"a": 0x04, "b": 0x05, "c": 0x06, "d": 0x07, "e": 0x08, "f": 0x09,
	"g": 0x0A, "h": 0x0B, "i": 0x0C, "j": 0x0D, "k": 0x0E, "l": 0x0F,
	"m": 0x10, "n": 0x11, "o": 0x12, "p": 0x13, "q": 0x14, "r": 0x15,
	"s": 0x16, "t": 0x17, "u": 0x18, "v": 0x19, "w": 0x1A, "x": 0x1B,
	"y": 0x1C, "z": 0x1D,
	"1": 0x1E, "2": 0x1F, "3": 0x20, "4": 0x21, "5": 0x22,
	"6": 0x23, "7": 0x24, "8": 0x25, "9": 0x26, "0": 0x27,
	"enter": 0x28, "return": 0x28, "esc": 0x29, "escape": 0x29,
	"backspace": 0x2A, "tab": 0x2B, "space": 0x2C,
	"minus": 0x2D, "equal": 0x2E, "lbracket": 0x2F, "rbracket": 0x30,
	"backslash": 0x31, "semicolon": 0x33, "apostrophe": 0x34, "grave": 0x35,
	"comma": 0x36, "period": 0x37, "slash": 0x38, "capslock": 0x39,
	"f1": 0x3A, "f2": 0x3B, "f3": 0x3C, "f4": 0x3D, "f5": 0x3E, "f6": 0x3F,
	"f7": 0x40, "f8": 0x41, "f9": 0x42, "f10": 0x43, "f11": 0x44, "f12": 0x45,
	"printscreen": 0x46, "scrolllock": 0x47, "pause": 0x48,
	"insert": 0x49, "home": 0x4A, "pageup": 0x4B, "delete": 0x4C, "end": 0x4D, "pagedown": 0x4E,
	"right_arrow": 0x4F, "left_arrow": 0x50, "down": 0x51, "up": 0x52,
	"f13": 0x68, "f14": 0x69, "f15": 0x6A, "f16": 0x6B, "f17": 0x6C, "f18": 0x6D,
	"f19": 0x6E, "f20": 0x6F, "f21": 0x70, "f22": 0x71, "f23": 0x72, "f24": 0x73,
}

var hidUsageNames = func() map[byte]string {
	rev := make(map[byte]string, len(hidKeyUsages))
	for k, v := range hidKeyUsages {
		if k == "return" || k == "escape" {
			continue
		}
		rev[v] = k
	}
	return rev
}()

// DirectoryEntry represents one slot in sector 0.
type DirectoryEntry struct {
	Slot     int  `json:"slot"`
	Sector   int  `json:"sector"`
	Enabled  bool `json:"enabled"`
	Reserved byte `json:"reserved"`
}

// OnboardProfile represents a decoded onboard profile sector.
type OnboardProfile struct {
	Slot             int               `json:"slot"`
	ReportRateHz     int               `json:"report_rate_hz"`
	DefaultDPIIndex  int               `json:"default_dpi_index"`
	SwitchedDPIIndex int               `json:"switched_dpi_index"`
	DPIStages        []int             `json:"dpi_stages"`
	DimTimeoutS      int               `json:"dim_timeout_s"`
	OffTimeoutS      int               `json:"off_timeout_s"`
	Buttons          map[string]string `json:"buttons"`
	GShiftButtons    map[string]string `json:"gshift_buttons"`
}

// ProfileDescription holds metadata from 0x8100 fn 0 (getDescription).
type ProfileDescription struct {
	MemoryModelID   byte
	ProfileFormatID byte
	MacroFormatID   byte
	ProfileCount    int
	ButtonCount     int
	SectorCount     int
	SectorSize      int
}

// ProfileLayout defines byte offsets and button names for a profile format.
type ProfileLayout struct {
	FormatID         byte
	ButtonNames      []string
	PrimaryOffset    int
	GShiftOffset     int
	DimTimeoutOffset int
	OffTimeoutOffset int
}

// ParseDescription parses the 16-byte response from 0x8100 fn 0.
func ParseDescription(resp []byte) ProfileDescription {
	desc := ProfileDescription{
		ProfileFormatID: 5,
		ProfileCount:    5,
		ButtonCount:     len(ButtonNames),
		SectorSize:      255,
	}
	if len(resp) >= 9 {
		desc.MemoryModelID = resp[0]
		if resp[1] > 0 {
			desc.ProfileFormatID = resp[1]
		}
		desc.MacroFormatID = resp[2]
		if resp[3] > 0 {
			desc.ProfileCount = int(resp[3])
		}
		if resp[5] > 0 {
			desc.ButtonCount = int(resp[5])
		}
		desc.SectorCount = int(resp[6])
		if sz := int(binary.BigEndian.Uint16(resp[7:9])); sz > 0 {
			desc.SectorSize = sz
		}
	}
	return desc
}

// GetDescription queries 0x8100 fn 0 on a live device.
func GetDescription(dev *hidpp.Device, devIdx, featIdx byte) (ProfileDescription, error) {
	resp, err := dev.Request(devIdx, featIdx, 0x00, nil, time.Second, 1)
	if err != nil {
		return ProfileDescription{}, err
	}
	return ParseDescription(resp), nil
}

// LayoutForFormat returns the sector byte offsets for a given 0x8100 profileFormatId.
func LayoutForFormat(formatID byte, names []string) ProfileLayout {
	if len(names) == 0 {
		names = ButtonNames
	}
	switch formatID {
	case 1:
		return ProfileLayout{
			FormatID:         1,
			ButtonNames:      names,
			PrimaryOffset:    0x18,
			GShiftOffset:     0x58,
			DimTimeoutOffset: -1,
			OffTimeoutOffset: -1,
		}
	case 2, 3, 4:
		return ProfileLayout{
			FormatID:         formatID,
			ButtonNames:      names,
			PrimaryOffset:    0x20,
			GShiftOffset:     0x60,
			DimTimeoutOffset: 0x1C,
			OffTimeoutOffset: 0x1E,
		}
	default:
		return ProfileLayout{
			FormatID:         formatID,
			ButtonNames:      names,
			PrimaryOffset:    0x20,
			GShiftOffset:     0x50,
			DimTimeoutOffset: 0x1C,
			OffTimeoutOffset: 0x1E,
		}
	}
}

// CRC16CCITT computes CRC-16/CCITT-FALSE (poly 0x1021, init 0xFFFF).
func CRC16CCITT(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if (crc & 0x8000) != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// VerifySectorCRC validates the trailing big-endian CRC-16/CCITT on a profile sector.
func VerifySectorCRC(data []byte) bool {
	if len(data) < 2 {
		return false
	}
	stored := binary.BigEndian.Uint16(data[len(data)-2:])
	return CRC16CCITT(data[:len(data)-2]) == stored
}

// ButtonIndexInList returns the 0-based index of name in buttonNames.
func ButtonIndexInList(name string, buttonNames []string) (int, error) {
	cleaned := strings.ToLower(strings.TrimSpace(name))
	for i, n := range buttonNames {
		if n == cleaned {
			return i, nil
		}
	}
	return -1, fmt.Errorf("unknown button %q; expected one of %v", name, buttonNames)
}

// ButtonIndex returns the 0..10 format-5 index for a physical button name.
func ButtonIndex(name string) (int, error) {
	return ButtonIndexInList(name, ButtonNames)
}

// DecodeBinding decodes a 4-byte onboard profile button binding.
func DecodeBinding(raw4 []byte) string {
	if len(raw4) < 4 {
		return "raw:" + hex.EncodeToString(raw4)
	}
	if raw4[0] == 0xFF && raw4[1] == 0xFF && raw4[2] == 0xFF && raw4[3] == 0xFF {
		return "disabled"
	}
	b0, b1, b2, b3 := raw4[0], raw4[1], raw4[2], raw4[3]
	if b0 == 0x80 && b1 == 0x01 {
		mask := (uint16(b2) << 8) | uint16(b3)
		if name, ok := mouseButtonBits[mask]; ok {
			return name
		}
		var names []string
		for bit := 0; bit < 16; bit++ {
			if (mask & (1 << bit)) != 0 {
				names = append(names, fmt.Sprintf("button%d", bit+1))
			}
		}
		if len(names) > 0 {
			return strings.Join(names, "+")
		}
		return fmt.Sprintf("mouse:0x%04X", mask)
	}
	if b0 == 0x80 && b1 == 0x02 {
		var mods []string
		modNames := []string{"lctrl", "lshift", "lalt", "lsuper", "rctrl", "rshift", "ralt", "rsuper"}
		for i, name := range modNames {
			if (b2 & (1 << i)) != 0 {
				mods = append(mods, name)
			}
		}
		keyPart := hidUsageNames[b3]
		if keyPart == "" {
			keyPart = fmt.Sprintf("hid:0x%02X", b3)
		}
		mods = append(mods, keyPart)
		return strings.Join(mods, "+")
	}
	if b0 == 0x80 && b1 == 0x03 {
		code := (uint16(b2) << 8) | uint16(b3)
		if name, ok := consumerNames[code]; ok {
			return name
		}
		return fmt.Sprintf("consumer:0x%04X", code)
	}
	if b0 == 0x90 {
		if name, ok := specialActions[b1]; ok {
			return name
		}
		return fmt.Sprintf("special:0x%02X", b1)
	}
	return "raw:" + hex.EncodeToString(raw4)
}

// EncodeBinding encodes a human-readable action spec into a 4-byte format-5 binding.
func EncodeBinding(spec string) ([4]byte, error) {
	var out [4]byte
	s := strings.ToLower(strings.TrimSpace(spec))
	if s == "" {
		return out, fmt.Errorf("empty button action")
	}
	if s == "disabled" || s == "none" {
		return [4]byte{0xFF, 0xFF, 0xFF, 0xFF}, nil
	}
	if strings.HasPrefix(s, "raw:") {
		rawHex := strings.TrimPrefix(s, "raw:")
		b, err := hex.DecodeString(rawHex)
		if err != nil || len(b) != 4 {
			return out, fmt.Errorf("invalid raw binding %q: expected 8 hex chars", spec)
		}
		copy(out[:], b)
		return out, nil
	}
	if strings.HasPrefix(s, "special:") {
		codeStr := strings.TrimPrefix(s, "special:")
		v, err := strconv.ParseUint(codeStr, 0, 8)
		if err != nil {
			return out, fmt.Errorf("invalid special code %q: %w", spec, err)
		}
		return [4]byte{0x90, byte(v), 0x00, 0x00}, nil
	}
	if code, ok := specialActionCodes[s]; ok {
		return [4]byte{0x90, code, 0x00, 0x00}, nil
	}
	if mask, ok := mouseButtonCodes[s]; ok {
		return [4]byte{0x80, 0x01, byte(mask >> 8), byte(mask)}, nil
	}
	if strings.HasPrefix(s, "button") {
		nStr := strings.TrimPrefix(s, "button")
		n, err := strconv.Atoi(nStr)
		if err != nil || n < 1 || n > 16 {
			return out, fmt.Errorf("invalid mouse button %q (expected button1..button16)", spec)
		}
		mask := uint16(1) << uint(n-1)
		return [4]byte{0x80, 0x01, byte(mask >> 8), byte(mask)}, nil
	}
	if code, ok := consumerCodes[s]; ok {
		return [4]byte{0x80, 0x03, byte(code >> 8), byte(code)}, nil
	}
	if strings.HasPrefix(s, "consumer:") {
		v, err := strconv.ParseUint(strings.TrimPrefix(s, "consumer:"), 0, 16)
		if err != nil {
			return out, fmt.Errorf("invalid consumer code %q: %w", spec, err)
		}
		return [4]byte{0x80, 0x03, byte(v >> 8), byte(v)}, nil
	}

	// Keyboard key or modifier+key combo (e.g. "ctrl+c", "ctrl+shift+t", "f13")
	parts := strings.Split(s, "+")
	var modMask byte
	for _, m := range parts[:len(parts)-1] {
		bit, ok := modifierBits[strings.TrimSpace(m)]
		if !ok {
			return out, fmt.Errorf("unknown modifier %q in %q", m, spec)
		}
		modMask |= bit
	}
	keyPart := strings.TrimSpace(parts[len(parts)-1])
	var usage byte
	if strings.HasPrefix(keyPart, "hid:") {
		v, err := strconv.ParseUint(strings.TrimPrefix(keyPart, "hid:"), 0, 8)
		if err != nil {
			return out, fmt.Errorf("invalid hid usage %q: %w", spec, err)
		}
		usage = byte(v)
	} else if u, ok := hidKeyUsages[keyPart]; ok {
		usage = u
	} else {
		return out, fmt.Errorf("unknown action or key %q", spec)
	}
	return [4]byte{0x80, 0x02, modMask, usage}, nil
}

// PatchProfileSectorWithLayout clones raw, applies primary and G-Shift remaps using layout, and recomputes CRC-16/CCITT.
func PatchProfileSectorWithLayout(raw []byte, layout ProfileLayout, primaryRemaps, gshiftRemaps map[string]string) ([]byte, error) {
	minLen := layout.GShiftOffset + len(layout.ButtonNames)*4 + 2
	if len(raw) < minLen {
		return nil, fmt.Errorf("profile sector too short: %d bytes (need >= %d)", len(raw), minLen)
	}
	out := make([]byte, len(raw))
	copy(out, raw)

	for btn, spec := range primaryRemaps {
		idx, err := ButtonIndexInList(btn, layout.ButtonNames)
		if err != nil {
			return nil, err
		}
		encoded, err := EncodeBinding(spec)
		if err != nil {
			return nil, fmt.Errorf("button %s: %w", btn, err)
		}
		off := layout.PrimaryOffset + idx*4
		copy(out[off:off+4], encoded[:])
	}
	for btn, spec := range gshiftRemaps {
		idx, err := ButtonIndexInList(btn, layout.ButtonNames)
		if err != nil {
			return nil, err
		}
		encoded, err := EncodeBinding(spec)
		if err != nil {
			return nil, fmt.Errorf("gshift %s: %w", btn, err)
		}
		off := layout.GShiftOffset + idx*4
		copy(out[off:off+4], encoded[:])
	}

	crc := CRC16CCITT(out[:len(out)-2])
	binary.BigEndian.PutUint16(out[len(out)-2:], crc)
	return out, nil
}

// PatchProfileSector clones raw, applies primary and G-Shift remaps (format 5), and recomputes CRC-16/CCITT.
func PatchProfileSector(raw []byte, primaryRemaps, gshiftRemaps map[string]string) ([]byte, error) {
	return PatchProfileSectorWithLayout(raw, LayoutForFormat(5, ButtonNames), primaryRemaps, gshiftRemaps)
}

// ParseProfileSectorWithLayout decodes an onboard profile sector using the given ProfileLayout.
func ParseProfileSectorWithLayout(raw []byte, slot int, layout ProfileLayout) (OnboardProfile, error) {
	minLen := layout.GShiftOffset + len(layout.ButtonNames)*4
	if len(raw) < minLen {
		return OnboardProfile{}, fmt.Errorf("profile sector too short: %d bytes", len(raw))
	}
	rateMs := int(raw[0])
	rateHz := 0
	if rateMs > 0 {
		rateHz = 1000 / rateMs
	}
	var stages []int
	for i := 0; i < 5; i++ {
		dpi := int(binary.LittleEndian.Uint16(raw[3+i*2:]))
		if dpi != 0 && dpi != 0xFFFF {
			stages = append(stages, dpi)
		}
	}
	buttons := make(map[string]string, len(layout.ButtonNames))
	gshift := make(map[string]string, len(layout.ButtonNames))
	for i, name := range layout.ButtonNames {
		pOff := layout.PrimaryOffset + i*4
		gOff := layout.GShiftOffset + i*4
		buttons[name] = DecodeBinding(raw[pOff : pOff+4])
		gshift[name] = DecodeBinding(raw[gOff : gOff+4])
	}
	var dimTimeoutS, offTimeoutS int
	if layout.DimTimeoutOffset >= 0 && layout.DimTimeoutOffset+2 <= len(raw) {
		dimTimeoutS = int(binary.LittleEndian.Uint16(raw[layout.DimTimeoutOffset:]))
	}
	if layout.OffTimeoutOffset >= 0 && layout.OffTimeoutOffset+2 <= len(raw) {
		offTimeoutS = int(binary.LittleEndian.Uint16(raw[layout.OffTimeoutOffset:]))
	}
	return OnboardProfile{
		Slot:             slot,
		ReportRateHz:     rateHz,
		DefaultDPIIndex:  int(raw[1]),
		SwitchedDPIIndex: int(raw[2]),
		DPIStages:        stages,
		DimTimeoutS:      dimTimeoutS,
		OffTimeoutS:      offTimeoutS,
		Buttons:          buttons,
		GShiftButtons:    gshift,
	}, nil
}

// ParseProfileSector decodes a format-5 onboard profile sector.
func ParseProfileSector(raw []byte, slot int) (OnboardProfile, error) {
	return ParseProfileSectorWithLayout(raw, slot, LayoutForFormat(5, ButtonNames))
}

// ParseDirectory parses sector 0 directory entries.
func ParseDirectory(raw []byte) []DirectoryEntry {
	var entries []DirectoryEntry
	for off := 0; off+3 < len(raw); off += 4 {
		sec := binary.BigEndian.Uint16(raw[off:])
		if sec == 0xFFFF {
			break
		}
		entries = append(entries, DirectoryEntry{
			Slot:     len(entries) + 1,
			Sector:   int(sec),
			Enabled:  raw[off+2] != 0,
			Reserved: raw[off+3],
		})
	}
	return entries
}

// GetSectorSize queries 0x8100 fn 0 (getDescription) for onboard sector size.
func GetSectorSize(dev *hidpp.Device, devIdx, featIdx byte) (int, error) {
	resp, err := dev.Request(devIdx, featIdx, 0x00, nil, time.Second, 1)
	if err != nil {
		return 0, err
	}
	if len(resp) >= 9 {
		sz := int(binary.BigEndian.Uint16(resp[7:9]))
		if sz > 0 {
			return sz, nil
		}
	}
	return 255, nil
}

// ReadSector reads an onboard memory sector via 0x8100 fn 5 without reading past sector end.
func ReadSector(dev *hidpp.Device, devIdx, featIdx byte, sector, length int) ([]byte, error) {
	if length <= 0 {
		return nil, nil
	}
	var params [4]byte
	if length <= 16 {
		binary.BigEndian.PutUint16(params[0:2], uint16(sector))
		binary.BigEndian.PutUint16(params[2:4], 0)
		resp, err := dev.Request(devIdx, featIdx, 0x05, params[:], time.Second, 1)
		if err != nil {
			return nil, err
		}
		if len(resp) < length {
			return nil, fmt.Errorf("read sector %d: short response (%d < %d)", sector, len(resp), length)
		}
		return append([]byte(nil), resp[:length]...), nil
	}

	buf := make([]byte, 0, length)
	for off := 0; off < length-16; off += 16 {
		binary.BigEndian.PutUint16(params[0:2], uint16(sector))
		binary.BigEndian.PutUint16(params[2:4], uint16(off))
		resp, err := dev.Request(devIdx, featIdx, 0x05, params[:], time.Second, 1)
		if err != nil {
			return nil, err
		}
		if len(resp) < 16 {
			return nil, fmt.Errorf("read sector %d offset %d: short response (%d bytes)", sector, off, len(resp))
		}
		buf = append(buf, resp[:16]...)
	}

	tailOff := length - 16
	remaining := length - len(buf)
	binary.BigEndian.PutUint16(params[0:2], uint16(sector))
	binary.BigEndian.PutUint16(params[2:4], uint16(tailOff))
	tailResp, err := dev.Request(devIdx, featIdx, 0x05, params[:], time.Second, 1)
	if err != nil {
		return nil, err
	}
	if len(tailResp) < 16 {
		return nil, fmt.Errorf("read sector %d tail: short response (%d bytes)", sector, len(tailResp))
	}
	buf = append(buf, tailResp[:16][16-remaining:]...)
	return buf[:length], nil
}

// WriteSector writes an onboard memory sector via 0x8100 fn 6/7/8.
func WriteSector(dev *hidpp.Device, devIdx, featIdx byte, sector int, data []byte) error {
	var hdr [6]byte
	binary.BigEndian.PutUint16(hdr[0:2], uint16(sector))
	binary.BigEndian.PutUint16(hdr[2:4], 0)
	binary.BigEndian.PutUint16(hdr[4:6], uint16(len(data)))
	if _, err := dev.Request(devIdx, featIdx, 0x06, hdr[:], time.Second, 1); err != nil {
		return err
	}
	for off := 0; off < len(data); off += 16 {
		var chunk [16]byte
		copy(chunk[:], data[off:])
		if _, err := dev.Request(devIdx, featIdx, 0x07, chunk[:], time.Second, 1); err != nil {
			return err
		}
	}
	_, err := dev.Request(devIdx, featIdx, 0x08, nil, time.Second, 1)
	return err
}

// SetOnboardMode sets onboard profile mode via 0x8100 fn 1.
func SetOnboardMode(dev *hidpp.Device, devIdx, featIdx, mode byte) error {
	_, err := dev.Request(devIdx, featIdx, 0x01, []byte{mode}, time.Second, 1)
	return err
}

// SetCurrentProfile selects the active onboard profile via 0x8100 fn 3.
func SetCurrentProfile(dev *hidpp.Device, devIdx, featIdx byte, profileID int) error {
	var p [2]byte
	binary.BigEndian.PutUint16(p[:], uint16(profileID))
	_, err := dev.Request(devIdx, featIdx, 0x03, p[:], time.Second, 1)
	return err
}
