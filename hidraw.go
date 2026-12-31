// Package hidraw enumerates and opens Linux hidraw devices in pure Go.
//
// It reads device metadata from sysfs, parses the HID report descriptor, and
// wraps /dev/hidrawN with context-aware report reads and writes. It uses only
// the standard library: no cgo, no libusb, no hidapi.
//
// Report framing follows the kernel's hidraw rules: each Read returns exactly
// one input report, and numbered reports carry their report ID as the first
// byte in both directions. Unnumbered reports carry no ID byte.
//
// On systems other than Linux, Enumerate and Open return
// errors.ErrUnsupported.
package hidraw

import (
	"errors"
)

// Info describes one hidraw node. Enumeration only reads sysfs; it never
// opens the device.
type Info struct {
	// Path is the device node, e.g. /dev/hidraw3.
	Path string
	// Name is the kernel's HID_NAME, usually "manufacturer product".
	Name string
	// Bus is the HID bus type from HID_ID (0x0003 USB, 0x0005 Bluetooth,
	// 0x0018 I2C, ...).
	Bus       uint16
	VendorID  uint16
	ProductID uint16
	// Interface is the USB interface number, or nil when the device is not a
	// USB interface or sysfs does not expose it.
	Interface *int
	// Descriptor is the parsed report descriptor; RawDescriptor the bytes.
	Descriptor    Descriptor
	RawDescriptor []byte
	// Err records a sysfs read failure for this node. Fields read before the
	// failure are still filled in.
	Err error
}

// Bus types from linux/input.h.
const (
	BusUSB       uint16 = 0x0003
	BusBluetooth uint16 = 0x0005
	BusI2C       uint16 = 0x0018
)

// Options control how an opened device behaves.
type Options struct {
	// StallIsDelivered treats EPIPE from a write as a successful write of the
	// whole report.
	//
	// When a HID interface has no interrupt OUT endpoint, hidraw sends output
	// reports as control SET_REPORT transfers. Some devices process the report
	// and then stall the status stage, so the write returns EPIPE even though
	// the device acted on it. Enable this only for devices known to behave so.
	StallIsDelivered bool
}

// ErrClosed is returned by operations on a closed Device.
var ErrClosed = errors.New("hidraw: device closed")
