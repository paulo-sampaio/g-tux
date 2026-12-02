// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/paulo-sampaio/g-tux/internal/devices"
	"github.com/paulo-sampaio/g-tux/internal/hidpp"
	"github.com/paulo-sampaio/g-tux/internal/rgb"
)

var spyButtonLabels = map[string]string{
	"left":          "Left Click",
	"right":         "Right Click",
	"middle":        "Middle Click (wheel press)",
	"back":          "Back (rear thumb button, G4)",
	"forward":       "Forward (upper thumb button, G5)",
	"dpi_shift":     "DPI Shift (big front thumb paddle)",
	"dpi_down":      "DPI Down (G7, front-left index button)",
	"dpi_up":        "DPI Up (G8, back-left index button)",
	"dpi_cycle":     "DPI Cycle",
	"profile_cycle": "Profile Cycle (G9, behind wheel toggle)",
	"wheel_left":    "Scroll Wheel Tilt Left",
	"wheel_right":   "Scroll Wheel Tilt Right",
	"right_back":    "Right Side Back",
	"right_forward": "Right Side Forward",
}

func cmdSpy(args []string) error {
	fs := flag.NewFlagSet("spy", flag.ExitOnError)
	devPath := fs.String("device", "", "Path to hidraw device")
	devIndex := fs.Int("dev-index", -1, "HID++ device index")
	doMap := fs.Bool("map", false, "Interactively map all physical buttons to JSON")
	outPath := fs.String("out", "button_map.json", "Output JSON path for --map")
	_ = fs.Parse(args)

	path, usbPID, devIdx, err := selectDevice(*devPath, *devIndex)
	if err != nil {
		return err
	}

	bitToName := make(map[int]string, len(rgb.ButtonBitMap))
	for k, v := range rgb.ButtonBitMap {
		bitToName[v] = k
	}

	var featIdx byte
	var latestMask uint16
	var latestPayload []byte

	dev, err := hidpp.Open(path, hidpp.DefaultSwID, func(d, f, fn byte, payload []byte) {
		if d == devIdx && f == featIdx && fn == 0 && len(payload) >= 2 {
			mask := rgb.DecodeButtonMask(payload)
			latestMask = mask
			latestPayload = append([]byte(nil), payload...)
			if !*doMap {
				var bits []int
				var names []string
				for b := 0; b < 16; b++ {
					if (mask & (1 << uint(b))) != 0 {
						bits = append(bits, b)
						if n := bitToName[b]; n != "" {
							names = append(names, n)
						} else {
							names = append(names, fmt.Sprintf("bit%d", b))
						}
					}
				}
				fmt.Printf("mask=0x%04X  bits=%v  buttons=%v  raw=%x\n", mask, bits, names, payload[:min(4, len(payload))])
			}
		}
	})
	if err != nil {
		return err
	}
	defer dev.Close()

	var devName string
	var wpid uint16
	if f0005, err := dev.GetFeature(devIdx, 0x0005); err == nil && f0005 != nil {
		devName, _ = dev.GetDeviceName(devIdx, f0005.Index)
	}
	if f0003, err := dev.GetFeature(devIdx, 0x0003); err == nil && f0003 != nil {
		if fw, err := dev.GetFirmwareInfo(devIdx, f0003.Index); err == nil {
			wpid = hidpp.WirelessPID(fw)
		}
	}
	spec := devices.Lookup(devName, usbPID, wpid, 0)
	if len(spec.SpyBitMap) > 0 {
		bitToName = make(map[int]string, len(spec.SpyBitMap))
		for k, v := range spec.SpyBitMap {
			bitToName[v] = k
		}
	}

	feat, err := dev.GetFeature(devIdx, 0x8110)
	if err != nil || feat == nil {
		return errors.New("MouseButtonSpy (0x8110) feature not supported by device")
	}
	featIdx = feat.Index
	if err := dev.StartButtonSpy(devIdx, featIdx); err != nil {
		return err
	}
	defer func() { _ = dev.StopButtonSpy(devIdx, featIdx) }()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	if !*doMap {
		fmt.Println("Listening for mouse button events (Ctrl+C to stop)...")
		for {
			select {
			case <-sigCh:
				return nil
			default:
				_ = dev.PollEvents(250 * time.Millisecond)
			}
		}
	}

	type prompt struct{ key, label string }
	prompts := make([]prompt, 0, len(spec.ButtonNames))
	for _, key := range spec.ButtonNames {
		label := spyButtonLabels[key]
		if label == "" {
			label = key
		}
		prompts = append(prompts, prompt{key: key, label: label})
	}

	stdinLines := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			stdinLines <- sc.Text()
		}
	}()

	buttonsMap := make(map[string]map[string]any)
	byBit := make(map[string]string)
	fmt.Println("Interactive button mapper (press Enter to skip any button, Ctrl+C to abort).")
	for _, p := range prompts {
		deadline := time.Now().Add(2 * time.Second)
		for latestMask != 0 && time.Now().Before(deadline) {
			_ = dev.PollEvents(50 * time.Millisecond)
		}
		lastSeen := latestMask
		fmt.Printf("Press [%s] ... ", p.label)
		for {
			select {
			case <-sigCh:
				fmt.Println("\naborted")
				return nil
			case <-stdinLines:
				fmt.Println("skipped")
				goto nextPrompt
			default:
			}
			_ = dev.PollEvents(100 * time.Millisecond)
			pressed := latestMask &^ lastSeen
			lastSeen = latestMask
			if pressed != 0 {
				var bits []int
				for b := 0; b < 16; b++ {
					if (pressed & (1 << uint(b))) != 0 {
						bits = append(bits, b)
						byBit[strconv.Itoa(b)] = p.key
					}
				}
				rawHex := fmt.Sprintf("%x", latestPayload[:min(4, len(latestPayload))])
				buttonsMap[p.key] = map[string]any{
					"label": p.label,
					"bit":   bits[0],
					"mask":  fmt.Sprintf("0x%04X", pressed),
					"raw":   rawHex,
				}
				fmt.Printf("bit=%d  mask=0x%04X  raw=%s\n", bits[0], pressed, rawHex)
				break
			}
		}
	nextPrompt:
	}

	if dir := filepath.Dir(*outPath); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	doc := map[string]any{
		"device":    path,
		"dev_index": devIdx,
		"buttons":   buttonsMap,
		"by_bit":    byBit,
	}
	encoded, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(*outPath, append(encoded, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("\nSaved real button map to %s\n", *outPath)
	return nil
}
