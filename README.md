# nw-hidraw

Pure-Go access to Linux `hidraw` devices: list them from sysfs, read their
HID report descriptors, and read and write reports with `context` support.
Standard library only: no cgo, no libusb, no hidapi.

```sh
go get github.com/nerdwave-nick/nw-hidraw
```

```go
import hidraw "github.com/nerdwave-nick/nw-hidraw"

infos, err := hidraw.Enumerate() // sysfs only, opens nothing
for _, info := range infos {
	fmt.Printf("%s %04x:%04x usage %04x:%04x %q\n", info.Path,
		info.VendorID, info.ProductID,
		info.Descriptor.UsagePage, info.Descriptor.Usage, info.Name)
}

device, err := hidraw.Open("/dev/hidraw3", hidraw.Options{})
defer device.Close()

report, err := device.ReadReport(ctx)       // one input report
n, err := device.WriteReport(ctx, []byte{0x02, ...})
```

## What it gives you

- **`Enumerate`** lists every `/dev/hidrawN` with:
  - name, bus type, vendor and product ID (from `uevent`);
  - the USB interface number, when the node belongs to a USB interface;
  - the raw and parsed report descriptor.
- **`ParseDescriptor`** returns:
  - the top-level Usage Page and Usage. A usage of `0x0000` is kept; it isn't
    skipped as "unset".
  - every declared report ID with its size, per input, output and feature.
- **`Device.ReadReport` / `WriteReport`** use the runtime poller, so
  cancelling the context unblocks a pending read or write. `Close` unblocks
  them too and makes them return `ErrClosed`.

Framing follows the kernel's rules:
- every read returns exactly one input report;
- numbered reports carry their report ID as the first byte, in both
  directions;
- unnumbered reports carry no ID byte.

## Devices that stall after acting

When a HID interface has no interrupt OUT endpoint, hidraw sends output
reports as control `SET_REPORT` transfers. Some devices process the report and
then stall the status stage, so `write(2)` fails with `EPIPE` even though the
device acted on the report. The Neural DSP Quad Cortex is one of them.

`Options{StallIsDelivered: true}` reports such a write as delivered. Leave it
off unless you know the device behaves this way. For other devices, `EPIPE`
can mean a real refusal.

## Permissions

`/dev/hidraw*` is usually root-only. A udev rule grants access to the user
at the seat:

```
# /etc/udev/rules.d/70-my-device.rules
SUBSYSTEM=="hidraw", ATTRS{idVendor}=="152a", ATTRS{idProduct}=="880a", MODE="0660", TAG+="uaccess"
```

Then run `sudo udevadm control --reload && sudo udevadm trigger` and replug
the device.

Unlike on some other systems, a hidraw node is not exclusive. Two processes
can open it, and both receive every input report. Coordinate access yourself.

## Platforms

Linux only. On other systems, `Enumerate` and `Open` return
`errors.ErrUnsupported`, so code that imports the package still builds there.

## License

MIT
