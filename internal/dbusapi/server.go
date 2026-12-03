// SPDX-License-Identifier: GPL-3.0-or-later
// Package dbusapi exposes an opt-in session D-Bus API for ephemeral mouse RGB overrides.
package dbusapi

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/paulo-sampaio/g-tux/internal/rgb"
)

const (
	// BusName is the well-known session D-Bus name owned by g-tux when enabled.
	BusName = "io.github.paulo_sampaio.GTux"
	// ObjectPath is the D-Bus object path for the g-tux daemon.
	ObjectPath = dbus.ObjectPath("/io/github/paulo_sampaio/GTux")
	// InterfaceName is the D-Bus interface for ephemeral RGB overrides and status.
	InterfaceName = "io.github.paulo_sampaio.GTux.RGB1"

	// MaxTTLSeconds caps temporary RGB override lifetimes at 24 hours.
	MaxTTLSeconds = 86400.0
	// MaxLEDs caps the number of per-LED colors accepted in SetPerLED.
	MaxLEDs = 64

	errInvalidArgs = "io.github.paulo_sampaio.GTux.Error.InvalidArgs"
)

// Override represents an active ephemeral RGB override from D-Bus.
type Override struct {
	Active           bool
	Mode             string
	Color            rgb.Color
	LEDs             []rgb.Color
	Brightness       int
	BreathingPeriodS float64
	ExpiresAt        time.Time
}

// Status holds the current daemon state exposed via GetStatus.
type Status struct {
	Model          string
	ActiveProfile  int
	BatteryLevel   int
	ChargingState  string
	RGBMode        string
	OverrideActive bool
	Zones          []int
}

// Handler implements the io.github.paulo_sampaio.GTux.RGB1 D-Bus interface.
type Handler struct {
	mu       sync.RWMutex
	override Override
	status   Status
	onChange func()
}

// NewHandler creates a Handler that invokes onChange when overrides are updated or cleared.
func NewHandler(onChange func()) *Handler {
	return &Handler{onChange: onChange}
}

func invalidArgs(format string, args ...any) *dbus.Error {
	return &dbus.Error{
		Name: errInvalidArgs,
		Body: []any{fmt.Sprintf(format, args...)},
	}
}

func validateTTL(ttl float64) *dbus.Error {
	if math.IsNaN(ttl) || math.IsInf(ttl, 0) || ttl < 0 || ttl > MaxTTLSeconds {
		return invalidArgs("ttl_seconds must be between 0 and %.0f", MaxTTLSeconds)
	}
	return nil
}

func validateBrightness(b uint8) *dbus.Error {
	if b > 100 {
		return invalidArgs("brightness must be 0..100, got %d", b)
	}
	return nil
}

func validatePeriod(p float64) *dbus.Error {
	if math.IsNaN(p) || math.IsInf(p, 0) || p < 0.5 || p > 60.0 {
		return invalidArgs("period_seconds must be between 0.5 and 60.0")
	}
	return nil
}

func expiryFromTTL(now time.Time, ttl float64) time.Time {
	if ttl <= 0 {
		return time.Time{}
	}
	return now.Add(time.Duration(ttl * float64(time.Second)))
}

func (h *Handler) notifyChange() {
	if h.onChange != nil {
		h.onChange()
	}
}

// SetSolid sets an ephemeral solid RGB color override.
func (h *Handler) SetSolid(color string, brightness uint8, ttlSeconds float64) *dbus.Error {
	c, err := rgb.ParseHex(color)
	if err != nil {
		return invalidArgs("%v", err)
	}
	if derr := validateBrightness(brightness); derr != nil {
		return derr
	}
	if derr := validateTTL(ttlSeconds); derr != nil {
		return derr
	}

	h.mu.Lock()
	h.override = Override{
		Active:     true,
		Mode:       "solid",
		Color:      c,
		Brightness: int(brightness),
		ExpiresAt:  expiryFromTTL(time.Now(), ttlSeconds),
	}
	h.mu.Unlock()
	h.notifyChange()
	return nil
}

// SetBreathing sets an ephemeral gamma-corrected breathing RGB override.
func (h *Handler) SetBreathing(color string, periodSeconds float64, brightness uint8, ttlSeconds float64) *dbus.Error {
	c, err := rgb.ParseHex(color)
	if err != nil {
		return invalidArgs("%v", err)
	}
	if derr := validatePeriod(periodSeconds); derr != nil {
		return derr
	}
	if derr := validateBrightness(brightness); derr != nil {
		return derr
	}
	if derr := validateTTL(ttlSeconds); derr != nil {
		return derr
	}

	h.mu.Lock()
	h.override = Override{
		Active:           true,
		Mode:             "breathing",
		Color:            c,
		Brightness:       int(brightness),
		BreathingPeriodS: periodSeconds,
		ExpiresAt:        expiryFromTTL(time.Now(), ttlSeconds),
	}
	h.mu.Unlock()
	h.notifyChange()
	return nil
}

// SetPerLED sets an ephemeral per-zone RGB color override.
func (h *Handler) SetPerLED(colors []string, brightness uint8, ttlSeconds float64) *dbus.Error {
	if len(colors) == 0 || len(colors) > MaxLEDs {
		return invalidArgs("colors must contain 1..%d hex entries, got %d", MaxLEDs, len(colors))
	}
	if derr := validateBrightness(brightness); derr != nil {
		return derr
	}
	if derr := validateTTL(ttlSeconds); derr != nil {
		return derr
	}

	parsed := make([]rgb.Color, 0, len(colors))
	for _, s := range colors {
		c, err := rgb.ParseHex(s)
		if err != nil {
			return invalidArgs("%v", err)
		}
		parsed = append(parsed, c)
	}

	h.mu.Lock()
	h.override = Override{
		Active:     true,
		Mode:       "per_led",
		LEDs:       parsed,
		Brightness: int(brightness),
		ExpiresAt:  expiryFromTTL(time.Now(), ttlSeconds),
	}
	h.mu.Unlock()
	h.notifyChange()
	return nil
}

