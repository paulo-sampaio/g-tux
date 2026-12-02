// SPDX-License-Identifier: GPL-3.0-or-later

package rgb

import (
	"bytes"
	"encoding/hex"
	"slices"
	"syscall"
	"testing"

	"github.com/paulo-sampaio/g-tux/internal/hidpp"
)

func TestParseZonePresenceG502XPlus(t *testing.T) {
	payload, _ := hex.DecodeString("0000ff01000000000000000000000000")
	got := ParseZonePresence(payload, 0)
	want := []int{0, 1, 2, 3, 4, 5, 6, 7, 8}
	if !slices.Equal(got, want) {
		t.Fatalf("ParseZonePresence = %v, want %v", got, want)
	}
}

func TestDecodeButtonMaskRealG502XPlus(t *testing.T) {
	realRaws := map[string]string{
		"left":          "00010000",
		"right":         "00020000",
		"middle":        "00040000",
		"back":          "00080000",
		"dpi_shift":     "00100000",
		"forward":       "00200000",
		"wheel_left":    "00400000",
		"wheel_right":   "00800000",
		"profile_cycle": "01000000",
		"dpi_up":        "02000000",
		"dpi_down":      "04000000",
	}
	for name, rawHex := range realRaws {
		raw, _ := hex.DecodeString(rawHex)
		mask := DecodeButtonMask(raw)
		want := uint16(1) << uint(ButtonBitMap[name])
		if mask != want {
			t.Fatalf("%s: mask=0x%04X, want 0x%04X", name, mask, want)
		}
	}
}

func TestComputeFrames(t *testing.T) {
	zones := []int{0, 1, 2, 3, 4, 5, 6, 7, 8}
	cfg := DefaultBatteryConfig()

	solid := ComputeSolidFrame([]int{0, 1}, Color{200, 100, 50}, 50)
	if solid[0] != (Color{100, 50, 25}) || solid[1] != (Color{100, 50, 25}) {
		t.Fatalf("unexpected solid frame: %+v", solid)
	}

	per := ComputePerLEDFrame([]int{0, 1, 2}, []Color{{255, 0, 0}, {0, 255, 0}}, 100)
	if per[0] != (Color{255, 0, 0}) || per[1] != (Color{0, 255, 0}) || per[2] != (Color{0, 0, 0}) {
		t.Fatalf("unexpected per-led frame: %+v", per)
	}

	trough := ComputeBreathingFrame([]int{0}, Color{0, 100, 200}, 0.0, 100, 10)
	mid := ComputeBreathingFrame([]int{0}, Color{0, 100, 200}, 0.25, 100, 10)
	peak := ComputeBreathingFrame([]int{0}, Color{0, 100, 200}, 0.5, 100, 10)
	if trough[0] != (Color{0, 10, 20}) || peak[0] != (Color{0, 100, 200}) || mid[0].B >= 110 {
		t.Fatalf("unexpected breathing curve: trough=%v mid=%v peak=%v", trough[0], mid[0], peak[0])
	}

	// Battery levels: 98% -> 9 green, 50% -> 5 yellow, 20% -> 2 orange, 8% -> critical red blink
	f98 := ComputeBatteryFrame(zones, 98, 0, 0.0, cfg, 100)
	if f98[8] != cfg.HighColor {
		t.Fatalf("expected 9th LED green at 98%%, got %v", f98[8])
	}
	f50 := ComputeBatteryFrame(zones, 50, 0, 0.0, cfg, 100)
	if f50[4] != cfg.MidColor || f50[5] != (Color{}) {
		t.Fatalf("expected 5 yellow LEDs at 50%%, got %+v", f50)
	}
	f20 := ComputeBatteryFrame(zones, 20, 0, 0.0, cfg, 100)
	if f20[1] != cfg.LowColor || f20[2] != (Color{}) {
		t.Fatalf("expected 2 orange LEDs at 20%%, got %+v", f20)
	}
	critOn := ComputeBatteryFrame(zones, 8, 0, 0.25, cfg, 100)
	critOff := ComputeBatteryFrame(zones, 8, 0, 0.75, cfg, 100)
	if critOn[0] != cfg.CriticalColor || critOff[0] != (Color{}) {
		t.Fatalf("expected red blink <10%%, got on=%v off=%v", critOn[0], critOff[0])
	}
	chgLow := ComputeBatteryFrame(zones, 50, 1, 0.0, cfg, 100)
	chgHigh := ComputeBatteryFrame(zones, 50, 1, 0.5, cfg, 100)
	if chgLow[4].R >= chgHigh[4].R || chgHigh[4] != cfg.MidColor {
		t.Fatalf("expected top LED charging pulse, got low=%v high=%v", chgLow[4], chgHigh[4])
	}
}

