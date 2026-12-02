// SPDX-License-Identifier: GPL-3.0-or-later
// Package hidpp implements Logitech HID++ 2.0/4.2 protocol transport over Linux hidraw.
package hidpp

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	LogitechVID    = "046d"
	ReportShort    = 0x10
	ReportLong     = 0x11
	ReportShortLen = 7
	ReportLongLen  = 20
	DefaultSwID    = 0x0A
)

var (
	// ErrTimeout is returned when a HID++ request receives no matching response within timeout.
	ErrTimeout = errors.New("hidpp timeout")

	// SupportedPIDs lists Logitech USB PIDs supported by this driver.
	SupportedPIDs = map[string]string{
		// Lightspeed receivers
		"c547": "Logitech Lightspeed Receiver",
		"c539": "Logitech Lightspeed Receiver",
		"c53f": "Logitech Lightspeed Receiver",
		"c541": "Logitech Lightspeed Receiver",
		"c545": "Logitech Lightspeed Receiver",
		// Wired Logitech G mice
		"c095": "Logitech G502 X Plus (Wired)",
		"c094": "Logitech G502 X Lightspeed (Wired)",
		"c099": "Logitech G502 X (Wired)",
		"c08b": "Logitech G502 Hero",
		"c08d": "Logitech G502 Lightspeed (Wired)",
		"c088": "Logitech G Pro Wireless (Wired)",
		"c09b": "Logitech G Pro X Superlight 2 (Wired)",
		"c086": "Logitech G903 Lightspeed (Wired)",
		"c091": "Logitech G903 Hero (Wired)",
		"c092": "Logitech G203 / G102 Lightsync",
	}

	// WiredPIDs lists wired Logitech G USB PIDs (which use device index 0xFF).
	WiredPIDs = map[string]bool{
		"c095": true,
		"c094": true,
		"c099": true,
		"c08b": true,
		"c08d": true,
		"c088": true,
		"c09b": true,
		"c086": true,
		"c091": true,
		"c092": true,
	}

	// KnownFeatures maps standard HID++ 2.0 feature IDs to names.
	KnownFeatures = map[uint16]string{
		0x0000: "IRoot",
		0x0001: "IFeatureSet",
		0x0003: "DeviceFwVersion",
		0x0005: "DeviceName",
		0x0007: "DeviceFriendlyName",
		0x0020: "ConfigChange",
		0x0021: "UniqueIdentifier",
		0x1000: "BatteryStatus",
		0x1004: "UnifiedBattery",
		0x1802: "DeviceReset",
		0x1805: "OobState",
		0x1806: "ConfigurableDeviceProperties",
		0x1807: "ConfigurableProperties",
		0x1814: "ChangeHost",
		0x1830: "PowerModes",
		0x1B04: "ReprogControlsV4",
		0x1D4B: "WirelessDeviceStatus",
		0x2110: "SmartShift",
		0x2111: "SmartShiftV2",
		0x2121: "HiResWheel",
		0x2201: "AdjustableDpi",
		0x2202: "ExtendedAdjustableDpi",
		0x2250: "AnalysisMode",
		0x8020: "RootFeature8020",
		0x8040: "BrightnessControl",
		0x8060: "ReportRate",
		0x8061: "ExtendedReportRate",
		0x8070: "ColorLedEffects",
		0x8071: "RgbEffects",
		0x8081: "PerKeyLightingV2",
		0x8090: "ModeStatus",
		0x8100: "OnboardProfiles",
		0x8110: "MouseButtonSpy",
		0x8120: "LatencyMonitoring",
		0x8123: "ForceSensingButton",
	}

	// ErrorCodes maps HID++ 2.0 error codes to names.
	ErrorCodes = map[byte]string{
		0x00: "NoError",
		0x01: "Unknown",
		0x02: "InvalidArgument",
		0x03: "OutOfRange",
		0x04: "HardwareError",
		0x05: "LogitechInternal",
		0x06: "InvalidFeatureIndex",
		0x07: "InvalidFunctionId",
		0x08: "Busy",
		0x09: "Unsupported",
		0x0A: "UnknownDevice",
	}

	// UnifiedBatteryStates maps 0x1004 charging status codes to labels.
	UnifiedBatteryStates = map[byte]string{
		0: "discharging",
		1: "recharging",
		2: "almost_full",
		3: "full",
		4: "slow_recharge",
		5: "invalid_battery",
		6: "thermal_error",
	}
)

