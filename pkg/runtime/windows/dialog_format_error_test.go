package windows

import "testing"

func TestCommonDialogErrorName(t *testing.T) {
	cases := map[uint32]string{
		0xFFFF: "CDERR_DIALOGFAILURE",
		0x0001: "CDERR_STRUCTSIZE",
		0x3003: "FNERR_BUFFERTOOSMALL",
		0x3002: "FNERR_INVALIDFILENAME",
		0x1234: "unknown",
	}
	for code, want := range cases {
		if got := CommonDialogErrorName(code); got != want {
			t.Errorf("CommonDialogErrorName(0x%04x) = %q, want %q", code, got, want)
		}
	}
}
