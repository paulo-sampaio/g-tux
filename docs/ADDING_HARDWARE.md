# Adding Support for a New Logitech Mouse

This guide walks through adding support for a new Logitech G HID++ 2.0 mouse (wired, Lightspeed receiver, or PowerPlay).

## Prerequisites

- Build tools: `go` (1.24+), `make`, `usbutils` (`lsusb`)
- A local build of the CLI:

```bash
make build
```

All commands below assume `./bin/g-tux` from the repository root.

---

## Step 1: Identify the USB Vendor/Product IDs

Plug in the mouse (wired) or its Lightspeed/PowerPlay receiver and find its USB PID (`046d:XXXX`):

```bash
lsusb | grep -i logitech
```

You can also inspect the kernel hidraw bindings directly:

```bash
for d in /sys/class/hidraw/hidraw*/device/uevent; do
  echo "=== $d ==="
  grep -E 'HID_ID|HID_NAME' "$d"
done
```

Note whether the device is:
- **Wired mouse** (e.g. `046d:c099`)
- **Lightspeed / PowerPlay receiver** (e.g. `046d:c547`, `046d:c539`, `046d:c53f`, `046d:c54d`)

---

## Step 2: Register the USB PID and udev Rule (If Missing)

Check whether the USB PID (lowercase 4-hex-digit string, e.g. `c099`) is already in `SupportedPIDs` in `internal/hidpp/hidpp.go` and in `udev/99-logitech-g-tux.rules`.

1. In `internal/hidpp/hidpp.go`:
   - Add the PID to `SupportedPIDs`.
   - If it is a direct wired mouse PID (not a wireless receiver), also add it to `WiredPIDs`.
2. In `udev/99-logitech-g-tux.rules`:
   - Add matching `SUBSYSTEM=="hidraw"` and `KERNEL=="hidraw*"` rules for the new `idProduct`.
   - Note: `assets.go` embeds `udev/99-logitech-g-tux.rules` directly into the `g-tux` binary, so `make build` picks up changes automatically.
3. Reload udev rules (or run `sudo ./bin/g-tux install --udev-only` / `udevadm`):

```bash
sudo udevadm control --reload-rules && sudo udevadm trigger --subsystem-match=hidraw
```

Rebuild before probing:

```bash
make build
```

---

## Step 3: Probe the Device (`g-tux probe --json`)

Verify the device is discovered and inspect its HID++ 2.0 feature table and firmware entities:

```bash
./bin/g-tux list
./bin/g-tux probe --json
```

If multiple devices are connected, pass `--device <hidrawN>` or `--dev-index <N>`.

From `probe --json`, record:
- **Device name** (`name`), **USB PID** (`usb_pid`), and matched **model** (`model`)
- **Wireless PID**: look in `firmware` (from `0x0003` `DeviceFwVersion`, where each entry has `entity`, `type`, `prefix`, `version`, `active`, `raw`); `hidpp.WirelessPID(firmware)` extracts the 16-bit wireless PID from bytes `9:11` of the active entity's `raw` hex (e.g. `0x4099`)
- **Supported HID++ features**:
  - RGB feature: `0x8081` (`PerKeyLightingV2`), `0x8071` (`RgbEffects`), or `0x8070` (`ColorLedEffects`)
  - Onboard Profiles: `0x8100`
  - Adjustable DPI: `0x2201`
  - Report Rate: `0x8060`
  - Mouse Button Spy: `0x8110` (`MouseButtonSpy`, used by `spy --map` and battery-gauge trigger)

---

## Step 4: Back Up Onboard Memory & Map Buttons

Before changing any settings, take a backup of the mouse's onboard memory:

```bash
./bin/g-tux backup create before-test
```

Next, capture button bitmasks interactively using `spy --map`:

```bash
./bin/g-tux spy --map
```

Press each physical button one at a time and record:
- Which bit index (0-based) or hex mask (`0x...`) lights up for each button
- The physical button order reported by the mouse's `0x8100` onboard profile (`profile show --slot 1`, button index `0..N-1`)

Then verify RGB zones and onboard profile metadata:

```bash
./bin/g-tux rgb zones
./bin/g-tux profile list
./bin/g-tux profile show --slot 1
```

