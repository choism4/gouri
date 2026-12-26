package windialog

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

// Every button of a message box answers with its own label: a person can say no.
func TestMessageBoxButtons(t *testing.T) {
	const ok, cancel, yes, no = 1, 2, 6, 7
	for _, tc := range []struct {
		labels  []string
		style   uint32
		answers map[uintptr]string
	}{
		{nil, 0, map[uintptr]string{ok: "Ok"}},
		{[]string{"Fine"}, 0, map[uintptr]string{ok: "Fine"}},
		{[]string{"Ok", "Cancel"}, 1, map[uintptr]string{ok: "Ok", cancel: "Cancel"}},
		{[]string{"Save", "Drop"}, 1, map[uintptr]string{ok: "Save", cancel: "Drop"}},
		{[]string{"Yes", "No"}, 4, map[uintptr]string{yes: "Yes", no: "No"}},
		{[]string{"Yes", "No", "Cancel"}, 3, map[uintptr]string{yes: "Yes", no: "No", cancel: "Cancel"}},
		{[]string{"Save", "Drop", "Stay"}, 3, map[uintptr]string{yes: "Save", no: "Drop", cancel: "Stay"}},
	} {
		style, label := messageBoxButtons(tc.labels)
		if style != tc.style {
			t.Errorf("%q: style %#x, want %#x", tc.labels, style, tc.style)
		}
		for button, want := range tc.answers {
			if got := label(button); got != want {
				t.Errorf("%q: button %d is %q, want %q", tc.labels, button, got, want)
			}
		}
	}
}
