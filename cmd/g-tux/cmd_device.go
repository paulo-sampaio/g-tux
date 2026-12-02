// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/paulo-sampaio/g-tux/internal/config"
	"github.com/paulo-sampaio/g-tux/internal/daemon"
	"github.com/paulo-sampaio/g-tux/internal/devices"
	"github.com/paulo-sampaio/g-tux/internal/hidpp"
	"github.com/paulo-sampaio/g-tux/internal/profiles"
	"github.com/paulo-sampaio/g-tux/internal/rgb"
)

func cmdList(_ []string) error {
	devices, err := hidpp.DiscoverDevices("", "")
	if err != nil {
		return err
	}
	if len(devices) == 0 {
		fmt.Println("No supported Logitech G / Lightspeed hidraw devices found.")
		return &exitError{code: 1}
	}
	missingPerms := false
	for _, d := range devices {
		r, w := "no", "no"
		if d.Readable {
			r = "yes"
		}
		if d.Writable {
			w = "yes"
		}
		tag := ""
		if d.IsHidppInterface {
			tag = " [HID++]"
		}
		iface, proto := d.InterfaceNumber, d.InterfaceProtocol
		if iface == "" {
			iface = "??"
		}
		if proto == "" {
			proto = "??"
		}
		fmt.Printf("%s  %s:%s  iface=%s proto=%s  R=%s W=%s%s  %s\n", d.Path, d.VID, d.PID, iface, proto, r, w, tag, d.Name)
		if d.IsHidppInterface && !(d.Readable && d.Writable) {
			missingPerms = true
		}
	}
	if missingPerms {
		fmt.Println()
		fmt.Println(udevHint)
	}
	return nil
}

func cmdProbe(args []string) error {
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	devPath := fs.String("device", "", "Path to hidraw device")
	devIndex := fs.Int("dev-index", -1, "HID++ device index")
	asJSON := fs.Bool("json", false, "Output JSON")
	_ = fs.Parse(args)

	path, usbPID, devIdx, err := selectDevice(*devPath, *devIndex)
	if err != nil {
		return err
	}
	dev, err := hidpp.Open(path, hidpp.DefaultSwID, nil)
	if err != nil {
		return err
	}
	defer dev.Close()

	maj, min, err := dev.Ping(devIdx)
	if err != nil {
		return err
	}
	features, err := dev.EnumerateFeatures(devIdx)
	if err != nil {
		return err
	}
	byID := make(map[uint16]byte, len(features))
	for _, f := range features {
		byID[f.FeatureID] = f.Index
	}

	report := map[string]any{
		"device":    path,
		"usb_pid":   usbPID,
		"dev_index": devIdx,
		"protocol":  fmt.Sprintf("%d.%d", maj, min),
		"features":  features,
	}
	var devName string
	var wpid uint16
	if idx, ok := byID[0x0005]; ok {
		if name, err := dev.GetDeviceName(devIdx, idx); err == nil {
			devName = name
			report["name"] = name
		}
	}
	if idx, ok := byID[0x0003]; ok {
		if fw, err := dev.GetFirmwareInfo(devIdx, idx); err == nil {
			report["firmware"] = fw
			wpid = hidpp.WirelessPID(fw)
		}
	}
	spec := devices.Lookup(devName, usbPID, wpid, 0)
	report["model"] = spec.Name
	if idx, ok := byID[0x1004]; ok {
		if b, err := dev.GetBattery(devIdx, idx); err == nil {
			report["battery"] = b
		}
	}
	if idx, ok := byID[0x2201]; ok {
		if d, err := dev.GetDPI(devIdx, idx, 0); err == nil {
			report["dpi"] = d
		}
	}
	if ctrl, err := makeRGBBackend(dev, devIdx); err == nil {
		report["rgb_backend"] = ctrl.Name()
		if z, err := ctrl.GetZones(); err == nil {
			report["rgb_zones"] = z
		}
	}
	if idx, ok := byID[0x8100]; ok {
		if ob, err := dev.GetOnboardInfo(devIdx, idx); err == nil {
			report["onboard_profiles"] = ob
		}
		if desc, layout, err := resolveProfileLayout(dev, devIdx, idx, usbPID); err == nil {
			if raw, err := profiles.ReadSector(dev, devIdx, idx, 1, desc.SectorSize); err == nil {
				if prof, err := profiles.ParseProfileSectorWithLayout(raw, 1, layout); err == nil {
					report["profile_1"] = prof
				}
			}
		}
	}

	if *asJSON {
		enc, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(enc))
		return nil
	}

	fmt.Printf("Device:   %s (dev_index=%d)\n", path, devIdx)
	fmt.Printf("Protocol: HID++ %d.%d\n", maj, min)
	if n, ok := report["name"]; ok {
		fmt.Printf("Name:     %v\n", n)
	}
	if b, ok := report["battery"].(hidpp.BatteryInfo); ok {
		fmt.Printf("Battery:  %d%% (%s)\n", b.Level, b.ChargingState)
	}
	if d, ok := report["dpi"].(hidpp.DPIInfo); ok {
		fmt.Printf("DPI:      %d (default=%d)\n", d.CurrentDPI, d.DefaultDPI)
	}
	if z, ok := report["rgb_zones"]; ok {
		fmt.Printf("RGB Zones (%v): %v\n", report["rgb_backend"], z)
	}
	fmt.Printf("\nFeatures (%d):\n", len(features))
	for _, f := range features {
		fmt.Printf("  0x%02X  0x%04X  v%d  %s\n", f.Index, f.FeatureID, f.Version, f.Name)
	}
	return nil
}

