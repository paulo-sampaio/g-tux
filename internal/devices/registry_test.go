// SPDX-License-Identifier: GPL-3.0-or-later

package devices

import "testing"

func TestLookupOrderAndSpecs(t *testing.T) {
	if got := Lookup("", "", 0x4099, 11); got.ID != "g502x-plus" {
		t.Fatalf("wireless PID 0x4099 -> %s, want g502x-plus", got.ID)
	}
	if got := Lookup("G502 X PLUS", "c547", 0, 11); got.ID != "g502x-plus" {
		t.Fatalf("name G502 X PLUS -> %s, want g502x-plus", got.ID)
	}
	if got := Lookup("G305", "c53f", 0, 6); got.ID != "g305" {
		t.Fatalf("name G305 -> %s, want g305", got.ID)
	}
	if got := Lookup("", "c08b", 0, 11); got.ID != "g502-hero" {
		t.Fatalf("wired PID c08b -> %s, want g502-hero", got.ID)
	}
	if got := Lookup("PRO X SUPERLIGHT 2", "c547", 0, 5); got.ID != "g-pro-x-superlight-2" {
		t.Fatalf("superlight 2 -> %s, want g-pro-x-superlight-2", got.ID)
	}
	gen := Lookup("Unknown Mouse", "ffff", 0, 7)
	if gen.ID != "generic-hidpp" || len(gen.ButtonNames) != 7 || gen.ButtonNames[6] != "button7" {
		t.Fatalf("unexpected generic spec: %+v", gen)
	}
}
