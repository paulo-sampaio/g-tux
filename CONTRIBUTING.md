# Contributing to g-tux

Thank you for contributing! This project intentionally uses **minimal pure-Go dependencies** (`github.com/godbus/dbus/v5` only for the optional session D-Bus API) to stay tiny, fast, and easy to audit.

## Development Workflow

```bash
make fmt     # Format with gofmt -s
make vet     # Run go vet ./...
make test    # Run go test -v -race ./...
make build   # Build static binary bin/g-tux
```

All pull requests must pass `gofmt -s -l .`, `go vet ./...`, and `go test -race ./...` cleanly.

## Architecture

- `cmd/g-tux/` — CLI entrypoint and config-as-code subcommands
- `internal/devices/` — Multi-mouse Logitech G device registry
- `internal/hidpp/` — Low-level Linux `hidraw` + `select(2)` HID++ 2.0/4.2 transport
- `internal/rgb/` — `0x8081` (`PerKeyLightingV2`) framing, gamma breathing, battery gauge, and `0x8110` button masks
- `internal/profiles/` — `0x8100` (`OnboardProfiles`, format 5) sector read/write, binding codec, and CRC-16/CCITT
- `internal/config/` — Zero-dependency TOML parser for `~/.config/g-tux/g-tux.conf`
- `internal/backup/` — Named JSON snapshot backup and restore
- `internal/daemon/` — Profile-aware RGB and thumb-button event loop
- `internal/dbusapi/` — Opt-in session D-Bus RGB override server (`godbus/dbus/v5`)

See [docs/PROTOCOL.md](docs/PROTOCOL.md) for verified wire-level HID++ protocol notes.

## Adding Support for a New Logitech Mouse

See the step-by-step guide in [docs/ADDING_HARDWARE.md](docs/ADDING_HARDWARE.md). Summary:

1. Add its USB wired/receiver PID (if not already listed) to `SupportedPIDs` in `internal/hidpp/hidpp.go` and `udev/99-logitech-g-tux.rules`.
2. Add a `DeviceSpec` entry in `internal/devices/registry.go` with its `NameSubstrings`, `WiredPIDs` / `WirelessPIDs`, `ButtonNames`, and optional `SpyBitMap`.
3. Run `g-tux probe --json` and `g-tux spy --map` to verify its RGB backend (`0x8081` / `0x8071` / `0x8070`) and button bitmask.

## Reporting Hardware Issues

If your Logitech G mouse or firmware behaves differently, please include the output of:

```bash
g-tux list
g-tux probe --json
```
