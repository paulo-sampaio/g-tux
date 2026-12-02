// SPDX-License-Identifier: GPL-3.0-or-later

package hidpp

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestEncodeAndDecode(t *testing.T) {
	short := EncodeRequest(1, 0x00, 0x01, []byte{0x00, 0x00, 0xAA}, 0x0A)
	wantShort := []byte{0x10, 0x01, 0x00, 0x1A, 0x00, 0x00, 0xAA}
	if !bytes.Equal(short, wantShort) {
		t.Fatalf("short packet = %x, want %x", short, wantShort)
	}

	padded := EncodeRequest(0xFF, 0x03, 0x02, []byte{0x05}, 0x0A)
	if len(padded) != 7 || padded[4] != 0x05 || padded[5] != 0x00 {
		t.Fatalf("unexpected padded short packet: %x", padded)
	}

	longPkt := EncodeRequest(1, 0x09, 0x02, []byte{1, 2, 3, 4, 5}, 0x0A)
	if len(longPkt) != 20 || longPkt[0] != 0x11 || longPkt[8] != 5 || longPkt[19] != 0 {
		t.Fatalf("unexpected long packet: %x", longPkt)
	}

	rid, devIdx, featIdx, fn, sw, payload, err := DecodeResponse([]byte{0x11, 0x01, 0x05, 0x2A, 0x04, 0x02, 0x00})
	if err != nil {
		t.Fatalf("DecodeResponse error: %v", err)
	}
	if rid != 0x11 || devIdx != 1 || featIdx != 5 || fn != 2 || sw != 0x0A || !bytes.Equal(payload, []byte{4, 2, 0}) {
		t.Fatalf("unexpected decoded response: %d %d %d %d %d %x", rid, devIdx, featIdx, fn, sw, payload)
	}

	if _, _, _, _, _, _, err := DecodeResponse([]byte{0x10, 0x01}); err == nil {
		t.Fatal("expected error for short packet")
	}
}

func makeSocketPair(t *testing.T) (clientFD, peerFD int, cleanup func()) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatalf("Socketpair failed: %v", err)
	}
	_ = syscall.SetNonblock(fds[0], true)
	cleanup = func() {
		_ = syscall.Close(fds[0])
		_ = syscall.Close(fds[1])
	}
	return fds[0], fds[1], cleanup
}

func TestRequestSkipsUnrelatedAndDrainsStale(t *testing.T) {
	cfd, pfd, cleanup := makeSocketPair(t)
	defer cleanup()

	var events []byte
	dev := NewFromFD(cfd, DefaultSwID, func(devIdx, featIdx, funcID byte, payload []byte) {
		events = append(events, featIdx)
	})

	// Pre-queue stale notification (swID == 0) that drainPending will dispatch
	stale := make([]byte, 20)
	stale[0], stale[1], stale[2], stale[3] = 0x11, 0x01, 0x0C, 0x00
	if _, err := syscall.Write(pfd, stale); err != nil {
		t.Fatal(err)
	}

	done := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 64)
		n, _ := syscall.Read(pfd, buf)
		// Send wrong devIdx, wrong swID, then matching response
		_, _ = syscall.Write(pfd, []byte{0x11, 0x02, 0x00, 0x1A, 0x99, 0x99, 0x99})
		_, _ = syscall.Write(pfd, []byte{0x11, 0x01, 0x00, 0x1B, 0x88, 0x88, 0x88})
		resp := make([]byte, 20)
		resp[0], resp[1], resp[2], resp[3], resp[4], resp[5], resp[6] = 0x11, 0x01, 0x00, 0x1A, 0x04, 0x02, 0xAA
		_, _ = syscall.Write(pfd, resp)
		done <- buf[:n]
	}()

	payload, err := dev.Request(1, 0x00, 0x01, []byte{0x00, 0x00, 0xAA}, time.Second, 0)
	if err != nil {
		t.Fatalf("Request failed: %v", err)
	}
	if !bytes.Equal(payload[:3], []byte{0x04, 0x02, 0xAA}) {
		t.Fatalf("unexpected payload: %x", payload)
	}
	if len(events) != 1 || events[0] != 0x0C {
		t.Fatalf("expected stale event 0x0C to be dispatched, got %v", events)
	}
	sent := <-done
	if !bytes.Equal(sent, []byte{0x10, 0x01, 0x00, 0x1A, 0x00, 0x00, 0xAA}) {
		t.Fatalf("unexpected sent packet: %x", sent)
	}
}

func TestErrorFrameRaisesHidppError(t *testing.T) {
	cfd, pfd, cleanup := makeSocketPair(t)
	defer cleanup()
	dev := NewFromFD(cfd, DefaultSwID, nil)

	go func() {
		buf := make([]byte, 64)
		_, _ = syscall.Read(pfd, buf)
		errFrame := make([]byte, 20)
		errFrame[0], errFrame[1], errFrame[2], errFrame[3], errFrame[4], errFrame[5] = 0x11, 0x01, 0xFF, 0x05, 0x2A, 0x09
		_, _ = syscall.Write(pfd, errFrame)
	}()

	_, err := dev.Request(1, 0x05, 0x02, []byte{0x00}, time.Second, 1)
	var herr *HidppError
	if !errors.As(err, &herr) {
		t.Fatalf("expected HidppError, got %v", err)
	}
	if herr.Code != 0x09 || herr.Name != "Unsupported" {
		t.Fatalf("unexpected HidppError: %+v", herr)
	}
}

