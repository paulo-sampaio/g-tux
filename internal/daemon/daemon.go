// SPDX-License-Identifier: GPL-3.0-or-later
// Package daemon runs the profile-aware live RGB and thumb-button battery-gauge loop.
package daemon

import (
	"context"
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/paulo-sampaio/g-tux/internal/config"
	"github.com/paulo-sampaio/g-tux/internal/dbusapi"
	"github.com/paulo-sampaio/g-tux/internal/devices"
	"github.com/paulo-sampaio/g-tux/internal/hidpp"
	"github.com/paulo-sampaio/g-tux/internal/rgb"
)

// IsProfileActive returns true if custom RGB should be active for currentProfile.
func IsProfileActive(currentProfile *int, activeProfiles []int) bool {
	if len(activeProfiles) == 0 || currentProfile == nil {
		return true
	}
	for _, p := range activeProfiles {
		if p == *currentProfile {
			return true
		}
	}
	return false
}

type connection struct {
	path     string
	dev      *hidpp.Device
	devIdx   byte
	spec     devices.DeviceSpec
	ctrl     rgb.Backend
	zones    []int
	feat1004 *byte
	feat8100 *byte
	feat8110 *byte
}

func openConnection(cfg config.AppConfig, onEvent hidpp.EventHandler) (*connection, error) {
	hidrawList, err := hidpp.DiscoverDevices("", "")
	if err != nil {
		return nil, err
	}

	var path, pid string
	if cfg.Daemon.Device != "" {
		path = cfg.Daemon.Device
		for _, d := range hidrawList {
			if d.Path == path {
				pid = d.PID
				break
			}
		}
	} else {
		if len(hidrawList) == 0 {
			return nil, fmt.Errorf("no supported Logitech hidraw device found")
		}
		path = hidrawList[0].Path
		pid = hidrawList[0].PID
	}

	devIdx := byte(1)
	if cfg.Daemon.DevIndex != nil {
		devIdx = byte(*cfg.Daemon.DevIndex)
	} else if hidpp.WiredPIDs[pid] {
		devIdx = 0xFF
	}

	dev, err := hidpp.Open(path, hidpp.DefaultSwID, onEvent)
	if err != nil {
		return nil, err
	}

	ctrl, err := rgb.AutoSelectBackend(dev, devIdx)
	if err != nil {
		_ = dev.Close()
		return nil, err
	}
	var f1004Ptr, f8100Ptr, f8110Ptr *byte
	if f, err := dev.GetFeature(devIdx, 0x1004); err == nil && f != nil {
		v := f.Index
		f1004Ptr = &v
	}
	if f, err := dev.GetFeature(devIdx, 0x8100); err == nil && f != nil {
		v := f.Index
		f8100Ptr = &v
	}
	if f, err := dev.GetFeature(devIdx, 0x8110); err == nil && f != nil {
		v := f.Index
		f8110Ptr = &v
	}

	zones, err := ctrl.GetZones()
	if err != nil {
		_ = dev.Close()
		return nil, err
	}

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
	spec := devices.Lookup(devName, pid, wpid, 0)

	return &connection{
		path:     path,
		dev:      dev,
		devIdx:   devIdx,
		spec:     spec,
		ctrl:     ctrl,
		zones:    zones,
		feat1004: f1004Ptr,
		feat8100: f8100Ptr,
		feat8110: f8110Ptr,
	}, nil
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func deviceConfigChanged(prev, next config.DaemonConfig) bool {
	if prev.Device != next.Device {
		return true
	}
	if (prev.DevIndex == nil) != (next.DevIndex == nil) {
		return true
	}
	if prev.DevIndex != nil && *prev.DevIndex != *next.DevIndex {
		return true
	}
	return false
}

func cleanupConnection(conn *connection, wasActive, spyEnabled bool, logger *log.Logger) {
	if conn == nil {
		return
	}
	if spyEnabled {
		_ = syncButtonSpy(conn, false, spyEnabled, logger)
	}
	if wasActive && conn.ctrl != nil {
		conn.ctrl.ReleaseSwControl()
	}
	if conn.dev != nil {
		_ = conn.dev.Close()
	}
}

func syncDBusServer(wantEnabled bool, srv *dbusapi.Server, onChange func(), logger *log.Logger) *dbusapi.Server {
	if wantEnabled && srv == nil {
		s, err := dbusapi.Start(onChange)
		if err != nil {
			logger.Printf("[WARNING] Failed to start session D-Bus API (%s): %v", dbusapi.BusName, err)
			return nil
		}
		logger.Printf("[INFO] Exposed session D-Bus API at %s (%s)", dbusapi.BusName, dbusapi.ObjectPath)
		return s
	}
	if !wantEnabled && srv != nil {
		_ = srv.Close()
		logger.Printf("[INFO] Stopped session D-Bus API")
		return nil
	}
	return srv
}

func clampPollWait(base time.Duration, hasDBus bool, ovExpires, now time.Time) time.Duration {
	if hasDBus && base > 200*time.Millisecond {
		base = 200 * time.Millisecond
	}
	if !ovExpires.IsZero() {
		rem := ovExpires.Sub(now)
		if rem < 20*time.Millisecond {
			rem = 20 * time.Millisecond
		}
		if rem < base {
			base = rem
		}
	}
	return base
}

func syncButtonSpy(conn *connection, wantSpy, spyEnabled bool, logger *log.Logger) bool {
	if conn.feat8110 == nil || wantSpy == spyEnabled {
		return spyEnabled
	}
	var err error
	if wantSpy {
		err = conn.dev.StartButtonSpy(conn.devIdx, *conn.feat8110)
		if err == nil {
			logger.Printf("[INFO] Enabled MouseButtonSpy (0x8110) for thumb-button battery trigger")
		}
	} else {
		err = conn.dev.StopButtonSpy(conn.devIdx, *conn.feat8110)
		if err == nil {
			logger.Printf("[INFO] Disabled MouseButtonSpy (0x8110)")
		}
	}
	if err != nil {
		logger.Printf("[WARNING] Failed to toggle MouseButtonSpy (0x8110): %v", err)
		return spyEnabled
	}
	return wantSpy
}

func fmtOptByte(p *byte) string {
	if p == nil {
		return "none"
	}
	return fmt.Sprintf("%d", *p)
}

func fmtOptInt(p *int) string {
	if p == nil {
		return "none"
	}
	return fmt.Sprintf("%d", *p)
}

// Run runs the live RGB daemon until SIGINT or SIGTERM.
func Run(configPath string, debug bool) error {
	logger := log.New(os.Stderr, "", log.LstdFlags)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := config.Default()
	var lastMtime *time.Time
	if info, err := os.Stat(configPath); err == nil {
		loaded, err := config.Load(configPath)
		if err != nil {
			logger.Printf("[WARNING] Config load error for %s: %v; using defaults", configPath, err)
		} else {
			cfg = loaded
			mt := info.ModTime()
			lastMtime = &mt
			logger.Printf("[INFO] Loaded config %s (mode=%s, brightness=%d%%, active_profiles=%v, trigger_bit=%s, display=%.1fs, fps=%d)",
				configPath, cfg.RGB.Mode, cfg.RGB.Brightness, cfg.Daemon.ActiveProfiles,
				fmtOptInt(cfg.RGB.Battery.TriggerButton), cfg.RGB.Battery.DisplaySeconds, cfg.Daemon.FPS)
		}
	} else {
		logger.Printf("[WARNING] Config %s not found; using defaults (mode=%s, brightness=%d%%, active_profiles=%v)",
			configPath, cfg.RGB.Mode, cfg.RGB.Brightness, cfg.Daemon.ActiveProfiles)
	}

	var dbusDirty atomic.Bool
	dbusSrv := syncDBusServer(cfg.DBus.Enabled, nil, func() { dbusDirty.Store(true) }, logger)
	wasDBusOverride := false

	var conn *connection
	waitingForDevice := false

	var lastBattPoll time.Time
	var lastProfilePoll time.Time
	var lastConfigCheck time.Time
	var currentProfile *int
	var lastLoggedProfile *int
	loggedInactiveOnStart := false
	wasActive := false
	spyEnabled := false

	var lastButtonMask uint16
	var batteryOverlayUntil time.Time
	wasOverlay := false

	battLevel := 100
	var battStatus byte
	battStateName := "unknown"
	var lastCritical *bool
	var lastCharging *bool
	breathingLogged := false
	var lastBreathingRGB *rgb.Color
	staticApplied := false
	startTime := time.Now()

	onEvent := func(respDev, respFeat, respFunc byte, payload []byte) {
		if conn == nil || respDev != conn.devIdx {
			return
		}
		if conn.feat8110 != nil && respFeat == *conn.feat8110 && respFunc == 0 && len(payload) >= 2 {
			mask := rgb.DecodeButtonMask(payload)
			pressed := mask &^ lastButtonMask
			lastButtonMask = mask
			if pressed != 0 && debug {
				logger.Printf("[DEBUG] Button spy press: mask=0x%04X pressed=0x%04X", mask, pressed)
			}
			trig := cfg.RGB.Battery.TriggerButton
			if wasActive && trig != nil && (pressed&(1<<uint(*trig))) != 0 {
				batteryOverlayUntil = time.Now().Add(time.Duration(cfg.RGB.Battery.DisplaySeconds * float64(time.Second)))
				lastBattPoll = time.Time{}
				staticApplied = false
				breathingLogged = false
				lastBreathingRGB = nil
				logger.Printf("[INFO] Thumb button (bit %d) pressed -> showing battery gauge for %.1fs",
					*trig, cfg.RGB.Battery.DisplaySeconds)
			}
		}
	}

	defer func() {
		if dbusSrv != nil {
			_ = dbusSrv.Close()
		}
		cleanupConnection(conn, wasActive, spyEnabled, logger)
		logger.Printf("[INFO] Daemon stopped cleanly.")
	}()

	for ctx.Err() == nil {
		// Hot-reload config on mtime change (throttled to every 2s)
		if lastConfigCheck.IsZero() || time.Since(lastConfigCheck) >= 2*time.Second {
			lastConfigCheck = time.Now()
			if info, err := os.Stat(configPath); err == nil {
				mt := info.ModTime()
				if lastMtime == nil || !mt.Equal(*lastMtime) {
					loaded, err := config.Load(configPath)
					if err != nil {
						logger.Printf("[WARNING] Config reload error for %s: %v", configPath, err)
					} else {
						prevDaemon := cfg.Daemon
						cfg = loaded
						lastMtime = &mt
						staticApplied = false
						breathingLogged = false
						lastBreathingRGB = nil
						lastBattPoll = time.Time{}
						loggedInactiveOnStart = false
						logger.Printf("[INFO] Reloaded config %s (mode=%s, brightness=%d%%, active_profiles=%v, trigger_bit=%s, fps=%d)",
							configPath, cfg.RGB.Mode, cfg.RGB.Brightness, cfg.Daemon.ActiveProfiles,
							fmtOptInt(cfg.RGB.Battery.TriggerButton), cfg.Daemon.FPS)
						dbusSrv = syncDBusServer(cfg.DBus.Enabled, dbusSrv, func() { dbusDirty.Store(true) }, logger)
						if dbusSrv != nil {
							dbusSrv.Handler().Clear()
						}
						wasDBusOverride = false
						if conn != nil && deviceConfigChanged(prevDaemon, loaded.Daemon) {
							logger.Printf("[INFO] Device override changed in config; reconnecting...")
							cleanupConnection(conn, wasActive, spyEnabled, logger)
							conn = nil
							wasActive = false
							spyEnabled = false
						}
					}
				}
			}
		}

		// Ensure device connection
		if conn == nil {
			c, err := openConnection(cfg, onEvent)
			if err != nil {
				if !waitingForDevice {
					logger.Printf("[WARNING] Waiting for Logitech mouse (%v)...", err)
					waitingForDevice = true
				}
				sleepContext(ctx, 2*time.Second)
				continue
			}
			conn = c
			staticApplied = false
			breathingLogged = false
			lastBreathingRGB = nil
			wasActive = false
			spyEnabled = false
			lastButtonMask = 0
			batteryOverlayUntil = time.Time{}
			wasOverlay = false
			lastLoggedProfile = nil
			loggedInactiveOnStart = false
			lastBattPoll = time.Time{}
			lastProfilePoll = time.Time{}
			lastCritical = nil
			lastCharging = nil
			waitingForDevice = false
			logger.Printf("[INFO] Connected to %s (%s, dev_idx=%d, rgb=%s, zones=%v, features: 0x1004=%s, 0x8100=%s, 0x8110=%s)",
				conn.path, conn.spec.Name, conn.devIdx, conn.ctrl.Name(), conn.zones,
				fmtOptByte(conn.feat1004), fmtOptByte(conn.feat8100), fmtOptByte(conn.feat8110))
		}

		now := time.Now()
		if dbusDirty.Swap(false) {
			staticApplied = false
			breathingLogged = false
			lastBreathingRGB = nil
		}
		var ov dbusapi.Override
		var ovActive bool
		if dbusSrv != nil {
			ov, ovActive = dbusSrv.Handler().CurrentOverride(now)
			if wasDBusOverride && !ovActive {
				staticApplied = false
				breathingLogged = false
				lastBreathingRGB = nil
				logger.Printf("[INFO] D-Bus RGB override cleared/expired -> returning to config mode=%s", cfg.RGB.Mode)
			}
			wasDBusOverride = ovActive
		}

		err := func() error {
			// Poll active onboard profile every 0.5s
			if conn.feat8100 != nil && len(cfg.Daemon.ActiveProfiles) > 0 {
				if lastProfilePoll.IsZero() || now.Sub(lastProfilePoll) >= 500*time.Millisecond {
					profResp, err := conn.dev.Request(conn.devIdx, *conn.feat8100, 0x04, nil, time.Second, 1)
					if err != nil {
						return err
					}
					if len(profResp) >= 2 {
						p := int(binary.BigEndian.Uint16(profResp[:2]))
						currentProfile = &p
					}
					lastProfilePoll = now

					if currentProfile != nil && (lastLoggedProfile == nil || *currentProfile != *lastLoggedProfile) {
						if lastLoggedProfile == nil {
							logger.Printf("[INFO] Detected active onboard profile: Profile %d", *currentProfile)
						} else {
							logger.Printf("[INFO] Onboard profile changed: Profile %d -> Profile %d", *lastLoggedProfile, *currentProfile)
						}
						v := *currentProfile
						lastLoggedProfile = &v
					}
				}
			}

			profileActive := IsProfileActive(currentProfile, cfg.Daemon.ActiveProfiles) || (ovActive && cfg.DBus.AllowInactiveProfile)
			if !profileActive {
				if wasActive {
					spyEnabled = syncButtonSpy(conn, false, spyEnabled, logger)
					conn.ctrl.ReleaseSwControl()
					wasActive = false
					wasOverlay = false
					batteryOverlayUntil = time.Time{}
					staticApplied = false
					breathingLogged = false
					lastBreathingRGB = nil
					logger.Printf("[INFO] Profile %s is inactive (active_profiles=%v) -> released SW RGB control back to onboard profile",
						fmtOptInt(currentProfile), cfg.Daemon.ActiveProfiles)
				} else if !loggedInactiveOnStart {
					logger.Printf("[INFO] Profile %s is inactive (active_profiles=%v); keeping onboard settings untouched until you switch",
						fmtOptInt(currentProfile), cfg.Daemon.ActiveProfiles)
					loggedInactiveOnStart = true
				}
				if dbusSrv != nil {
					ap := 0
					if currentProfile != nil {
						ap = *currentProfile
					}
					dbusSrv.Handler().SetStatus(dbusapi.Status{
						Model:          conn.spec.Name,
						ActiveProfile:  ap,
						BatteryLevel:   battLevel,
						ChargingState:  battStateName,
						RGBMode:        cfg.RGB.Mode,
						OverrideActive: ovActive,
						Zones:          conn.zones,
					})
				}
				return conn.dev.PollEvents(clampPollWait(500*time.Millisecond, dbusSrv != nil, ov.ExpiresAt, now))
			}

			if !wasActive {
				conn.ctrl.ClaimSwControl()
				wasActive = true
				staticApplied = false
				breathingLogged = false
				lastBreathingRGB = nil
				lastBattPoll = time.Time{}
				loggedInactiveOnStart = false
				logger.Printf("[INFO] Profile %s activated -> claimed SW RGB control, enabling mode=%s",
					fmtOptInt(currentProfile), cfg.RGB.Mode)
			}

			wantSpy := cfg.RGB.Battery.TriggerButton != nil
			spyEnabled = syncButtonSpy(conn, wantSpy, spyEnabled, logger)

			zones := conn.zones
			mode := cfg.RGB.Mode
			col := cfg.RGB.Color
			leds := cfg.RGB.LEDs
			brightness := cfg.RGB.Brightness
			period := cfg.RGB.BreathingPeriodS
			if ovActive {
				mode = ov.Mode
				col = ov.Color
				leds = ov.LEDs
				brightness = ov.Brightness
				if ov.BreathingPeriodS > 0 {
					period = ov.BreathingPeriodS
				}
			}
			if dbusSrv != nil {
				ap := 0
				if currentProfile != nil {
					ap = *currentProfile
				}
				dbusSrv.Handler().SetStatus(dbusapi.Status{
					Model:          conn.spec.Name,
					ActiveProfile:  ap,
					BatteryLevel:   battLevel,
					ChargingState:  battStateName,
					RGBMode:        mode,
					OverrideActive: ovActive,
					Zones:          zones,
				})
			}
			overlayActive := now.Before(batteryOverlayUntil)

			needBattMonitor := mode == "battery" || overlayActive || cfg.RGB.Battery.AlwaysBlinkCritical
			pollInterval := time.Duration(cfg.Daemon.BatteryPollSeconds) * time.Second
			if battLevel < 15 {
				pollInterval = 15 * time.Second
			}
			if needBattMonitor && conn.feat1004 != nil && (lastBattPoll.IsZero() || now.Sub(lastBattPoll) >= pollInterval) {
				info, err := conn.dev.GetBattery(conn.devIdx, *conn.feat1004)
				if err != nil {
					return err
				}
				if info.Level != battLevel || info.ChargingStatusCode != battStatus || lastBattPoll.IsZero() {
					staticApplied = false
					logger.Printf("[INFO] Battery poll: %d%% (state=%s, code=%d, next=%d%%)",
						info.Level, info.ChargingState, info.ChargingStatusCode, info.NextLevel)
				} else if debug {
					logger.Printf("[DEBUG] Battery poll unchanged: %d%% (%s)", info.Level, info.ChargingState)
				}
				battLevel = info.Level
				battStatus = info.ChargingStatusCode
				battStateName = info.ChargingState
				lastBattPoll = now
			}

			isCritical := battLevel < cfg.RGB.Battery.CriticalThreshold
			isCharging := battStatus == 1 || battStatus == 2 || battStatus == 4

			if lastCritical == nil || isCritical != *lastCritical {
				if isCritical {
					logger.Printf("[WARNING] Battery critical (%d%% < %d%%): blinking all %d LEDs red",
						battLevel, cfg.RGB.Battery.CriticalThreshold, len(zones))
				} else if lastCritical != nil && *lastCritical {
					logger.Printf("[INFO] Battery recovered above critical threshold (%d%%)", battLevel)
				}
				v := isCritical
				lastCritical = &v
			}

			if lastCharging == nil || isCharging != *lastCharging {
				if isCharging && (mode == "battery" || overlayActive) {
					logger.Printf("[INFO] Charging detected (%s): pulsing top battery LED", battStateName)
				} else if lastCharging != nil && *lastCharging {
					logger.Printf("[INFO] Charging stopped (%s)", battStateName)
				}
				v := isCharging
				lastCharging = &v
			}

			showBattery := (isCritical && cfg.RGB.Battery.AlwaysBlinkCritical) || mode == "battery" || overlayActive
			if showBattery {
				if overlayActive && mode != "battery" {
					wasOverlay = true
				}
				if isCritical {
					phase := now.Sub(startTime).Seconds()
					frame := rgb.ComputeBatteryFrame(zones, battLevel, battStatus, phase, cfg.RGB.Battery, cfg.RGB.Brightness)
					if err := conn.ctrl.ApplyFrame(frame, false); err != nil {
						return err
					}
					return conn.dev.PollEvents(500 * time.Millisecond)
				}
				if isCharging {
					frameDt := time.Second / time.Duration(cfg.Daemon.FPS)
					nextTick := now.Add(frameDt)
					phase := now.Sub(startTime).Seconds() / 2.5
					frame := rgb.ComputeBatteryFrame(zones, battLevel, battStatus, phase, cfg.RGB.Battery, cfg.RGB.Brightness)
					if err := conn.ctrl.ApplyFrame(frame, false); err != nil {
						return err
					}
					return conn.dev.PollEvents(time.Until(nextTick))
				}
				if !staticApplied {
					frame := rgb.ComputeBatteryFrame(zones, battLevel, battStatus, 0.0, cfg.RGB.Battery, cfg.RGB.Brightness)
					if err := conn.ctrl.ApplyFrame(frame, false); err != nil {
						return err
					}
					lit := 0
					for _, c := range frame {
						if c != (rgb.Color{}) {
							lit++
						}
					}
					logger.Printf("[INFO] Updated battery-gauge RGB: %d%% -> %d/%d LEDs lit (brightness=%d%%)",
						battLevel, lit, len(zones), cfg.RGB.Brightness)
					staticApplied = true
				}
				wait := 500 * time.Millisecond
				if overlayActive {
					rem := time.Until(batteryOverlayUntil)
					if rem < 50*time.Millisecond {
						rem = 50 * time.Millisecond
					}
					if rem < wait {
						wait = rem
					}
				}
				return conn.dev.PollEvents(wait)
			}

			if wasOverlay {
				wasOverlay = false
				staticApplied = false
				breathingLogged = false
				lastBreathingRGB = nil
				logger.Printf("[INFO] Battery gauge timeout -> returning to RGB mode=%s", mode)
			}

			switch mode {
			case "off":
				if !staticApplied {
					if err := conn.ctrl.ApplyUniformColor(zones, rgb.Color{}, false); err != nil {
						return err
					}
					staticApplied = true
					logger.Printf("[INFO] Applied RGB mode=off to %d zones", len(zones))
				}
				return conn.dev.PollEvents(clampPollWait(500*time.Millisecond, dbusSrv != nil, ov.ExpiresAt, now))

			case "solid":
				if !staticApplied {
					scaled := rgb.ScaleColor(col, float64(brightness))
					if err := conn.ctrl.ApplyUniformColor(zones, scaled, false); err != nil {
						return err
					}
					staticApplied = true
					logger.Printf("[INFO] Applied RGB mode=solid color=%s brightness=%d%% to %d zones",
						col.Hex(), brightness, len(zones))
				}
				return conn.dev.PollEvents(clampPollWait(500*time.Millisecond, dbusSrv != nil, ov.ExpiresAt, now))

			case "per_led":
				if !staticApplied {
					frame := rgb.ComputePerLEDFrame(zones, leds, brightness)
					if err := conn.ctrl.ApplyFrame(frame, false); err != nil {
						return err
					}
					staticApplied = true
					logger.Printf("[INFO] Applied RGB mode=per_led (%d colors, brightness=%d%%) to %d zones",
						len(leds), brightness, len(zones))
				}
				return conn.dev.PollEvents(clampPollWait(500*time.Millisecond, dbusSrv != nil, ov.ExpiresAt, now))

			case "breathing":
				if !breathingLogged {
					logger.Printf("[INFO] Started zero-alloc software breathing color=%s period=%.1fs brightness=%d%% fps=%d",
						col.Hex(), period, brightness, cfg.Daemon.FPS)
					breathingLogged = true
				}
				frameDt := time.Second / time.Duration(cfg.Daemon.FPS)
				nextTick := now.Add(frameDt)
				phase := now.Sub(startTime).Seconds() / period
				bCol := rgb.ComputeBreathingColor(col, phase, brightness, 2)
				if lastBreathingRGB == nil || bCol != *lastBreathingRGB {
					if err := conn.ctrl.ApplyUniformColor(zones, bCol, false); err != nil {
						return err
					}
					v := bCol
					lastBreathingRGB = &v
				}
				if debug {
					logger.Printf("[DEBUG] Breathing tick phase=%.2f rgb=%s", phase, bCol.Hex())
				}
				return conn.dev.PollEvents(time.Until(nextTick))
			}

			return conn.dev.PollEvents(clampPollWait(500*time.Millisecond, dbusSrv != nil, ov.ExpiresAt, now))
		}()

		if err != nil {
			logger.Printf("[WARNING] Lost connection to mouse (%v); will reconnect...", err)
			_ = conn.dev.Close()
			conn = nil
			wasActive = false
			spyEnabled = false
			waitingForDevice = true
			sleepContext(ctx, 2*time.Second)
		}
	}
	return nil
}
