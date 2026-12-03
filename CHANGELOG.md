# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Opt-in session D-Bus RGB override API (`io.github.paulo_sampaio.GTux.RGB1`) via `[dbus]` in `g-tux.conf`, supporting `SetSolid`, `SetBreathing`, `SetPerLED`, `SetOff`, `ClearOverride`, and `GetStatus` with TTL auto-revert and strict input validation.

## [0.1.0] - 2026-12-02

### Added
- Zero-dependency HID++ 2.0 Linux userspace driver, CLI, and RGB daemon (`g-tux`).
- Multi-mouse device registry (`internal/devices`) supporting G502 X Plus, G502 X Lightspeed, G502 X wired, G502 Hero/Lightspeed, G Pro / Superlight, G305, and G903, plus generic fallback.
- Auto-selected RGB backends (`0x8081`, `0x8071`, `0x8070`) with `solid`, `breathing`, `per_led`, `battery`, and `off` modes.
- Config-as-code management via `~/.config/g-tux/g-tux.conf` (`init-config`, `apply`, `profile apply`, `daemon`).
- Onboard profile inspection, button/G-Shift remapping, and flash backup/restore (`backup create|list|show|restore`).
- Interactive button bitmask mapper (`spy --map`).
- Self-contained binary with embedded udev rules, systemd user unit, and default config (`install` / `uninstall`).
- Protocol documentation (`docs/PROTOCOL.md`) and hardware onboarding guide (`docs/ADDING_HARDWARE.md`).
