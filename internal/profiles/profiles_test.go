// SPDX-License-Identifier: GPL-3.0-or-later

package profiles

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/paulo-sampaio/g-tux/internal/hidpp"
)

var realSector1Hex = "0102002003b00440066009800cffffff" +
	"ff00ffffffffffffffffffff3c002c01" +
	"80010001800100028001000480010008" +
	"90070000800100109001000090020000" +
	"900a00009003000090040000ffffffff" +
	strings.Repeat("ff", 16*8) +
	"0f000000000000006400000f00000000" +
	"00000064000010000000000000006400" +
	"0010000000000000006400000394fb"

func TestCRCAndRealProfile1(t *testing.T) {
	if got := CRC16CCITT([]byte("123456789")); got != 0x29B1 {
		t.Fatalf("CRC16CCITT = 0x%04X, want 0x29B1", got)
	}
	raw, err := hex.DecodeString(realSector1Hex)
	if err != nil || len(raw) != 255 {
		t.Fatalf("bad test vector: len=%d err=%v", len(raw), err)
	}
	if !VerifySectorCRC(raw) {
		t.Fatal("VerifySectorCRC failed on real sector 1")
	}
	prof, err := ParseProfileSector(raw, 1)
	if err != nil {
		t.Fatalf("ParseProfileSector failed: %v", err)
	}
	if prof.ReportRateHz != 1000 || !slices.Equal(prof.DPIStages, []int{800, 1200, 1600, 2400, 3200}) {
		t.Fatalf("unexpected profile metadata: %+v", prof)
	}
	if prof.Buttons["dpi_shift"] != "dpi_shift" || prof.Buttons["wheel_left"] != "wheel_left" {
		t.Fatalf("unexpected button mappings: %+v", prof.Buttons)
	}
}

func TestEncodeAndDecodeBindings(t *testing.T) {
	cases := []struct {
		spec    string
		want    [4]byte
		decoded string
	}{
		{"disabled", [4]byte{0xFF, 0xFF, 0xFF, 0xFF}, "disabled"},
		{"left", [4]byte{0x80, 0x01, 0x00, 0x01}, "left"},
		{"forward", [4]byte{0x80, 0x01, 0x00, 0x10}, "forward"},
		{"button6", [4]byte{0x80, 0x01, 0x00, 0x20}, "button6"},
		{"ctrl+c", [4]byte{0x80, 0x02, 0x01, 0x06}, "lctrl+c"},
		{"ctrl+shift+t", [4]byte{0x80, 0x02, 0x03, 0x17}, "lctrl+lshift+t"},
		{"super+tab", [4]byte{0x80, 0x02, 0x08, 0x2B}, "lsuper+tab"},
		{"alt+f4", [4]byte{0x80, 0x02, 0x04, 0x3D}, "lalt+f4"},
		{"f13", [4]byte{0x80, 0x02, 0x00, 0x68}, "f13"},
		{"play_pause", [4]byte{0x80, 0x03, 0x00, 0xCD}, "play_pause"},
		{"vol_up", [4]byte{0x80, 0x03, 0x00, 0xE9}, "vol_up"},
		{"dpi_shift", [4]byte{0x90, 0x07, 0x00, 0x00}, "dpi_shift"},
		{"g_shift", [4]byte{0x90, 0x0B, 0x00, 0x00}, "g_shift"},
		{"raw:80020104", [4]byte{0x80, 0x02, 0x01, 0x04}, "lctrl+a"},
	}
	for _, tc := range cases {
		got, err := EncodeBinding(tc.spec)
		if err != nil {
			t.Fatalf("EncodeBinding(%q) error: %v", tc.spec, err)
		}
		if got != tc.want {
			t.Fatalf("EncodeBinding(%q) = %x, want %x", tc.spec, got, tc.want)
		}
		if dec := DecodeBinding(got[:]); dec != tc.decoded {
			t.Fatalf("DecodeBinding(%x) = %q, want %q", got, dec, tc.decoded)
		}
	}

	for _, bad := range []string{"", "ctrl+", "bogus+c", "not_a_key", "button99", "raw:123"} {
		if _, err := EncodeBinding(bad); err == nil {
			t.Fatalf("expected EncodeBinding(%q) to fail", bad)
		}
	}
}

func TestPatchProfileSector(t *testing.T) {
	raw, _ := hex.DecodeString(realSector1Hex)
	patched, err := PatchProfileSector(
		raw,
		map[string]string{"dpi_up": "play_pause", "dpi_down": "ctrl+c"},
		map[string]string{"back": "vol_down", "forward": "vol_up"},
	)
	if err != nil {
		t.Fatalf("PatchProfileSector failed: %v", err)
	}
	if !VerifySectorCRC(patched) {
		t.Fatal("patched sector failed VerifySectorCRC")
	}
	prof, err := ParseProfileSector(patched, 1)
	if err != nil {
		t.Fatalf("ParseProfileSector failed: %v", err)
	}
	if prof.Buttons["dpi_up"] != "play_pause" || prof.Buttons["dpi_down"] != "lctrl+c" {
		t.Fatalf("unexpected primary remaps: %+v", prof.Buttons)
	}
	if prof.GShiftButtons["back"] != "vol_down" || prof.GShiftButtons["forward"] != "vol_up" {
		t.Fatalf("unexpected gshift remaps: %+v", prof.GShiftButtons)
	}
	if prof.Buttons["left"] != "left" || prof.Buttons["right"] != "right" {
		t.Fatalf("untouched buttons changed: %+v", prof.Buttons)
	}
}

