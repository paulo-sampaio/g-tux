// SPDX-License-Identifier: GPL-3.0-or-later

package daemon

import "testing"

func TestIsProfileActive(t *testing.T) {
	p1, p2 := 1, 2
	if IsProfileActive(&p1, []int{2}) {
		t.Fatal("expected Profile 1 inactive when active_profiles=[2]")
	}
	if !IsProfileActive(&p2, []int{2}) {
		t.Fatal("expected Profile 2 active when active_profiles=[2]")
	}
	if !IsProfileActive(&p1, nil) {
		t.Fatal("expected any profile active when active_profiles is empty")
	}
	if !IsProfileActive(nil, []int{2}) {
		t.Fatal("expected nil currentProfile to default to active")
	}
}
