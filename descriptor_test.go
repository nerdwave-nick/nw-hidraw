package hidraw

import "testing"

func TestParseDescriptorTopLevelUsage(t *testing.T) {
	cases := []struct {
		name        string
		raw         []byte
		page, usage uint16
		ok          bool
	}{
		{"usage zero kept", []byte{0x05, 0x01, 0x09, 0x00, 0xA1, 0x01, 0x09, 0x01, 0xC0}, 0x0001, 0x0000, true},
		{"two-byte page", []byte{0x06, 0x00, 0xFF, 0x09, 0x01, 0xA1, 0x01}, 0xFF00, 0x0001, true},
		{"long item skipped", []byte{0xFE, 0x01, 0x00, 0xAA, 0x05, 0x0C, 0x09, 0x01}, 0x000C, 0x0001, true},
		{"truncated", []byte{0x05}, 0, 0, false},
		{"empty", nil, 0, 0, false},
	}
	for _, tc := range cases {
		got := ParseDescriptor(tc.raw)
		if got.UsagePage != tc.page || got.Usage != tc.usage || got.HasUsage != tc.ok {
			t.Errorf("%s: got %04x:%04x %v, want %04x:%04x %v", tc.name, got.UsagePage, got.Usage, got.HasUsage, tc.page, tc.usage, tc.ok)
		}
	}
}

func TestParseDescriptorReports(t *testing.T) {
	raw := []byte{
		0x05, 0x01, 0x09, 0x00, 0xA1, 0x01,
		0x85, 0x01, 0x75, 0x08, 0x95, 0x80, 0x09, 0x00, 0x81, 0x02, // input 0x01: 128 bytes
		0xA4,                               // push (size 8, count 128, id 1)
		0x85, 0x02, 0x95, 0x40, 0x91, 0x02, // output 0x02: 64 bytes
		0x95, 0x40, 0x91, 0x02, // output 0x02: +64 bytes
		0xB4,                   // pop back to id 1
		0x95, 0x02, 0xB1, 0x02, // feature 0x01: 2 bytes
		0xC0,
	}
	got := ParseDescriptor(raw).Reports
	want := []ReportLayout{{Input, 1, 1024}, {Output, 2, 1024}, {Feature, 1, 16}}
	if len(got) != len(want) {
		t.Fatalf("reports = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("report %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if got[1].Bytes() != 129 || got[2].Bytes() != 3 {
		t.Fatalf("bytes = %d %d", got[1].Bytes(), got[2].Bytes())
	}
	if (ReportLayout{Kind: Input, ID: 0, Bits: 12}).Bytes() != 2 {
		t.Fatal("unnumbered report should round up without an ID byte")
	}
}

func TestReportKindString(t *testing.T) {
	if Input.String() != "input" || Output.String() != "output" || Feature.String() != "feature" || ReportKind(0).String() != "unknown" {
		t.Fatal("ReportKind.String")
	}
}