func cmdBattery(args []string) error {
	fs := flag.NewFlagSet("battery", flag.ExitOnError)
	devPath := fs.String("device", "", "Path to hidraw device")
	devIndex := fs.Int("dev-index", -1, "HID++ device index")
	_ = fs.Parse(args)

	path, _, devIdx, err := selectDevice(*devPath, *devIndex)
	if err != nil {
		return err
	}
	dev, err := hidpp.Open(path, hidpp.DefaultSwID, nil)
	if err != nil {
		return err
	}
	defer dev.Close()

	feat, err := dev.GetFeature(devIdx, 0x1004)
	if err != nil {
		return err
	}
	if feat == nil {
		return errors.New("UnifiedBattery (0x1004) feature not supported by device")
	}
	info, err := dev.GetBattery(devIdx, feat.Index)
	if err != nil {
		return err
	}
	fmt.Printf("Battery: %d%% (%s, next=%d%%)\n", info.Level, info.ChargingState, info.NextLevel)
	return nil
}

func cmdDPI(args []string) error {
	fs := flag.NewFlagSet("dpi", flag.ExitOnError)
	devPath := fs.String("device", "", "Path to hidraw device")
	devIndex := fs.Int("dev-index", -1, "HID++ device index")
	_ = fs.Parse(args)

	path, _, devIdx, err := selectDevice(*devPath, *devIndex)
	if err != nil {
		return err
	}
	dev, err := hidpp.Open(path, hidpp.DefaultSwID, nil)
	if err != nil {
		return err
	}
	defer dev.Close()

	feat, err := dev.GetFeature(devIdx, 0x2201)
	if err != nil {
		return err
	}
	if feat == nil {
		return errors.New("AdjustableDpi (0x2201) feature not supported by device")
	}
	info, err := dev.GetDPI(devIdx, feat.Index, 0)
	if err != nil {
		return err
	}
	fmt.Printf("Current DPI: %d (default=%d)\n", info.CurrentDPI, info.DefaultDPI)
	return nil
}