func TestControllerApplyFrameAndUniformFallback(t *testing.T) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fds[0])
	defer syscall.Close(fds[1])
	_ = syscall.SetNonblock(fds[0], true)

	type pkt struct {
		fn      byte
		payload []byte
	}
	var seen []pkt
	done := make(chan struct{})

	go func() {
		defer close(done)
		buf := make([]byte, 64)
		// Call 1: ApplyUniformColor succeeds (fn 6 + fn 7)
		for i := 0; i < 2; i++ {
			n, _ := syscall.Read(fds[1], buf)
			_, devIdx, featIdx, fn, sw, payload, _ := hidpp.DecodeResponse(buf[:n])
			seen = append(seen, pkt{fn, append([]byte(nil), payload...)})
			resp := make([]byte, 20)
			resp[0], resp[1], resp[2], resp[3] = 0x11, devIdx, featIdx, (fn<<4)|sw
			_, _ = syscall.Write(fds[1], resp)
		}
		// Call 2: ApplyUniformColor gets fn 6 Unsupported (0x09), falls back to 3x fn 1 + fn 7
		n, _ := syscall.Read(fds[1], buf)
		_, devIdx, featIdx, fn, sw, payload, _ := hidpp.DecodeResponse(buf[:n])
		seen = append(seen, pkt{fn, append([]byte(nil), payload...)})
		errResp := make([]byte, 20)
		errResp[0], errResp[1], errResp[2], errResp[3], errResp[4], errResp[5] = 0x11, devIdx, 0xFF, featIdx, (fn<<4)|sw, 0x09
		_, _ = syscall.Write(fds[1], errResp)

		for i := 0; i < 4; i++ {
			n, _ := syscall.Read(fds[1], buf)
			_, devIdx, featIdx, fn, sw, payload, _ := hidpp.DecodeResponse(buf[:n])
			seen = append(seen, pkt{fn, append([]byte(nil), payload...)})
			resp := make([]byte, 20)
			resp[0], resp[1], resp[2], resp[3] = 0x11, devIdx, featIdx, (fn<<4)|sw
			_, _ = syscall.Write(fds[1], resp)
		}
	}()

	dev := hidpp.NewFromFD(fds[0], hidpp.DefaultSwID, nil)
	ctrl := NewController(dev, 1, 10, nil)
	zones := []int{0, 1, 2, 3, 4, 5, 6, 7, 8}

	if err := ctrl.ApplyUniformColor(zones, Color{10, 20, 30}, false); err != nil {
		t.Fatalf("first ApplyUniformColor failed: %v", err)
	}
	if err := ctrl.ApplyUniformColor(zones, Color{40, 50, 60}, false); err != nil {
		t.Fatalf("fallback ApplyUniformColor failed: %v", err)
	}
	<-done

	if len(seen) != 7 {
		t.Fatalf("expected 7 packets, got %d", len(seen))
	}
	if seen[0].fn != 6 || seen[1].fn != 7 {
		t.Fatalf("expected fn 6 + fn 7 first, got %d, %d", seen[0].fn, seen[1].fn)
	}
	if !bytes.Equal(seen[0].payload[:13], []byte{10, 20, 30, 0, 1, 2, 3, 4, 5, 6, 7, 8, 0xFF}) {
		t.Fatalf("unexpected fn 6 payload: %x", seen[0].payload)
	}
	if seen[2].fn != 6 || seen[3].fn != 1 || seen[4].fn != 1 || seen[5].fn != 1 || seen[6].fn != 7 {
		t.Fatalf("unexpected fallback sequence: %+v", seen[2:])
	}
	// Final fn 1 chunk repeats zone 8
	if !bytes.Equal(seen[5].payload[:8], []byte{8, 40, 50, 60, 8, 40, 50, 60}) {
		t.Fatalf("expected repeated zone 8 in final chunk, got %x", seen[5].payload[:8])
	}
}