func TestParseDescriptionAndLayouts(t *testing.T) {
	raw, _ := hex.DecodeString("01050105020b1000ff0a040000000000")
	desc := ParseDescription(raw)
	if desc.ProfileFormatID != 5 || desc.ProfileCount != 5 || desc.ButtonCount != 11 || desc.SectorSize != 255 {
		t.Fatalf("unexpected ProfileDescription: %+v", desc)
	}

	l1 := LayoutForFormat(1, []string{"left", "right"})
	if l1.PrimaryOffset != 0x18 || l1.GShiftOffset != 0x58 {
		t.Fatalf("unexpected format 1 layout: %+v", l1)
	}
	l3 := LayoutForFormat(3, []string{"left", "right"})
	if l3.PrimaryOffset != 0x20 || l3.GShiftOffset != 0x60 {
		t.Fatalf("unexpected format 3 layout: %+v", l3)
	}
}

func TestParseDirectory(t *testing.T) {
	raw, _ := hex.DecodeString("000101ff000201ff000300ff000400ff000500ffffffffffffffffffffffffff")
	entries := ParseDirectory(raw)
	if len(entries) != 5 || !entries[0].Enabled || !entries[1].Enabled || entries[2].Enabled {
		t.Fatalf("unexpected directory entries: %+v", entries)
	}
}

func TestReadAndWriteSector255(t *testing.T) {
	sectorData, _ := hex.DecodeString(realSector1Hex)
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fds[0])
	defer syscall.Close(fds[1])
	_ = syscall.SetNonblock(fds[0], true)

	var lastReadOff uint16
	var writeFuncs []byte
	done := make(chan struct{})

	go func() {
		defer close(done)
		buf := make([]byte, 64)
		// 16 reads for 255-byte sector
		for i := 0; i < 16; i++ {
			n, _ := syscall.Read(fds[1], buf)
			_, devIdx, featIdx, fn, sw, payload, _ := hidpp.DecodeResponse(buf[:n])
			off := binary.BigEndian.Uint16(payload[2:4])
			lastReadOff = off
			resp := make([]byte, 20)
			resp[0], resp[1], resp[2], resp[3] = 0x11, devIdx, featIdx, (fn<<4)|sw
			copy(resp[4:], sectorData[off:])
			_, _ = syscall.Write(fds[1], resp)
		}
		// 18 packets for WriteSector (1 fn=6 + 16 fn=7 + 1 fn=8)
		for i := 0; i < 18; i++ {
			n, _ := syscall.Read(fds[1], buf)
			_, devIdx, featIdx, fn, sw, _, _ := hidpp.DecodeResponse(buf[:n])
			writeFuncs = append(writeFuncs, fn)
			resp := make([]byte, 20)
			resp[0], resp[1], resp[2], resp[3] = 0x11, devIdx, featIdx, (fn<<4)|sw
			_, _ = syscall.Write(fds[1], resp)
		}
	}()

	dev := hidpp.NewFromFD(fds[0], hidpp.DefaultSwID, nil)
	got, err := ReadSector(dev, 1, 11, 1, 255)
	if err != nil {
		t.Fatalf("ReadSector failed: %v", err)
	}
	if !bytes.Equal(got, sectorData) || lastReadOff != 239 {
		t.Fatalf("ReadSector mismatch: len=%d lastOff=%d", len(got), lastReadOff)
	}
	if err := WriteSector(dev, 1, 11, 1, sectorData); err != nil {
		t.Fatalf("WriteSector failed: %v", err)
	}
	<-done

	if len(writeFuncs) != 18 || writeFuncs[0] != 6 || writeFuncs[17] != 8 {
		t.Fatalf("unexpected writeFuncs: %v", writeFuncs)
	}
}

func TestFormat1NoTimeoutOverlapAndShortReadSector(t *testing.T) {
	l1 := LayoutForFormat(1, []string{"left", "right"})
	if l1.DimTimeoutOffset != -1 || l1.OffTimeoutOffset != -1 {
		t.Fatalf("expected -1 timeout offsets for format 1, got %+v", l1)
	}
	raw := make([]byte, 255)
	binary.LittleEndian.PutUint16(raw[0x1C:], 123)
	binary.LittleEndian.PutUint16(raw[0x1E:], 456)
	prof, err := ParseProfileSectorWithLayout(raw, 1, l1)
	if err != nil {
		t.Fatalf("ParseProfileSectorWithLayout failed: %v", err)
	}
	if prof.DimTimeoutS != 0 || prof.OffTimeoutS != 0 {
		t.Fatalf("expected 0 timeouts for format 1, got dim=%d off=%d", prof.DimTimeoutS, prof.OffTimeoutS)
	}

	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fds[0])
	defer syscall.Close(fds[1])
	_ = syscall.SetNonblock(fds[0], true)

	go func() {
		buf := make([]byte, 64)
		n, err := syscall.Read(fds[1], buf)
		if err != nil || n == 0 {
			return
		}
		_, devIdx, featIdx, fn, sw, _, _ := hidpp.DecodeResponse(buf[:n])
		resp := []byte{hidpp.ReportShort, devIdx, featIdx, (fn << 4) | sw, 0x01}
		_, _ = syscall.Write(fds[1], resp)
	}()

	dev := hidpp.NewFromFD(fds[0], hidpp.DefaultSwID, nil)
	if _, err := ReadSector(dev, 1, 11, 0, 16); err == nil {
		t.Fatal("expected ReadSector error on short response")
	}
}