// HidppError represents a HID++ 2.0 error frame (feature index 0xFF).
type HidppError struct {
	Code byte
	Name string
}

func (e *HidppError) Error() string {
	name := e.Name
	if name == "" {
		name = ErrorCodes[e.Code]
		if name == "" {
			name = fmt.Sprintf("Error(0x%02X)", e.Code)
		}
	}
	return fmt.Sprintf("HID++ 2.0 error 0x%02X (%s)", e.Code, name)
}

// HidrawInfo describes a discovered Logitech hidraw device node.
type HidrawInfo struct {
	Path              string `json:"path"`
	VID               string `json:"vid"`
	PID               string `json:"pid"`
	Name              string `json:"name"`
	InterfaceNumber   string `json:"interface_number"`
	InterfaceProtocol string `json:"interface_protocol"`
	Readable          bool   `json:"readable"`
	Writable          bool   `json:"writable"`
	IsHidppInterface  bool   `json:"is_hidpp_interface"`
}

// FeatureInfo describes an entry in a device's HID++ 2.0 feature table.
type FeatureInfo struct {
	Index       byte   `json:"index"`
	FeatureID   uint16 `json:"feature_id"`
	Name        string `json:"name"`
	FeatureType byte   `json:"type"`
	Version     byte   `json:"version"`
}

// FirmwareEntity describes a firmware image reported by 0x0003.
type FirmwareEntity struct {
	Entity  int    `json:"entity"`
	Type    byte   `json:"type"`
	Prefix  string `json:"prefix"`
	Version string `json:"version"`
	Active  bool   `json:"active"`
	Raw     string `json:"raw"`
}

// BatteryInfo describes battery state reported by 0x1004.
type BatteryInfo struct {
	Level              int    `json:"level"`
	NextLevel          int    `json:"next_level"`
	ChargingStatusCode byte   `json:"charging_status_code"`
	ChargingState      string `json:"charging_state"`
	Raw                string `json:"raw"`
}

// DPIInfo describes DPI state reported by 0x2201.
type DPIInfo struct {
	SensorCount int    `json:"sensor_count"`
	Sensor      int    `json:"sensor"`
	CurrentDPI  int    `json:"current_dpi"`
	DefaultDPI  int    `json:"default_dpi"`
	DPIListRaw  string `json:"dpi_list_raw"`
	CurrentRaw  string `json:"current_raw"`
}

// OnboardInfo describes onboard profile state reported by 0x8100.
type OnboardInfo struct {
	DescriptionRaw string `json:"description_raw"`
	ModeRaw        string `json:"mode_raw"`
	CurrentMode    int    `json:"current_mode"`
	CurrentProfile int    `json:"current_profile"`
	ProfileRaw     string `json:"profile_raw"`
}

func readSysfsText(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func parseUevent(text string) (vid, pid, name string) {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "HID_ID=") {
			val := strings.TrimPrefix(line, "HID_ID=")
			parts := strings.Split(val, ":")
			if len(parts) == 3 {
				if len(parts[1]) >= 4 {
					vid = strings.ToLower(parts[1][len(parts[1])-4:])
				}
				if len(parts[2]) >= 4 {
					pid = strings.ToLower(parts[2][len(parts[2])-4:])
				}
			}
		} else if strings.HasPrefix(line, "HID_NAME=") {
			name = strings.TrimSpace(strings.TrimPrefix(line, "HID_NAME="))
		}
	}
	return vid, pid, name
}