func TestRequestTimeoutRetry(t *testing.T) {
	cfd, pfd, cleanup := makeSocketPair(t)
	defer cleanup()
	dev := NewFromFD(cfd, DefaultSwID, nil)

	go func() {
		buf := make([]byte, 64)
		// Drop first attempt, answer second attempt
		_, _ = syscall.Read(pfd, buf)
		_, _ = syscall.Read(pfd, buf)
		resp := make([]byte, 20)
		resp[0], resp[1], resp[2], resp[3], resp[4] = 0x11, 0x01, 0x06, 0x1A, 0x62
		_, _ = syscall.Write(pfd, resp)
	}()

	payload, err := dev.Request(1, 0x06, 0x01, nil, 60*time.Millisecond, 1)
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if payload[0] != 0x62 {
		t.Fatalf("unexpected payload: %x", payload)
	}
}

func TestPollEventsDispatchesSpontaneous(t *testing.T) {
	cfd, pfd, cleanup := makeSocketPair(t)
	defer cleanup()

	var gotDev, gotFeat, gotFunc byte
	var gotPayload []byte
	dev := NewFromFD(cfd, DefaultSwID, func(devIdx, featIdx, funcID byte, payload []byte) {
		gotDev, gotFeat, gotFunc = devIdx, featIdx, funcID
		gotPayload = append([]byte(nil), payload...)
	})

	evt := make([]byte, 20)
	evt[0], evt[1], evt[2], evt[3], evt[4], evt[5] = 0x11, 0x01, 0x0C, 0x00, 0x00, 0x10
	if _, err := syscall.Write(pfd, evt); err != nil {
		t.Fatal(err)
	}
	if err := dev.PollEvents(200 * time.Millisecond); err != nil {
		t.Fatalf("PollEvents failed: %v", err)
	}
	if gotDev != 1 || gotFeat != 0x0C || gotFunc != 0 || !bytes.Equal(gotPayload[:2], []byte{0x00, 0x10}) {
		t.Fatalf("unexpected event: dev=%d feat=%d fn=%d payload=%x", gotDev, gotFeat, gotFunc, gotPayload)
	}
}

func TestDiscoverDevicesMockedSysfs(t *testing.T) {
	tmp := t.TempDir()
	sysfs := filepath.Join(tmp, "sys_hidraw")
	devDir := filepath.Join(tmp, "dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}

	makeNode := func(name, iface, proto, hidID, hidName string) {
		usbIface := filepath.Join(tmp, "usb_"+name)
		hidDev := filepath.Join(usbIface, "hid_dev")
		if err := os.MkdirAll(hidDev, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(usbIface, "bInterfaceNumber"), []byte(iface+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(usbIface, "bInterfaceProtocol"), []byte(proto+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(hidDev, "uevent"), []byte("HID_ID="+hidID+"\nHID_NAME="+hidName+"\n"), 0o644)

		node := filepath.Join(sysfs, name)
		_ = os.MkdirAll(node, 0o755)
		_ = os.Symlink(hidDev, filepath.Join(node, "device"))
		_ = os.WriteFile(filepath.Join(devDir, name), nil, 0o600)
	}

	makeNode("hidraw4", "00", "02", "0003:0000046D:0000C547", "Logitech USB Receiver")
	makeNode("hidraw6", "02", "00", "0003:0000046D:0000C547", "Logitech USB Receiver")
	makeNode("hidraw0", "00", "00", "0018:000004F3:0000327E", "ELAN Touchpad")

	found, err := DiscoverDevices(sysfs, devDir)
	if err != nil {
		t.Fatalf("DiscoverDevices failed: %v", err)
	}
	if len(found) != 2 {
		t.Fatalf("expected 2 devices, got %d", len(found))
	}
	if !found[0].IsHidppInterface || filepath.Base(found[0].Path) != "hidraw6" {
		t.Fatalf("expected hidraw6 first, got %+v", found[0])
	}
	if !found[0].Readable || !found[0].Writable {
		t.Fatalf("expected hidraw6 to be R/W, got %+v", found[0])
	}
}

func TestShortResponseGuards(t *testing.T) {
	cfd, pfd, cleanup := makeSocketPair(t)
	defer cleanup()

	go func() {
		buf := make([]byte, 64)
		for {
			n, err := syscall.Read(pfd, buf)
			if err != nil || n == 0 {
				return
			}
			_, devIdx, featIdx, fn, sw, _, _ := DecodeResponse(buf[:n])
			// Return minimal 4-byte header (0-byte payload)
			resp := []byte{ReportShort, devIdx, featIdx, (fn << 4) | sw}
			_, _ = syscall.Write(pfd, resp)
		}
	}()

	dev := NewFromFD(cfd, DefaultSwID, nil)
	if _, _, err := dev.Ping(1); err == nil {
		t.Fatal("expected Ping short response error")
	}
	if _, err := dev.GetFeature(1, 0x1004); err == nil {
		t.Fatal("expected GetFeature short response error")
	}
	if _, err := dev.GetDeviceName(1, 2); err == nil {
		t.Fatal("expected GetDeviceName short response error")
	}
	if _, err := dev.GetFirmwareInfo(1, 3); err == nil {
		t.Fatal("expected GetFirmwareInfo short response error")
	}
	if _, err := dev.GetBattery(1, 4); err == nil {
		t.Fatal("expected GetBattery short response error")
	}
	if _, err := dev.GetDPI(1, 5, 0); err == nil {
		t.Fatal("expected GetDPI short response error")
	}
}