func TestComputeBreathingColor(t *testing.T) {
	trough := ComputeBreathingColor(Color{0, 100, 200}, 0.0, 100, 10)
	mid := ComputeBreathingColor(Color{0, 100, 200}, 0.25, 100, 10)
	peak := ComputeBreathingColor(Color{0, 100, 200}, 0.5, 100, 10)
	if trough != (Color{0, 10, 20}) || peak != (Color{0, 100, 200}) || mid.B >= 110 {
		t.Fatalf("unexpected scalar breathing curve: trough=%v mid=%v peak=%v", trough, mid, peak)
	}
}

func TestLegacyRgbBackendsAndAutoSelect(t *testing.T) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fds[0])
	defer syscall.Close(fds[1])
	_ = syscall.SetNonblock(fds[0], true)

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64)
		for {
			n, err := syscall.Read(fds[1], buf)
			if err != nil || n == 0 {
				return
			}
			_, devIdx, featIdx, fn, sw, payload, _ := hidpp.DecodeResponse(buf[:n])
			resp := make([]byte, 20)
			resp[0], resp[1], resp[2], resp[3] = 0x11, devIdx, featIdx, (fn<<4)|sw
			if featIdx == 0 && fn == 0 {
				// Report only 0x8070 at feature index 7
				if payload[0] == 0x80 && payload[1] == 0x70 {
					resp[4] = 7
				}
			} else if featIdx == 7 && fn == 0 {
				resp[4] = 2 // 2 zones
			}
			_, _ = syscall.Write(fds[1], resp)
		}
	}()

	dev := hidpp.NewFromFD(fds[0], hidpp.DefaultSwID, nil)
	backend, err := AutoSelectBackend(dev, 1)
	if err != nil {
		t.Fatalf("AutoSelectBackend failed: %v", err)
	}
	if backend.Name() != "0x8070(ColorLedEffects)" {
		t.Fatalf("expected 0x8070 backend, got %s", backend.Name())
	}
	zones, err := backend.GetZones()
	if err != nil || len(zones) != 2 {
		t.Fatalf("expected 2 zones, got %v err=%v", zones, err)
	}
	if err := backend.ApplyUniformColor(zones, Color{10, 20, 30}, false); err != nil {
		t.Fatalf("ApplyUniformColor on 0x8070 failed: %v", err)
	}
	_ = syscall.Shutdown(fds[1], syscall.SHUT_RDWR)
	<-done
}

func TestLegacyGetZonesShortResponse(t *testing.T) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fds[0])
	defer syscall.Close(fds[1])
	_ = syscall.SetNonblock(fds[0], true)

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64)
		for i := 0; i < 2; i++ {
			n, err := syscall.Read(fds[1], buf)
			if err != nil || n == 0 {
				return
			}
			_, devIdx, featIdx, fn, sw, _, _ := hidpp.DecodeResponse(buf[:n])
			resp := []byte{hidpp.ReportShort, devIdx, featIdx, (fn << 4) | sw}
			_, _ = syscall.Write(fds[1], resp)
		}
	}()

	dev := hidpp.NewFromFD(fds[0], hidpp.DefaultSwID, nil)
	if _, err := NewRgbEffectsController(dev, 1, 5).GetZones(); err == nil {
		t.Fatal("expected 0x8071 GetZones error on empty payload")
	}
	if _, err := NewColorLedController(dev, 1, 6).GetZones(); err == nil {
		t.Fatal("expected 0x8070 GetZones error on empty payload")
	}
	<-done
}
