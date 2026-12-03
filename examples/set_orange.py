#!/usr/bin/env python3
"""Example client that asks g-tux over session D-Bus to set the mouse RGB to orange."""

import argparse
import subprocess
import sys

BUS_NAME = "io.github.paulo_sampaio.GTux"
OBJECT_PATH = "/io/github/paulo_sampaio/GTux"
INTERFACE = "io.github.paulo_sampaio.GTux.RGB1"


def set_solid(color: str, brightness: int, ttl_seconds: float) -> None:
    """Call SetSolid(color, brightness, ttl_seconds) via busctl --user."""
    cmd = [
        "busctl",
        "--user",
        "call",
        BUS_NAME,
        OBJECT_PATH,
        INTERFACE,
        "SetSolid",
        "syd",
        color,
        str(brightness),
        str(ttl_seconds),
    ]
    subprocess.run(cmd, check=True)


def main() -> int:
    parser = argparse.ArgumentParser(description="Set g-tux mouse color via session D-Bus.")
    parser.add_argument("--color", default="#ff6600", help="Hex RGB color (default: #ff6600 orange)")
    parser.add_argument("--brightness", type=int, default=80, help="Brightness 0-100 (default: 80)")
    parser.add_argument("--ttl", type=float, default=10.0, help="Seconds before reverting, 0=sticky (default: 10.0)")
    args = parser.parse_args()

    try:
        set_solid(args.color, args.brightness, args.ttl)
    except FileNotFoundError:
        print("Error: busctl not found (install systemd).", file=sys.stderr)
        return 1
    except subprocess.CalledProcessError as err:
        print(f"Error: D-Bus call failed (exit {err.returncode}). Is g-tux running with [dbus].enabled = true?", file=sys.stderr)
        return err.returncode
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