// DiscoverDevices scans sysfsRoot (default /sys/class/hidraw) for supported Logitech hidraw nodes.
func DiscoverDevices(sysfsRoot, devRoot string) ([]HidrawInfo, error) {
	if sysfsRoot == "" {
		sysfsRoot = "/sys/class/hidraw"
	}
	if devRoot == "" {
		devRoot = "/dev"
	}
	entries, err := os.ReadDir(sysfsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var devices []HidrawInfo
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "hidraw") {
			continue
		}
		ueventPath := filepath.Join(sysfsRoot, name, "device", "uevent")
		ueventText := readSysfsText(ueventPath)
		if ueventText == "" {
			continue
		}
		vid, pid, hidName := parseUevent(ueventText)
		if vid != LogitechVID {
			continue
		}
		fallbackName, ok := SupportedPIDs[pid]
		if !ok {
			continue
		}
		if hidName == "" {
			hidName = fallbackName
		}

		devicePath := filepath.Join(sysfsRoot, name, "device")
		if resolved, err := filepath.EvalSymlinks(devicePath); err == nil {
			devicePath = resolved
		}
		ifaceDir := filepath.Dir(devicePath)
		ifaceNum := readSysfsText(filepath.Join(ifaceDir, "bInterfaceNumber"))
		ifaceProto := readSysfsText(filepath.Join(ifaceDir, "bInterfaceProtocol"))
		isHidpp := ifaceNum == "02" && ifaceProto == "00"

		devPath := filepath.Join(devRoot, name)
		readable := syscall.Access(devPath, 0x4) == nil
		writable := syscall.Access(devPath, 0x2) == nil

		devices = append(devices, HidrawInfo{
			Path:              devPath,
			VID:               vid,
			PID:               pid,
			Name:              hidName,
			InterfaceNumber:   ifaceNum,
			InterfaceProtocol: ifaceProto,
			Readable:          readable,
			Writable:          writable,
			IsHidppInterface:  isHidpp,
		})
	}

	sort.Slice(devices, func(i, j int) bool {
		if devices[i].IsHidppInterface != devices[j].IsHidppInterface {
			return devices[i].IsHidppInterface
		}
		return devices[i].Path < devices[j].Path
	})
	return devices, nil
}

// EncodeRequest encodes a HID++ 2.0 short (0x10, 7B) or long (0x11, 20B) request.
func EncodeRequest(devIdx, featIdx, funcID byte, params []byte, swID byte) []byte {
	funcSW := ((funcID & 0x0F) << 4) | (swID & 0x0F)
	if len(params) <= 3 {
		pkt := make([]byte, ReportShortLen)
		pkt[0] = ReportShort
		pkt[1] = devIdx
		pkt[2] = featIdx
		pkt[3] = funcSW
		copy(pkt[4:], params)
		return pkt
	}
	pkt := make([]byte, ReportLongLen)
	pkt[0] = ReportLong
	pkt[1] = devIdx
	pkt[2] = featIdx
	pkt[3] = funcSW
	n := len(params)
	if n > 16 {
		n = 16
	}
	copy(pkt[4:], params[:n])
	return pkt
}

// DecodeResponse decodes a HID++ 2.0 packet into header fields and payload slice.
func DecodeResponse(raw []byte) (reportID, devIdx, featIdx, funcID, swID byte, payload []byte, err error) {
	if len(raw) < 4 {
		return 0, 0, 0, 0, 0, nil, fmt.Errorf("hidpp packet too short: %d bytes", len(raw))
	}
	reportID = raw[0]
	devIdx = raw[1]
	featIdx = raw[2]
	funcSW := raw[3]
	funcID = (funcSW >> 4) & 0x0F
	swID = funcSW & 0x0F
	payload = raw[4:]
	return reportID, devIdx, featIdx, funcID, swID, payload, nil
}

// EventHandler receives spontaneous HID++ notifications (swID == 0).
type EventHandler func(devIdx, featIdx, funcID byte, payload []byte)

// Device manages synchronous HID++ 2.0 requests and event polling over a hidraw fd.
type Device struct {
	Path    string
	fd      int
	ownsFD  bool
	SwID    byte
	OnEvent EventHandler
	rxBuf   [64]byte
	txBuf   [20]byte
}

// Open opens a hidraw device node in non-blocking read/write mode.
func Open(path string, swID byte, onEvent EventHandler) (*Device, error) {
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return &Device{
		Path:    path,
		fd:      fd,
		ownsFD:  true,
		SwID:    swID & 0x0F,
		OnEvent: onEvent,
	}, nil
}

// NewFromFD wraps an existing non-blocking file descriptor (used in tests).
func NewFromFD(fd int, swID byte, onEvent EventHandler) *Device {
	return &Device{
		fd:      fd,
		ownsFD:  false,
		SwID:    swID & 0x0F,
		OnEvent: onEvent,
	}
}

// FD returns the underlying file descriptor.
func (d *Device) FD() int {
	return d.fd
}