// SetOff turns LEDs off as an ephemeral override.
func (h *Handler) SetOff(ttlSeconds float64) *dbus.Error {
	if derr := validateTTL(ttlSeconds); derr != nil {
		return derr
	}

	h.mu.Lock()
	h.override = Override{
		Active:    true,
		Mode:      "off",
		ExpiresAt: expiryFromTTL(time.Now(), ttlSeconds),
	}
	h.mu.Unlock()
	h.notifyChange()
	return nil
}

// ClearOverride removes any active D-Bus RGB override and returns to config settings.
func (h *Handler) ClearOverride() *dbus.Error {
	h.Clear()
	h.notifyChange()
	return nil
}

// GetStatus returns a read-only snapshot of mouse and RGB daemon state.
func (h *Handler) GetStatus() (map[string]dbus.Variant, *dbus.Error) {
	h.mu.RLock()
	st := h.status
	ovActive := h.override.Active && (h.override.ExpiresAt.IsZero() || time.Now().Before(h.override.ExpiresAt))
	h.mu.RUnlock()

	zones := make([]int32, len(st.Zones))
	for i, z := range st.Zones {
		zones[i] = int32(z)
	}

	return map[string]dbus.Variant{
		"model":           dbus.MakeVariant(st.Model),
		"active_profile":  dbus.MakeVariant(int32(st.ActiveProfile)),
		"battery_level":   dbus.MakeVariant(int32(st.BatteryLevel)),
		"charging_state":  dbus.MakeVariant(st.ChargingState),
		"rgb_mode":        dbus.MakeVariant(st.RGBMode),
		"override_active": dbus.MakeVariant(ovActive || st.OverrideActive),
		"zones":           dbus.MakeVariant(zones),
	}, nil
}

// CurrentOverride returns the active override if present and not expired.
func (h *Handler) CurrentOverride(now time.Time) (Override, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if !h.override.Active {
		return Override{}, false
	}
	if !h.override.ExpiresAt.IsZero() && !now.Before(h.override.ExpiresAt) {
		h.override = Override{}
		return Override{}, false
	}
	ov := h.override
	if len(ov.LEDs) > 0 {
		ov.LEDs = append([]rgb.Color(nil), ov.LEDs...)
	}
	return ov, true
}

// Clear removes any active D-Bus override.
func (h *Handler) Clear() {
	h.mu.Lock()
	h.override = Override{}
	h.mu.Unlock()
}

// SetStatus updates the daemon status snapshot returned by GetStatus.
func (h *Handler) SetStatus(s Status) {
	h.mu.Lock()
	if len(s.Zones) > 0 {
		s.Zones = append([]int(nil), s.Zones...)
	}
	h.status = s
	h.mu.Unlock()
}

const introspectXML = `<node>
  <interface name="` + InterfaceName + `">
    <method name="SetSolid">
      <arg name="color" type="s" direction="in"/>
      <arg name="brightness" type="y" direction="in"/>
      <arg name="ttl_seconds" type="d" direction="in"/>
    </method>
    <method name="SetBreathing">
      <arg name="color" type="s" direction="in"/>
      <arg name="period_seconds" type="d" direction="in"/>
      <arg name="brightness" type="y" direction="in"/>
      <arg name="ttl_seconds" type="d" direction="in"/>
    </method>
    <method name="SetPerLED">
      <arg name="colors" type="as" direction="in"/>
      <arg name="brightness" type="y" direction="in"/>
      <arg name="ttl_seconds" type="d" direction="in"/>
    </method>
    <method name="SetOff">
      <arg name="ttl_seconds" type="d" direction="in"/>
    </method>
    <method name="ClearOverride"/>
    <method name="GetStatus">
      <arg name="status" type="a{sv}" direction="out"/>
    </method>
  </interface>
` + introspect.IntrospectDataString + `</node>`

// Server owns the session D-Bus connection and exported RGB1 object.
type Server struct {
	conn    *dbus.Conn
	handler *Handler
}

// Start connects to the user's session D-Bus, exports the RGB1 interface, and claims BusName.
func Start(onChange func()) (*Server, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}

	h := NewHandler(onChange)
	if err := conn.Export(h, ObjectPath, InterfaceName); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := conn.Export(introspect.Introspectable(strings.TrimSpace(introspectXML)), ObjectPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		_ = conn.Close()
		return nil, err
	}

	reply, err := conn.RequestName(BusName, dbus.NameFlagDoNotQueue)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		_ = conn.Close()
		return nil, fmt.Errorf("D-Bus name %s already owned", BusName)
	}

	return &Server{conn: conn, handler: h}, nil
}

// Handler returns the exported D-Bus handler.
func (s *Server) Handler() *Handler {
	return s.handler
}

// Close releases BusName and closes the D-Bus connection.
func (s *Server) Close() error {
	if s == nil || s.conn == nil {
		return nil
	}
	_, _ = s.conn.ReleaseName(BusName)
	return s.conn.Close()
}