func cmdRGB(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: g-tux rgb zones (to change RGB, edit ~/.config/g-tux/g-tux.conf and run `g-tux apply` or `g-tux daemon`)")
	}
	sub := args[0]
	if sub != "zones" {
		return fmt.Errorf("imperative `rgb %s` is disabled (config-as-code); edit ~/.config/g-tux/g-tux.conf and run `g-tux apply` or `g-tux daemon`", sub)
	}
	fs := flag.NewFlagSet("rgb zones", flag.ExitOnError)
	devPath := fs.String("device", "", "Path to hidraw device")
	devIndex := fs.Int("dev-index", -1, "HID++ device index")
	_ = fs.Parse(args[1:])

	path, _, devIdx, err := selectDevice(*devPath, *devIndex)
	if err != nil {
		return err
	}
	dev, err := hidpp.Open(path, hidpp.DefaultSwID, nil)
	if err != nil {
		return err
	}
	defer dev.Close()

	ctrl, err := makeRGBBackend(dev, devIdx)
	if err != nil {
		return err
	}
	zones, err := ctrl.GetZones()
	if err != nil {
		return err
	}
	fmt.Printf("RGB Backend: %s\n", ctrl.Name())
	fmt.Printf("LED zones (%d): %v\n", len(zones), zones)
	return nil
}

func cmdInitConfig(args []string) error {
	fs := flag.NewFlagSet("init-config", flag.ExitOnError)
	target := fs.String("path", config.DefaultConfigPath(), "Target config path")
	force := fs.Bool("force", false, "Overwrite existing config")
	_ = fs.Parse(args)
	if err := config.WriteDefault(*target, *force); err != nil {
		return err
	}
	fmt.Printf("Wrote default config to %s\n", *target)
	return nil
}

func cmdApply(args []string) error {
	fs := flag.NewFlagSet("apply", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config path")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	devIdxArg := -1
	if cfg.Daemon.DevIndex != nil {
		devIdxArg = *cfg.Daemon.DevIndex
	}
	path, _, devIdx, err := selectDevice(cfg.Daemon.Device, devIdxArg)
	if err != nil {
		return err
	}
	dev, err := hidpp.Open(path, hidpp.DefaultSwID, nil)
	if err != nil {
		return err
	}
	defer dev.Close()

	ctrl, err := makeRGBBackend(dev, devIdx)
	if err != nil {
		return err
	}
	zones, err := ctrl.GetZones()
	if err != nil {
		return err
	}
	ctrl.ClaimSwControl()

	switch cfg.RGB.Mode {
	case "off":
		err = ctrl.ApplyUniformColor(zones, rgb.Color{}, false)
	case "solid", "breathing":
		err = ctrl.ApplyUniformColor(zones, rgb.ScaleColor(cfg.RGB.Color, float64(cfg.RGB.Brightness)), false)
	case "per_led":
		err = ctrl.ApplyFrame(rgb.ComputePerLEDFrame(zones, cfg.RGB.LEDs, cfg.RGB.Brightness), false)
	case "battery":
		f1004, e := dev.GetFeature(devIdx, 0x1004)
		if e != nil || f1004 == nil {
			return errors.New("UnifiedBattery (0x1004) feature not supported")
		}
		b, e := dev.GetBattery(devIdx, f1004.Index)
		if e != nil {
			return e
		}
		err = ctrl.ApplyFrame(rgb.ComputeBatteryFrame(zones, b.Level, b.ChargingStatusCode, 0.0, cfg.RGB.Battery, cfg.RGB.Brightness), false)
	}
	if err != nil {
		return err
	}
	fmt.Printf("Applied %s RGB config from %s\n", cfg.RGB.Mode, *cfgPath)
	return nil
}

func cmdDaemon(args []string) error {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(20)
	debug.SetMemoryLimit(4 << 20)

	fs := flag.NewFlagSet("daemon", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultConfigPath(), "Config path")
	dbg := fs.Bool("debug", false, "Enable debug logging")
	_ = fs.Parse(args)
	return daemon.Run(*cfgPath, *dbg)
}