// Close closes the underlying fd if owned by Device.
func (d *Device) Close() error {
	if d.ownsFD && d.fd >= 0 {
		fd := d.fd
		d.fd = -1
		return syscall.Close(fd)
	}
	return nil
}

func waitReadable(fd int, timeout time.Duration) (bool, error) {
	if fd < 0 || fd >= 1024 {
		return false, fmt.Errorf("fd %d out of select range", fd)
	}
	if timeout < 0 {
		timeout = 0
	}
	var rfds syscall.FdSet
	rfds.Bits[fd/64] |= 1 << (uint(fd) % 64)
	tv := syscall.NsecToTimeval(timeout.Nanoseconds())
	n, err := syscall.Select(fd+1, &rfds, nil, nil, &tv)
	if err != nil {
		if errors.Is(err, syscall.EINTR) {
			return false, nil
		}
		return false, err
	}
	return n > 0, nil
}

func (d *Device) dispatchIfEvent(raw []byte) {
	if len(raw) < 4 || d.OnEvent == nil {
		return
	}
	_, respDev, respFeat, respFunc, respSw, payload, err := DecodeResponse(raw)
	if err == nil && respSw == 0 && respFeat != 0xFF {
		d.OnEvent(respDev, respFeat, respFunc, payload)
	}
}

func encodeInto(buf *[20]byte, devIdx, featIdx, funcID byte, params []byte, swID byte) []byte {
	funcSW := ((funcID & 0x0F) << 4) | (swID & 0x0F)
	buf[1] = devIdx
	buf[2] = featIdx
	buf[3] = funcSW
	if len(params) <= 3 {
		buf[0] = ReportShort
		buf[4], buf[5], buf[6] = 0, 0, 0
		copy(buf[4:7], params)
		return buf[:ReportShortLen]
	}
	buf[0] = ReportLong
	for i := 4; i < 20; i++ {
		buf[i] = 0
	}
	n := len(params)
	if n > 16 {
		n = 16
	}
	copy(buf[4:20], params[:n])
	return buf[:ReportLongLen]
}

func (d *Device) drainPending() {
	for {
		ready, err := waitReadable(d.fd, 0)
		if err != nil || !ready {
			return
		}
		n, err := syscall.Read(d.fd, d.rxBuf[:])
		if err != nil || n <= 0 {
			return
		}
		d.dispatchIfEvent(d.rxBuf[:n])
	}
}

// PollEvents waits up to timeout for spontaneous HID++ notifications and dispatches them.
func (d *Device) PollEvents(timeout time.Duration) error {
	ready, err := waitReadable(d.fd, timeout)
	if err != nil || !ready {
		return err
	}
	for {
		n, err := syscall.Read(d.fd, d.rxBuf[:])
		if err != nil {
			if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EWOULDBLOCK) {
				return nil
			}
			return err
		}
		if n <= 0 {
			return nil
		}
		d.dispatchIfEvent(d.rxBuf[:n])
		more, err := waitReadable(d.fd, 0)
		if err != nil || !more {
			return err
		}
	}
}

// Request sends a HID++ 2.0 request and waits for the matching reply, retrying timeouts.
func (d *Device) Request(devIdx, featIdx, funcID byte, params []byte, timeout time.Duration, retries int) ([]byte, error) {
	if timeout <= 0 {
		timeout = time.Second
	}
	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		payload, err := d.requestOnce(devIdx, featIdx, funcID, params, timeout)
		if err == nil {
			return payload, nil
		}
		var herr *HidppError
		if errors.As(err, &herr) || !errors.Is(err, ErrTimeout) {
			return nil, err
		}
		lastErr = err
	}
	return nil, lastErr
}

