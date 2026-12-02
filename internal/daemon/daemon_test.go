// SPDX-License-Identifier: GPL-3.0-or-later

package daemon

import (
	"context"
	"io"
	"log"
	"testing"
	"time"

	"github.com/paulo-sampaio/g-tux/internal/config"
	"github.com/paulo-sampaio/g-tux/internal/rgb"
)

type mockBackend struct {
	claimed  int
	released int
}

func (m *mockBackend) Name() string                                          { return "mock" }
func (m *mockBackend) GetZones() ([]int, error)                              { return []int{0}, nil }
func (m *mockBackend) ClaimSwControl()                                       { m.claimed++ }
func (m *mockBackend) ReleaseSwControl()                                     { m.released++ }
func (m *mockBackend) ApplyFrame(map[int]rgb.Color, bool) error              { return nil }
func (m *mockBackend) ApplyUniformColor([]int, rgb.Color, bool) error        { return nil }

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

func TestCleanupConnectionReleasesSwControl(t *testing.T) {
	logger := log.New(io.Discard, "", 0)

	b1 := &mockBackend{}
	cleanupConnection(&connection{ctrl: b1}, true, false, logger)
	if b1.released != 1 {
		t.Fatalf("expected ReleaseSwControl once when active, got %d", b1.released)
	}

	b2 := &mockBackend{}
	cleanupConnection(&connection{ctrl: b2}, false, false, logger)
	if b2.released != 0 {
		t.Fatalf("expected ReleaseSwControl not called when inactive, got %d", b2.released)
	}
}

func TestDeviceConfigChanged(t *testing.T) {
	i1, i2 := 1, 2
	if deviceConfigChanged(config.DaemonConfig{}, config.DaemonConfig{}) {
		t.Fatal("expected identical empty configs not to report change")
	}
	if !deviceConfigChanged(config.DaemonConfig{Device: "/dev/hidraw1"}, config.DaemonConfig{Device: "/dev/hidraw2"}) {
		t.Fatal("expected device path change to report true")
	}
	if !deviceConfigChanged(config.DaemonConfig{DevIndex: nil}, config.DaemonConfig{DevIndex: &i1}) {
		t.Fatal("expected nil -> non-nil dev_index to report true")
	}
	if !deviceConfigChanged(config.DaemonConfig{DevIndex: &i1}, config.DaemonConfig{DevIndex: &i2}) {
		t.Fatal("expected dev_index value change to report true")
	}
	if deviceConfigChanged(config.DaemonConfig{Device: "/dev/hidraw1", DevIndex: &i1}, config.DaemonConfig{Device: "/dev/hidraw1", DevIndex: &i1}) {
		t.Fatal("expected identical device & dev_index not to report change")
	}
}

func TestSleepContextCancelsImmediately(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if sleepContext(ctx, 5*time.Second) {
		t.Fatal("expected sleepContext to return false on cancelled context")
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Fatalf("sleepContext took too long after cancel: %v", time.Since(start))
	}
}
