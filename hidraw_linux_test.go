//go:build linux

package hidraw

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// quadCortexDescriptor declares Generic Desktop usage 0x0000 with a 128-byte
// input report 0x01 and a 128-byte output report 0x02.
var quadCortexDescriptor = []byte{
	0x05, 0x01, 0x09, 0x00, 0xA1, 0x01,
	0x85, 0x01, 0x75, 0x08, 0x95, 0x80, 0x09, 0x00, 0x81, 0x02,
	0x85, 0x02, 0x75, 0x08, 0x95, 0x80, 0x09, 0x00, 0x91, 0x02,
	0xC0,
}

// fakeSysfs builds a /sys/class/hidraw-like tree: class/<name>/device is a
// symlink into devices/<usb-interface>/<hid-device>, and the interface
// directory holds bInterfaceNumber.
func fakeSysfs(t *testing.T, nodes map[string]fakeNode) (classDir string) {
	t.Helper()
	root := t.TempDir()
	classDir = filepath.Join(root, "class", "hidraw")
	for name, node := range nodes {
		parent := filepath.Join(root, "devices", name+"-parent")
		hidDir := filepath.Join(parent, "hid")
		mustMkdir(t, hidDir)
		if node.iface != "" {
			mustWrite(t, filepath.Join(parent, "bInterfaceNumber"), node.iface+"\n")
		}
		mustWrite(t, filepath.Join(hidDir, "uevent"), node.uevent)
		if node.descriptor != nil {
			mustWrite(t, filepath.Join(hidDir, "report_descriptor"), string(node.descriptor))
		}
		mustMkdir(t, filepath.Join(classDir, name))
		if err := os.Symlink(hidDir, filepath.Join(classDir, name, "device")); err != nil {
			t.Fatal(err)
		}
	}
	return classDir
}

type fakeNode struct {
	uevent     string
	iface      string
	descriptor []byte
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEnumerateReadsSysfs(t *testing.T) {
	classDir := fakeSysfs(t, map[string]fakeNode{
		"hidraw10": {
			uevent:     "DRIVER=hid-generic\nHID_ID=0003:0000152A:0000880A\nHID_NAME=Neural DSP Quad Cortex\nHID_UNIQ=x\n",
			iface:      "05",
			descriptor: quadCortexDescriptor,
		},
		"hidraw2": {
			uevent:     "HID_ID=0018:000006CB:0000CFA9\nHID_NAME=SYNA802F:00 06CB:CFA9\n",
			descriptor: []byte{0x05, 0x01, 0x09, 0x02, 0xA1, 0x01, 0xC0},
		},
		"hidraw3": {uevent: "HID_ID=0003:00001234:00005678\n"}, // descriptor missing
	})
	infos, err := enumerate(classDir, "/dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 3 || infos[0].Path != "/dev/hidraw2" || infos[1].Path != "/dev/hidraw3" || infos[2].Path != "/dev/hidraw10" {
		t.Fatalf("order = %v", []string{infos[0].Path, infos[1].Path, infos[2].Path})
	}

	qc := infos[2]
	if qc.Bus != BusUSB || qc.VendorID != 0x152a || qc.ProductID != 0x880a || qc.Name != "Neural DSP Quad Cortex" || qc.Err != nil {
		t.Fatalf("qc info = %+v", qc)
	}
	if qc.Interface == nil || *qc.Interface != 5 {
		t.Fatalf("qc interface = %v, want 5", qc.Interface)
	}
	if !qc.Descriptor.HasUsage || qc.Descriptor.UsagePage != 0x0001 || qc.Descriptor.Usage != 0x0000 {
		t.Fatalf("qc usage = %+v", qc.Descriptor)
	}
	if out, ok := qc.Descriptor.Report(Output, 2); !ok || out.Bytes() != 129 {
		t.Fatalf("qc output report = %+v %v", out, ok)
	}

	touchpad := infos[0]
	if touchpad.Bus != BusI2C || touchpad.Interface != nil || touchpad.Descriptor.Usage != 0x0002 {
		t.Fatalf("touchpad info = %+v", touchpad)
	}
	if infos[1].Err == nil || infos[1].VendorID != 0x1234 {
		t.Fatalf("missing descriptor should keep uevent fields and set Err: %+v", infos[1])
	}
}

func TestEnumerateMissingClassDir(t *testing.T) {
	if _, err := enumerate(filepath.Join(t.TempDir(), "none"), "/dev"); err == nil {
		t.Fatal("want error for missing class directory")
	}
}

// writeDevice returns a Device whose writes land in a pipe, and the pipe's
// read end standing in for the USB device.
func writeDevice(t *testing.T, options Options) (device *Device, peer *os.File) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})
	return newDevice(writer, options), reader
}

func TestWriteStallIsDelivered(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options Options
		wantErr bool
	}{
		{"opt-in", Options{StallIsDelivered: true}, false},
		{"default", Options{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			device, peer := writeDevice(t, tc.options)
			_ = peer.Close() // writes now fail with EPIPE, like a stalled SET_REPORT
			report := make([]byte, 129)
			report[0] = 0x02
			n, err := device.WriteReport(context.Background(), report)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("WriteReport = %d, nil; want EPIPE error", n)
				}
				return
			}
			if err != nil || n != len(report) {
				t.Fatalf("WriteReport = %d, %v; want %d, nil", n, err, len(report))
			}
		})
	}
}

func TestWriteDelivers(t *testing.T) {
	device, peer := writeDevice(t, Options{})
	report := []byte{0x02, 0x03, 0xc0, 0x08, 0x01, 0x00}
	if n, err := device.WriteReport(context.Background(), report); err != nil || n != len(report) {
		t.Fatalf("WriteReport = %d, %v", n, err)
	}
	got := make([]byte, 16)
	n, _ := peer.Read(got)
	if string(got[:n]) != string(report) {
		t.Fatalf("peer got % x", got[:n])
	}
}

func readDevice(t *testing.T) (*Device, *os.File) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	return newDevice(reader, Options{}), writer
}

func TestReadReturnsOneReportCopy(t *testing.T) {
	device, peer := readDevice(t)
	defer device.Close()
	if _, err := peer.Write([]byte{0x01, 0x02, 0x40, 0xaa, 0xbb}); err != nil {
		t.Fatal(err)
	}
	report, err := device.ReadReport(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(report) != 5 || report[0] != 0x01 || report[4] != 0xbb {
		t.Fatalf("report = % x", report)
	}
	if cap(report) > 64 {
		t.Fatalf("report shares the 16 KiB read buffer (cap %d)", cap(report))
	}
}

func TestReadHonorsContext(t *testing.T) {
	device, _ := readDevice(t)
	defer device.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := device.ReadReport(ctx)
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReadReport did not return after cancel")
	}
	// The deadline is cleared again: a later read still works.
	if err := device.file.SetReadDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
}

func TestReadAfterCloseReturnsErrClosed(t *testing.T) {
	device, _ := readDevice(t)
	done := make(chan error, 1)
	go func() {
		_, err := device.ReadReport(context.Background())
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	if err := device.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("err = %v, want ErrClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReadReport did not return after Close")
	}
	if err := device.Close(); err != nil {
		t.Fatalf("second Close = %v", err)
	}
}

func TestOpenMissingNode(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "hidraw99"), Options{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want ErrNotExist", err)
	}
}
