package hidraw

// ReportKind is the direction or type of a HID report.
type ReportKind uint8

const (
	Input ReportKind = iota + 1
	Output
	Feature
)

func (k ReportKind) String() string {
	switch k {
	case Input:
		return "input"
	case Output:
		return "output"
	case Feature:
		return "feature"
	}
	return "unknown"
}

// ReportLayout is the declared size of one report ID in one direction.
type ReportLayout struct {
	Kind ReportKind
	ID   byte // 0 for an unnumbered report
	Bits int  // data bits, excluding the report ID byte
}

// Bytes is the report size on the wire, including the report ID byte when
// the report is numbered. This is the size hidraw reads and writes.
func (l ReportLayout) Bytes() int {
	n := (l.Bits + 7) / 8
	if l.ID != 0 {
		n++
	}
	return n
}

// Descriptor is the part of a HID report descriptor this package interprets.
type Descriptor struct {
	// UsagePage and Usage are the first Usage Page and Usage items, which
	// describe the top-level application collection. Unlike "first non-zero
	// usage" heuristics, this keeps a legitimate usage of 0x0000.
	UsagePage uint16
	Usage     uint16
	HasUsage  bool
	// Reports lists every declared report ID per kind, in first-seen order.
	Reports []ReportLayout
}

// Report returns the layout of the given kind and ID, if declared.
func (d Descriptor) Report(kind ReportKind, id byte) (ReportLayout, bool) {
	for _, report := range d.Reports {
		if report.Kind == kind && report.ID == id {
			return report, true
		}
	}
	return ReportLayout{}, false
}

// ParseDescriptor interprets a raw HID report descriptor. It never fails: a
// truncated descriptor yields whatever was parsed before the truncation.
func ParseDescriptor(raw []byte) Descriptor {
	type globals struct {
		size, count uint32
		id          byte
	}
	var (
		result              Descriptor
		g                   globals
		stack               []globals
		havePage, haveUsage bool
		index               = map[[2]int]int{}
	)
	add := func(kind ReportKind, bits int) {
		key := [2]int{int(kind), int(g.id)}
		if at, ok := index[key]; ok {
			result.Reports[at].Bits += bits
			return
		}
		index[key] = len(result.Reports)
		result.Reports = append(result.Reports, ReportLayout{Kind: kind, ID: g.id, Bits: bits})
	}
	for i := 0; i < len(raw); {
		prefix := raw[i]
		if prefix == 0xFE { // long item: FE size tag data...
			if i+1 >= len(raw) {
				break
			}
			i += 3 + int(raw[i+1])
			continue
		}
		size := int(prefix & 0x03)
		if size == 3 {
			size = 4
		}
		if i+1+size > len(raw) {
			break
		}
		var value uint32
		for b := 0; b < size; b++ {
			value |= uint32(raw[i+1+b]) << (8 * b)
		}
		switch prefix & 0xFC {
		case 0x04: // Usage Page (global)
			if !havePage {
				result.UsagePage, havePage = uint16(value), true
			}
		case 0x08: // Usage (local)
			if !haveUsage {
				result.Usage, haveUsage = uint16(value), true
			}
		case 0x74: // Report Size
			g.size = value
		case 0x94: // Report Count
			g.count = value
		case 0x84: // Report ID
			g.id = byte(value)
		case 0xA4: // Push
			stack = append(stack, g)
		case 0xB4: // Pop
			if len(stack) > 0 {
				g, stack = stack[len(stack)-1], stack[:len(stack)-1]
			}
		case 0x80:
			add(Input, int(g.size*g.count))
		case 0x90:
			add(Output, int(g.size*g.count))
		case 0xB0:
			add(Feature, int(g.size*g.count))
		}
		i += 1 + size
	}
	result.HasUsage = havePage && haveUsage
	return result
}
