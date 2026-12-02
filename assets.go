// SPDX-License-Identifier: GPL-3.0-or-later
// Package g502x embeds runtime assets (systemd unit, udev rules, default config) into the g502x binary.
package g502x

import _ "embed"

//go:embed systemd/g502x.service
var SystemdService []byte

//go:embed udev/99-logitech-g502x.rules
var UdevRules []byte

//go:embed examples/g502x.conf
var DefaultConfig []byte
