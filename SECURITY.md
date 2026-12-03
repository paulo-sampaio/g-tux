# Security Policy

## Supported Versions

| Version | Supported |
| ------- | --------- |
| 0.1.x   | Yes       |

## Reporting a Vulnerability

Please do not open public issues for security vulnerabilities.

Report vulnerabilities privately via GitHub Security Advisories:
https://github.com/paulo-sampaio/g-tux/security/advisories/new

## Security Model Notes

- **`sudo g-tux install --udev-only`**: Writes `udev/99-logitech-g-tux.rules` to `/etc/udev/rules.d/` so the logged-in console user (`uaccess`) can access Logitech HID++ `hidraw` devices without running the daemon as root.
- **Unprivileged runtime**: `g-tux` and its systemd user service run unprivileged as the user.
- **No network access**: `g-tux` makes zero network calls; `g-tux manual` only invokes `xdg-open` on the official Logitech quick-start PDF URL.
- **Opt-in session D-Bus API (`[dbus]`)**:
  - Disabled by default (`[dbus].enabled = false`).
  - Binds only to the user's local session D-Bus (`$DBUS_SESSION_BUS_ADDRESS`, authenticated per-UID by `dbus-daemon`/`dbus-broker`); sandboxed Flatpak/Snap apps cannot call `io.github.paulo_sampaio.GTux` unless explicitly granted permission.
  - Exposes **ephemeral RGB overrides only** (`SetSolid`, `SetBreathing`, `SetPerLED`, `SetOff`, `ClearOverride`, `GetStatus`); callers cannot edit `g-tux.conf`, flash onboard memory, or remap buttons.
  - All inputs are strictly bounded (`brightness` 0–100, `period_seconds` 0.5–60.0, `ttl_seconds` 0–86400, `colors` 1–64 valid hex strings, `NaN`/`Inf` rejected).