func (d *Device) requestOnce(devIdx, featIdx, funcID byte, params []byte, timeout time.Duration) ([]byte, error) {
	d.drainPending()
	pkt := encodeInto(&d.txBuf, devIdx, featIdx, funcID, params, d.SwID)
	if _, err := syscall.Write(d.fd, pkt); err != nil {
		return nil, err
	}

	expectedFuncSW := ((funcID & 0x0F) << 4) | d.SwID
	deadline := time.Now().Add(timeout)

	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			return nil, fmt.Errorf("%w: dev=0x%02X feat=0x%02X func=0x%X", ErrTimeout, devIdx, featIdx, funcID)
		}
		ready, err := waitReadable(d.fd, rem)
		if err != nil {
			return nil, err
		}
		if !ready {
			return nil, fmt.Errorf("%w: dev=0x%02X feat=0x%02X func=0x%X", ErrTimeout, devIdx, featIdx, funcID)
		}
		n, err := syscall.Read(d.fd, d.rxBuf[:])
		if err != nil {
			if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EWOULDBLOCK) {
				continue
			}
			return nil, err
		}
		if n < 4 {
			continue
		}
		raw := d.rxBuf[:n]

		// HID++ 2.0 error frame: raw[2] == 0xFF, raw[3] == featIdx, raw[4] == expectedFuncSW, raw[5] == errorCode
		if len(raw) >= 6 && raw[1] == devIdx && raw[2] == 0xFF && raw[3] == featIdx && raw[4] == expectedFuncSW {
			return nil, &HidppError{Code: raw[5], Name: ErrorCodes[raw[5]]}
		}

		_, respDev, respFeat, respFunc, respSw, payload, err := DecodeResponse(raw)
		if err != nil {
			continue
		}
		if respDev == devIdx && respFeat == featIdx && respFunc == (funcID&0x0F) && respSw == d.SwID {
			out := make([]byte, len(payload))
			copy(out, payload)
			return out, nil
		}
		if respSw == 0 && respFeat != 0xFF && d.OnEvent != nil {
			d.OnEvent(respDev, respFeat, respFunc, payload)
		}
	}
}

// Ping queries IRoot (0x0000) fn 1 and returns (major, minor) HID++ version.
func (d *Device) Ping(devIdx byte) (major, minor byte, err error) {
	payload, err := d.Request(devIdx, 0x00, 0x01, []byte{0x00, 0x00, 0xAA}, time.Second, 1)
	if err != nil {
		return 0, 0, err
	}
	if len(payload) < 2 {
		return 0, 0, fmt.Errorf("hidpp ping: short response (%d bytes)", len(payload))
	}
	return payload[0], payload[1], nil
}

// GetFeature queries IRoot (0x0000) fn 0 for a feature's index, type, and version.
func (d *Device) GetFeature(devIdx byte, featureID uint16) (*FeatureInfo, error) {
	var params [2]byte
	binary.BigEndian.PutUint16(params[:], featureID)
	payload, err := d.Request(devIdx, 0x00, 0x00, params[:], time.Second, 1)
	if err != nil {
		return nil, err
	}
	if len(payload) < 1 {
		return nil, fmt.Errorf("hidpp getFeature: empty response")
	}
	idx := payload[0]
	if idx == 0 {
		return nil, nil
	}
	var ftype, ver byte
	if len(payload) > 1 {
		ftype = payload[1]
	}
	if len(payload) > 2 {
		ver = payload[2]
	}
	name := KnownFeatures[featureID]
	if name == "" {
		name = fmt.Sprintf("Unknown(0x%04X)", featureID)
	}
	return &FeatureInfo{
		Index:       idx,
		FeatureID:   featureID,
		Name:        name,
		FeatureType: ftype,
		Version:     ver,
	}, nil
}

// EnumerateFeatures enumerates all features via IFeatureSet (0x0001).
func (d *Device) EnumerateFeatures(devIdx byte) ([]FeatureInfo, error) {
	fset, err := d.GetFeature(devIdx, 0x0001)
	if err != nil || fset == nil {
		return nil, err
	}
	countResp, err := d.Request(devIdx, fset.Index, 0x00, nil, time.Second, 1)
	if err != nil {
		return nil, err
	}
	if len(countResp) < 1 {
		return nil, fmt.Errorf("hidpp feature count: empty response")
	}
	count := int(countResp[0])
	features := make([]FeatureInfo, 0, count)
	for idx := 1; idx <= count; idx++ {
		resp, err := d.Request(devIdx, fset.Index, 0x01, []byte{byte(idx)}, time.Second, 1)
		if err != nil {
			var herr *HidppError
			if errors.As(err, &herr) {
				continue
			}
			return nil, err
		}
		if len(resp) < 3 {
			continue
		}
		featID := binary.BigEndian.Uint16(resp[:2])
		if featID == 0 {
			continue
		}
		var ver byte
		if len(resp) > 3 {
			ver = resp[3]
		}
		name := KnownFeatures[featID]
		if name == "" {
			name = fmt.Sprintf("Unknown(0x%04X)", featID)
		}
		features = append(features, FeatureInfo{
			Index:       byte(idx),
			FeatureID:   featID,
			Name:        name,
			FeatureType: resp[2],
			Version:     ver,
		})
	}
	return features, nil
}

