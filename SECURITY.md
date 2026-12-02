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

- **`sudo g502x install --udev-only`**: Writes `udev/99-logitech-g502x.rules` to `/etc/udev/rules.d/` so local users (`uaccess` / `plugdev`) can access Logitech HID++ `hidraw` devices without running the daemon as root.
- **Unprivileged runtime**: `g502x` and its systemd user service run unprivileged as the user.
- **No network access**: `g502x` makes zero network calls; `g502x manual` only invokes `xdg-open` on the official Logitech quick-start PDF URL.
