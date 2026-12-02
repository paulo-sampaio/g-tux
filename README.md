# g502x

Lightweight, zero-dependency Go userspace driver, config-as-code CLI, and systemd daemon for **Logitech G502 X** mice on Linux.

- **Zero runtime dependencies**: single static `2.5 MiB` Go binary (`~4.6 MiB` RSS, `~0.1%–0.5%` CPU).
- **Config-as-code**: all RGB lighting, thumb-button triggers, and onboard button remaps live in `~/.config/logi/g502x.conf` (TOML).
- **Per-LED RGB (`0x8081`)**: `solid`, `per_led` (all 9 addressable zones), gamma-corrected `breathing`, `off`, and on-demand `battery` gauge (1 LED per 10%, red blink below 10%).
- **Profile-aware daemon**: keep Profile 1 stock and auto-activate your settings when switching to Profile 2 (e.g. via the G9 button).
- **Safe onboard remapping & backups (`0x8100`)**: remap primary + G-Shift buttons with `--dry-run`, CRC-16/CCITT verification, and automatic `pre-remap-*` / `pre-restore-*` snapshots.

## Supported Hardware

| Device | USB VID:PID | RGB Backend |
|---|---|---|
| Logitech Lightspeed Receivers | `046d:c547`, `c539`, `c53f`, `c541`, `c545` | Auto (`0x8081` / `0x8071` / `0x8070`) |
| Logitech G502 X Plus / Lightspeed / Wired | `046d:c095`, `c094`, `c099` | `0x8081` (9 zones) |
| Logitech G502 Hero / G502 Lightspeed | `046d:c08b`, `c08d` | `0x8070` |
| Logitech G Pro / Superlight / Superlight 2 | `046d:c088`, `c09b` | `0x8070` / `0x8071` |
| Logitech G903 / G305 / G203 / G102 | `046d:c086`, `c091`, `c092` | `0x8070` / `0x8071` |

## Requirements

- Linux kernel with `hidraw` (`/dev/hidraw*`)
- **Build-time only**: Go 1.24+ (zero external Go modules)

## Install

Everything (systemd user unit, udev rules, and default config) is embedded inside the single `g502x` binary:

```bash
git clone https://github.com/paulo-sampaio/g-tux g502x
cd g502x
make build
./bin/g502x install
```

`g502x install` installs `~/.local/bin/g502x`, `~/.config/systemd/user/g502x.service`, `~/.config/logi/g502x.conf` (if missing), and enables/starts `g502x.service`.

If `/dev/hidraw*` permissions are missing, install the embedded udev rules:

```bash
sudo ~/.local/bin/g502x install --udev-only
```

Verify permissions and daemon logs:

```bash
g502x list
journalctl --user -u g502x.service -f
```

To uninstall the binary and service (preserving `~/.config/logi/g502x.conf` and backups):

```bash
g502x uninstall
```

## Configuration (`~/.config/logi/g502x.conf`)

See [examples/g502x.conf](examples/g502x.conf) for a full commented template. The daemon hot-reloads `~/.config/logi/g502x.conf` automatically when saved.

### `[rgb]`
- `mode`: `"solid"`, `"breathing"`, `"per_led"`, `"battery"`, `"off"`
- `brightness`: `0`–`100`
- `color`: `#RRGGBB` (used by `solid` and `breathing`)
- `breathing_period_s`: cycle duration in seconds
- `leds`: array of up to 9 `#RRGGBB` colors (zones `0..8`)

### `[rgb.battery]`
- `trigger_button`: button name (`"dpi_shift"`, `"back"`, `"forward"`, ..., or `"none"`) to show battery gauge on press
- `display_seconds`: seconds to display battery gauge before returning to `rgb.mode`
- `always_blink_critical`: blink all 9 LEDs red when battery `< critical_threshold`
- `high_color` (`>= 60%`), `mid_color` (`30–59%`), `low_color` (`10–29%`), `critical_color` (`< 10%`)

### `[daemon]`
- `active_profiles`: list of onboard profile slots (`1`–`5`) where daemon RGB is active (`[2]` keeps Profile 1 stock; `[]` = all profiles)
- `battery_poll_seconds`: battery poll interval (default `60`)
- `fps`: software breathing frame rate (`1`–`60`, default `30`)

### `[profile.<1-5>.buttons]` & `[profile.<1-5>.gshift]`

Physical button names:
`left`, `right`, `middle`, `back`, `dpi_shift`, `forward`, `dpi_down`, `dpi_up`, `profile_cycle`, `wheel_left`, `wheel_right`

Supported actions:
- **Mouse**: `left`, `right`, `middle`, `back`, `forward`, `button1`..`button16`
- **Keyboard & combos**: `a`..`z`, `0`..`9`, `f1`..`f24`, `enter`, `esc`, `tab`, `space`, `ctrl+c`, `ctrl+shift+t`, `super+tab`, `alt+f4`, `hid:0xXX`
- **Media**: `play_pause`, `next_track`, `prev_track`, `stop`, `vol_up`, `vol_down`, `mute`, `consumer:0xXXXX`
- **Mouse special**: `dpi_down`, `dpi_up`, `dpi_cycle`, `dpi_shift`, `g_shift`, `profile_cycle`, `wheel_left`, `wheel_right`, `disabled`

Preview and flash to onboard memory:

```bash
g502x profile apply --slot 2 --dry-run
g502x profile apply --slot 2 --yes
```

## CLI Reference

```bash
# Docs & version
g502x --help
g502x --version
g502x manual            # Opens official Logitech G502 X manual PDF

# Config-as-code
g502x init-config
g502x apply
g502x profile apply --slot 2 --yes
g502x daemon [--debug]

# Backups & restore (flags before positional name)
g502x backup create factory
g502x backup list
g502x backup show factory
g502x backup restore --dry-run factory
g502x backup restore --yes factory

# Read-only inspection
g502x list
g502x probe --json
g502x battery
g502x dpi
g502x rgb zones
g502x profile list
g502x profile show --slot 2
g502x spy [--map]
```

## Official Hardware Manual

- [Logitech G502 X Quick Start Guide (PDF)](https://www.logitech.com/assets/66193/g502-x-artanis-web-qsg.pdf) (or run `g502x manual`)

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup and [docs/ADDING_HARDWARE.md](docs/ADDING_HARDWARE.md) for adding support for new Logitech G mice.

## License

GNU General Public License v3.0 or later ([LICENSE](LICENSE)).