---

## Step 5: Add a `DeviceSpec` in `internal/devices/registry.go`

Add a new `DeviceSpec` entry to `AllSpecs` in `internal/devices/registry.go`. Place more specific `NameSubstrings` before broader ones if names overlap.

```go
{
	ID:             "g-example",
	Name:           "Logitech G Example",
	NameSubstrings: []string{"G Example"},
	WiredPIDs:      []string{"c0xx"},
	WirelessPIDs:   []uint16{0x40xx},
	ButtonNames: []string{
		"left",
		"right",
		"middle",
		"back",
		"forward",
		"dpi_cycle",
	},
	SpyBitMap: map[string]int{
		"left":      0,
		"right":     1,
		"middle":    2,
		"back":      3,
		"forward":   4,
		"dpi_cycle": 5,
	},
},
```

Field notes:
- `ID`: short lowercase identifier (e.g. `"g502x-plus"`, `"gpro-superlight"`).
- `Name`: human-readable model name.
- `NameSubstrings`: case-insensitive substrings matched against the HID++ `0x0005` device name.
- `WiredPIDs` / `WirelessPIDs`: matched by `devices.Lookup(deviceName, usbPID, wirelessPID, buttonCount)` in priority order (`WirelessPIDs` -> `NameSubstrings` -> `WiredPIDs` -> `GenericSpec`).
- `ButtonNames`: ordered lowercase snake_case list matching the mouse's onboard profile button slots (`0..N-1`).
- `SpyBitMap`: optional map of button name to `0x8110` (`MouseButtonSpy`) bitmask bit index when the spy bit position differs from the profile button order.

---

## Step 6: Extend Profile Layouts or RGB Backends (Only If Needed)

Most Logitech G HID++ 2.0 mice work out of the box with the existing `0x8100` profile parser and `0x8081`/`0x8071`/`0x8070` RGB backends:

- **Onboard profile button offsets (`internal/profiles/profiles.go`)**:
  - `g-tux profile list` / `profile show --slot 1` reports `format_id` from `ProfileDescription`.
  - If your mouse uses a `format_id` whose primary or G-Shift button table offsets differ from `LayoutForFormat(formatID byte, names []string)`, add a `case` for that `formatID` in `LayoutForFormat` with the verified `PrimaryOffset` and `GShiftOffset`.
- **RGB lighting (`internal/rgb/rgb.go`)**:
  - `AutoSelectBackend` probes `0x8081`, `0x8071`, and `0x8070` automatically.
  - If a device exposes a different RGB feature ID or zone mapping, implement `rgb.Backend` (`Name`, `GetZones`, `ClaimSwControl`, `ReleaseSwControl`, `ApplyFrame`, `ApplyUniformColor`) and register it in `AutoSelectBackend`.

Verify profile parsing and dry-run application without writing to flash:

```bash
./bin/g-tux profile list
./bin/g-tux profile show --slot 1
./bin/g-tux profile apply --slot 1 --dry-run
```

---

## Step 7: Add Unit Tests & Verify

1. Add a test case in `internal/devices/registry_test.go` covering `devices.Lookup` by wireless PID, wired PID, and/or name substring for the new `DeviceSpec`.
2. If you added a `LayoutForFormat` case or `rgb.Backend`, add unit tests in `internal/profiles/profiles_test.go` or `internal/rgb/rgb_test.go`.
3. Run formatting, vet, tests, and build:

```bash
make fmt && make vet && make test && make build
```

### Pull Request Checklist

- [ ] USB PID added to `SupportedPIDs` (and `WiredPIDs` if wired) in `internal/hidpp/hidpp.go`
- [ ] udev rule added to `udev/99-logitech-g-tux.rules` (if new USB PID)
- [ ] `DeviceSpec` added to `AllSpecs` in `internal/devices/registry.go`
- [ ] `g-tux probe --json`, `g-tux rgb zones`, `g-tux profile list`, `g-tux profile show --slot 1`, and `g-tux profile apply --slot 1 --dry-run` verified on real hardware
- [ ] Unit tests added and `make fmt && make vet && make test && make build` passes cleanly
- [ ] No personal/local file paths or backup binaries committed
