//go:build linux

package hidraw

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	defaultClassDir = "/sys/class/hidraw"
	defaultDevDir   = "/dev"
	// maxReportSize bounds one read. The kernel's HID_MAX_BUFFER_SIZE is
	// 16 KiB on current kernels.
	maxReportSize = 16 << 10
)

// Enumerate returns every hidraw node in path order, with metadata read from
// sysfs. A node whose sysfs entries cannot be read is still listed, with Err
// set.
func Enumerate() ([]Info, error) {
	return enumerate(defaultClassDir, defaultDevDir)
}

func enumerate(classDir, devDir string) ([]Info, error) {
	entries, err := os.ReadDir(classDir)
	if err != nil {
		return nil, fmt.Errorf("hidraw: list %s: %w", classDir, err)
	}
	infos := make([]Info, 0, len(entries))
	for _, entry := range entries {
		infos = append(infos, readInfo(classDir, devDir, entry.Name()))
	}
	sort.Slice(infos, func(i, j int) bool { return nodeLess(infos[i].Path, infos[j].Path) })
	return infos, nil
}

// nodeLess orders hidraw2 before hidraw10.
func nodeLess(a, b string) bool {
	na, ea := strconv.Atoi(strings.TrimPrefix(filepath.Base(a), "hidraw"))
	nb, eb := strconv.Atoi(strings.TrimPrefix(filepath.Base(b), "hidraw"))
	if ea == nil && eb == nil {
		return na < nb
	}
	return a < b
}

func readInfo(classDir, devDir, name string) Info {
	info := Info{Path: filepath.Join(devDir, name)}
	deviceDir := filepath.Join(classDir, name, "device")
	uevent, err := os.ReadFile(filepath.Join(deviceDir, "uevent"))
	if err != nil {
		info.Err = err
		return info
	}
	for _, line := range strings.Split(string(uevent), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "HID_NAME":
			info.Name = value
		case "HID_ID": // bus:vendor:product, each hex
			parts := strings.Split(value, ":")
			if len(parts) != 3 {
				continue
			}
			bus, err1 := strconv.ParseUint(parts[0], 16, 32)
			vendor, err2 := strconv.ParseUint(parts[1], 16, 32)
			product, err3 := strconv.ParseUint(parts[2], 16, 32)
			if err1 == nil && err2 == nil && err3 == nil {
				info.Bus, info.VendorID, info.ProductID = uint16(bus), uint16(vendor), uint16(product)
			}
		}
	}
	info.Interface = usbInterfaceNumber(deviceDir)
	raw, err := os.ReadFile(filepath.Join(deviceDir, "report_descriptor"))
	if err != nil {
		info.Err = err
		return info
	}
	info.RawDescriptor = raw
	info.Descriptor = ParseDescriptor(raw)
	return info
}

// usbInterfaceNumber reads bInterfaceNumber from the USB interface that owns
// the HID device: the parent of the resolved sysfs device directory.
func usbInterfaceNumber(deviceDir string) *int {
	resolved, err := filepath.EvalSymlinks(deviceDir)
	if err != nil {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(resolved), "bInterfaceNumber"))
	if err != nil {
		return nil
	}
	value, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 16, 8)
	if err != nil {
		return nil
	}
	number := int(value)
	return &number
}

// Device is an opened hidraw node. Reads and writes may run concurrently;
// concurrent reads (or writes) are serialized.
type Device struct {
	file    *os.File
	options Options
	readMu  sync.Mutex
	writeMu sync.Mutex
	buffer  []byte
}

// Open opens a hidraw node for reading and writing.
func Open(path string, options Options) (*Device, error) {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("hidraw: %w", err)
	}
	return newDevice(file, options), nil
}

func newDevice(file *os.File, options Options) *Device {
	return &Device{file: file, options: options}
}

// ReadReport blocks until one input report arrives, ctx ends, or the device
// fails, and returns a newly allocated copy of the report.
func (d *Device) ReadReport(ctx context.Context) ([]byte, error) {
	d.readMu.Lock()
	defer d.readMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// hidraw supports poll, so the runtime poller honors deadlines; use one
	// to make a blocked read return when ctx ends.
	stop := context.AfterFunc(ctx, func() { _ = d.file.SetReadDeadline(time.Unix(1, 0)) })
	defer func() {
		stop()
		_ = d.file.SetReadDeadline(time.Time{})
	}()
	if d.buffer == nil {
		d.buffer = make([]byte, maxReportSize)
	}
	n, err := d.file.Read(d.buffer)
	if err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, os.ErrClosed) {
			return nil, ErrClosed
		}
		return nil, fmt.Errorf("hidraw: read: %w", err)
	}
	return append([]byte(nil), d.buffer[:n]...), nil
}

// WriteReport writes one output report, including its report ID byte when
// the report is numbered. If ctx ends during a blocked write, the device may
// or may not have received the report.
func (d *Device) WriteReport(ctx context.Context, report []byte) (int, error) {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	stop := context.AfterFunc(ctx, func() { _ = d.file.SetWriteDeadline(time.Unix(1, 0)) })
	defer func() {
		stop()
		_ = d.file.SetWriteDeadline(time.Time{})
	}()
	n, err := d.file.Write(report)
	switch {
	case err == nil:
		return n, nil
	case d.options.StallIsDelivered && errors.Is(err, syscall.EPIPE):
		return len(report), nil
	case errors.Is(err, os.ErrDeadlineExceeded) && ctx.Err() != nil:
		return n, ctx.Err()
	case errors.Is(err, os.ErrClosed):
		return n, ErrClosed
	}
	return n, fmt.Errorf("hidraw: write: %w", err)
}

// Close releases the device. Blocked reads and writes return ErrClosed.
func (d *Device) Close() error {
	if err := d.file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return fmt.Errorf("hidraw: close: %w", err)
	}
	return nil
}
