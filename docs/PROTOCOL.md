# Logitech G502 X HID++ 2.0/4.2 Protocol Notes

Notes verified against live **G502 X Plus** hardware (`046d:c547`, firmware `MPM 27.00.0016`, HID++ 4.2) on `/dev/hidraw*` (`bInterfaceNumber=02`, `bInterfaceProtocol=00`).

## HID++ 2.0 Framing

- **Short report (`0x10`)**: 7 bytes (`[0x10, devIdx, featIdx, (funcID<<4)|swID, p0, p1, p2]`)
- **Long report (`0x11`)**: 20 bytes (`[0x11, devIdx, featIdx, (funcID<<4)|swID, p0..p15]`)
- **Error frame**: `raw[2] == 0xFF`, `raw[3] == featIdx`, `raw[4] == expectedFuncSW`, `raw[5] == errorCode`

## RGB Lighting (`0x8081` PerKeyLightingV2 + `0x8071` RgbEffects)

- **`0x8071` v2** reports `0` legacy clusters on G502 X Plus; software control takeover uses `fn 5` with `[0x01|0x00, 0x03, 0x05]`.
- **`0x8081` fn 0** (`get_rgb_zone_presence`): returns a 14-byte bitmask at `payload[2:16]`. On G502 X Plus (`ff 01 ...`), valid LED zone IDs are **0-indexed `0..8`** (8 LightSync strip LEDs + 1 status LED).
- **`0x8081` fn 1** (`set_individual_rgb_zones`): stages up to 4 `(zoneID, R, G, B)` tuples per 16-byte payload. Unused slots in a partial chunk **must repeat the last valid entry** (padding with `0x00` would overwrite Zone 0).
- **`0x8081` fn 6** (`set_rgb_zones_single_value`): stages `[R, G, B, zone0, zone1, ...]` padded with `0xFF` sentinel in 1 packet.
- **`0x8081` fn 7** (`frame_end`): commits staged frame (`[persistFlag, 0x00, 0x00]`).

## Onboard Profiles (`0x8100`, Format 5)

- **Sector size**: `255` bytes (queried via `0x8100` fn `0` at bytes `[7:9]`).
- **Reading sectors**: `0x8100` fn `5` reads 16 bytes at `(sector, offset)`. Requesting `offset >= 0xF0` on a 255-byte sector times out; read `0, 16, ..., 224` and finish with an overlapping read at `offset = 239` (`255 - 16`).
- **Checksum**: Trailing 2 bytes (`[253:255]`) are big-endian **CRC-16/CCITT-FALSE** (`poly=0x1021`, `init=0xFFFF`) over bytes `0..252`.
- **Writing sectors**: `fn 6` (`memoryAddrWrite`: `sector, 0, len`), `fn 7` (`memoryWrite` in 16-byte chunks), `fn 8` (`memoryWriteEnd`).
- **Button tables**: 11 × 4-byte bindings at `0x20..0x4B` (primary) and `0x50..0x7B` (G-Shift).

## MouseButtonSpy (`0x8110`)

- `fn 1` starts and `fn 2` stops spontaneous `swID == 0` button notifications (`fn 0`).
- `payload[0:2]` is a **big-endian `uint16`** bitmask:
  - `left=0`, `right=1`, `middle=2`, `back=3`, `dpi_shift=4`, `forward=5`, `wheel_left=6`, `wheel_right=7`, `profile_cycle=8`, `dpi_up=9`, `dpi_down=10`.
