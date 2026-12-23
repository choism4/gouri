package protocol

import "testing"

func TestFormatBoundaryUnpaddedLowercaseHex(t *testing.T) {
	var x [30]byte
	x[0] = 0x00
	x[1] = 0x0a
	x[2] = 0x0f
	x[3] = 0x10
	x[4] = 0xab
	x[5] = 0xff
	got := formatBoundary(x)
	// First 6 bytes: "0" + "a" + "f" + "10" + "ab" + "ff", remaining 24 zeros: 24 * "0".
	want := "0af10abff000000000000000000000000"
	if got != want {
		t.Fatalf("formatBoundary = %q (len=%d), want %q (len=%d)", got, len(got), want, len(want))
	}
}