// GetDeviceName reads the device marketing name via DeviceName (0x0005).
func (d *Device) GetDeviceName(devIdx, featIdx byte) (string, error) {
	lenResp, err := d.Request(devIdx, featIdx, 0x00, nil, time.Second, 1)
	if err != nil {
		return "", err
	}
	if len(lenResp) < 1 {
		return "", fmt.Errorf("hidpp deviceName length: empty response")
	}
	totalLen := int(lenResp[0])
	if totalLen == 0 {
		return "", nil
	}
	chunks := make([]byte, 0, totalLen)
	for offset := 0; offset < totalLen; {
		resp, err := d.Request(devIdx, featIdx, 0x01, []byte{byte(offset)}, time.Second, 1)
		if err != nil {
			return "", err
		}
		if len(resp) == 0 {
			break
		}
		needed := totalLen - offset
		if needed > len(resp) {
			needed = len(resp)
		}
		chunks = append(chunks, resp[:needed]...)
		offset += needed
	}
	return strings.TrimRight(string(chunks), "\x00"), nil
}

// GetFirmwareInfo reads firmware entities via DeviceFwVersion (0x0003).
func (d *Device) GetFirmwareInfo(devIdx, featIdx byte) ([]FirmwareEntity, error) {
	countResp, err := d.Request(devIdx, featIdx, 0x00, nil, time.Second, 1)
	if err != nil {
		return nil, err
	}
	if len(countResp) < 1 {
		return nil, fmt.Errorf("hidpp fw count: empty response")
	}
	count := int(countResp[0])
	entities := make([]FirmwareEntity, 0, count)
	for i := 0; i < count; i++ {
		resp, err := d.Request(devIdx, featIdx, 0x01, []byte{byte(i)}, time.Second, 1)
		if err != nil {
			return nil, err
		}
		if len(resp) < 4 {
			return nil, fmt.Errorf("hidpp fw entity %d: short response (%d bytes)", i, len(resp))
		}
		fwType := resp[0] & 0x0F
		prefix := strings.TrimRight(string(resp[1:4]), "\x00")
		var vMaj, vMin byte
		var build uint16
		var active bool
		if len(resp) > 4 {
			vMaj = resp[4]
		}
		if len(resp) > 5 {
			vMin = resp[5]
		}
		if len(resp) >= 8 {
			build = binary.BigEndian.Uint16(resp[6:8])
		}
		if len(resp) > 8 {
			active = (resp[8] & 0x01) != 0
		}
		entities = append(entities, FirmwareEntity{
			Entity:  i,
			Type:    fwType,
			Prefix:  prefix,
			Version: fmt.Sprintf("%02X.%02X.%04X", vMaj, vMin, build),
			Active:  active,
			Raw:     hex.EncodeToString(resp),
		})
	}
	return entities, nil
}

// WirelessPID extracts the 16-bit wireless PID from the active 0x0003 firmware entity.
func WirelessPID(entities []FirmwareEntity) uint16 {
	for _, e := range entities {
		if !e.Active {
			continue
		}
		raw, err := hex.DecodeString(e.Raw)
		if err == nil && len(raw) >= 11 {
			return binary.BigEndian.Uint16(raw[9:11])
		}
	}
	return 0
}

// GetBattery reads battery level and charging state via UnifiedBattery (0x1004).
func (d *Device) GetBattery(devIdx, featIdx byte) (BatteryInfo, error) {
	resp, err := d.Request(devIdx, featIdx, 0x01, nil, time.Second, 1)
	if err != nil {
		return BatteryInfo{}, err
	}
	if len(resp) < 1 {
		return BatteryInfo{}, fmt.Errorf("hidpp battery: empty response")
	}
	level := int(resp[0])
	var nextLevel int
	var code byte
	if len(resp) > 1 {
		nextLevel = int(resp[1])
	}
	if len(resp) > 2 {
		code = resp[2]
	}
	state := UnifiedBatteryStates[code]
	if state == "" {
		state = fmt.Sprintf("unknown(%d)", code)
	}
	return BatteryInfo{
		Level:              level,
		NextLevel:          nextLevel,
		ChargingStatusCode: code,
		ChargingState:      state,
		Raw:                hex.EncodeToString(resp),
	}, nil
}

