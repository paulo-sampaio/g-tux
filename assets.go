// SPDX-License-Identifier: GPL-3.0-or-later
// Package gtux embeds runtime assets (systemd unit, udev rules, default config) into the g-tux binary.
package gtux

import _ "embed"

//go:embed systemd/g-tux.service
var SystemdService []byte

//go:embed udev/99-logitech-g-tux.rules
var UdevRules []byte

//go:embed examples/g-tux.conf
var DefaultConfig []byte
