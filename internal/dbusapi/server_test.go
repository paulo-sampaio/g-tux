// SPDX-License-Identifier: GPL-3.0-or-later

package dbusapi

import (
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/paulo-sampaio/g-tux/internal/rgb"
)

func TestHandlerMethodsAndTTL(t *testing.T) {
	var changes atomic.Int32
	h := NewHandler(func() { changes.Add(1) })

	if derr := h.SetSolid("#ff00aa", 75, 0); derr != nil {
		t.Fatalf("SetSolid failed: %v", derr)
	}
	if changes.Load() != 1 {
		t.Fatalf("expected 1 change callback, got %d", changes.Load())
	}
	ov, ok := h.CurrentOverride(time.Now())
	if !ok || ov.Mode != "solid" || ov.Color != (rgb.Color{R: 255, G: 0, B: 170}) || ov.Brightness != 75 || !ov.ExpiresAt.IsZero() {
		t.Fatalf("unexpected solid override: ok=%v ov=%+v", ok, ov)
	}

	if derr := h.SetBreathing("#00ff00", 2.5, 90, 0.05); derr != nil {
		t.Fatalf("SetBreathing failed: %v", derr)
	}
	ov, ok = h.CurrentOverride(time.Now())
	if !ok || ov.Mode != "breathing" || ov.BreathingPeriodS != 2.5 || ov.Brightness != 90 {
		t.Fatalf("unexpected breathing override: ok=%v ov=%+v", ok, ov)
	}
	// Expired check
	if _, ok := h.CurrentOverride(time.Now().Add(time.Second)); ok {
		t.Fatal("expected breathing override to expire after TTL")
	}

	if derr := h.SetPerLED([]string{"#ff0000", "#0000ff"}, 50, 0); derr != nil {
		t.Fatalf("SetPerLED failed: %v", derr)
	}
	ov, ok = h.CurrentOverride(time.Now())
	if !ok || ov.Mode != "per_led" || len(ov.LEDs) != 2 || ov.LEDs[1] != (rgb.Color{R: 0, G: 0, B: 255}) {
		t.Fatalf("unexpected per_led override: ok=%v ov=%+v", ok, ov)
	}

	if derr := h.SetOff(0); derr != nil {
		t.Fatalf("SetOff failed: %v", derr)
	}
	ov, ok = h.CurrentOverride(time.Now())
	if !ok || ov.Mode != "off" {
		t.Fatalf("unexpected off override: ok=%v ov=%+v", ok, ov)
	}

	if derr := h.ClearOverride(); derr != nil {
		t.Fatalf("ClearOverride failed: %v", derr)
	}
	if _, ok := h.CurrentOverride(time.Now()); ok {
		t.Fatal("expected no active override after ClearOverride")
	}
}

func TestHandlerValidationRejectsBadArgs(t *testing.T) {
	h := NewHandler(nil)

	if derr := h.SetSolid("not-hex", 50, 0); derr == nil {
		t.Fatal("expected SetSolid to reject invalid hex")
	}
	if derr := h.SetSolid("#ffffff", 101, 0); derr == nil {
		t.Fatal("expected SetSolid to reject brightness > 100")
	}
	if derr := h.SetSolid("#ffffff", 50, -1); derr == nil {
		t.Fatal("expected SetSolid to reject negative TTL")
	}
	if derr := h.SetSolid("#ffffff", 50, math.NaN()); derr == nil {
		t.Fatal("expected SetSolid to reject NaN TTL")
	}
	if derr := h.SetSolid("#ffffff", 50, MaxTTLSeconds+1); derr == nil {
		t.Fatal("expected SetSolid to reject TTL > MaxTTLSeconds")
	}
	if derr := h.SetBreathing("#ffffff", 0.1, 50, 0); derr == nil {
		t.Fatal("expected SetBreathing to reject period < 0.5")
	}
	if derr := h.SetBreathing("#ffffff", 61.0, 50, 0); derr == nil {
		t.Fatal("expected SetBreathing to reject period > 60")
	}
	if derr := h.SetPerLED(nil, 50, 0); derr == nil {
		t.Fatal("expected SetPerLED to reject empty slice")
	}
	tooMany := make([]string, MaxLEDs+1)
	for i := range tooMany {
		tooMany[i] = "#ffffff"
	}
	if derr := h.SetPerLED(tooMany, 50, 0); derr == nil {
		t.Fatal("expected SetPerLED to reject > MaxLEDs entries")
	}
	if derr := h.SetPerLED([]string{"#000000", "bad"}, 50, 0); derr == nil {
		t.Fatal("expected SetPerLED to reject invalid hex entry")
	}
	if derr := h.SetOff(math.Inf(1)); derr == nil {
		t.Fatal("expected SetOff to reject +Inf TTL")
	}
}

func TestHandlerGetStatus(t *testing.T) {
	h := NewHandler(nil)
	h.SetStatus(Status{
		Model:          "Logitech G502 X Plus",
		ActiveProfile:  2,
		BatteryLevel:   85,
		ChargingState:  "discharging",
		RGBMode:        "solid",
		OverrideActive: true,
		Zones:          []int{0, 1, 2},
	})
	st, derr := h.GetStatus()
	if derr != nil {
		t.Fatalf("GetStatus failed: %v", derr)
	}
	if st["model"].Value() != "Logitech G502 X Plus" || st["battery_level"].Value() != int32(85) || st["override_active"].Value() != true {
		t.Fatalf("unexpected GetStatus map: %+v", st)
	}
}