// GetDPI reads DPI settings via AdjustableDpi (0x2201).
func (d *Device) GetDPI(devIdx, featIdx, sensor byte) (DPIInfo, error) {
	scResp, err := d.Request(devIdx, featIdx, 0x00, nil, time.Second, 1)
	if err != nil {
		return DPIInfo{}, err
	}
	if len(scResp) < 1 {
		return DPIInfo{}, fmt.Errorf("hidpp dpi sensor count: empty response")
	}
	listResp, err := d.Request(devIdx, featIdx, 0x01, []byte{sensor}, time.Second, 1)
	if err != nil {
		return DPIInfo{}, err
	}
	curResp, err := d.Request(devIdx, featIdx, 0x02, []byte{sensor}, time.Second, 1)
	if err != nil {
		return DPIInfo{}, err
	}
	var curDPI, defDPI int
	if len(curResp) >= 3 {
		curDPI = int(binary.BigEndian.Uint16(curResp[1:3]))
	}
	if len(curResp) >= 5 {
		defDPI = int(binary.BigEndian.Uint16(curResp[3:5]))
	}
	return DPIInfo{
		SensorCount: int(scResp[0]),
		Sensor:      int(sensor),
		CurrentDPI:  curDPI,
		DefaultDPI:  defDPI,
		DPIListRaw:  hex.EncodeToString(listResp),
		CurrentRaw:  hex.EncodeToString(curResp),
	}, nil
}

// SetDPI sets the active DPI via AdjustableDpi (0x2201).
func (d *Device) SetDPI(devIdx, featIdx byte, dpi int, sensor byte) error {
	if dpi < 100 || dpi > 25600 {
		return fmt.Errorf("DPI out of range (100..25600): %d", dpi)
	}
	var params [3]byte
	params[0] = sensor
	binary.BigEndian.PutUint16(params[1:], uint16(dpi))
	_, err := d.Request(devIdx, featIdx, 0x03, params[:], time.Second, 1)
	return err
}

// GetOnboardInfo reads OnboardProfiles (0x8100) metadata, mode, and active profile.
func (d *Device) GetOnboardInfo(devIdx, featIdx byte) (OnboardInfo, error) {
	descResp, err := d.Request(devIdx, featIdx, 0x00, nil, time.Second, 1)
	if err != nil {
		return OnboardInfo{}, err
	}
	modeResp, err := d.Request(devIdx, featIdx, 0x02, nil, time.Second, 1)
	if err != nil {
		return OnboardInfo{}, err
	}
	profResp, err := d.Request(devIdx, featIdx, 0x04, nil, time.Second, 1)
	if err != nil {
		return OnboardInfo{}, err
	}
	var mode, profile int
	if len(modeResp) > 0 {
		mode = int(modeResp[0])
	}
	if len(profResp) >= 2 {
		profile = int(binary.BigEndian.Uint16(profResp[:2]))
	}
	return OnboardInfo{
		DescriptionRaw: hex.EncodeToString(descResp),
		ModeRaw:        hex.EncodeToString(modeResp),
		CurrentMode:    mode,
		CurrentProfile: profile,
		ProfileRaw:     hex.EncodeToString(profResp),
	}, nil
}

// SetSwControl toggles software RGB control via RgbEffects (0x8071) fn 5.
func (d *Device) SetSwControl(devIdx, featIdx byte, enabled bool) error {
	var flag byte
	if enabled {
		flag = 0x01
	}
	_, err := d.Request(devIdx, featIdx, 0x05, []byte{flag, 0x03, 0x05}, time.Second, 1)
	return err
}

// StartButtonSpy enables MouseButtonSpy (0x8110) fn 1 notifications.
func (d *Device) StartButtonSpy(devIdx, featIdx byte) error {
	_, err := d.Request(devIdx, featIdx, 0x01, nil, time.Second, 1)
	return err
}

// StopButtonSpy disables MouseButtonSpy (0x8110) fn 2 notifications.
func (d *Device) StopButtonSpy(devIdx, featIdx byte) error {
	_, err := d.Request(devIdx, featIdx, 0x02, nil, time.Second, 1)
	return err
}
