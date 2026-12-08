package windows

import "testing"

func TestParseMenuAccelerator(t *testing.T) {
	cases := []struct {
		in   string
		want MenuAccelerator
	}{
		{"CmdOrCtrl+Shift+K", MenuAccelerator{Ctrl: true, Shift: true, VK: 'K'}},
		{"CommandOrControl+S", MenuAccelerator{Ctrl: true, VK: 'S'}},
		{"Alt+F4", MenuAccelerator{Alt: true, VK: 0x73}},
		{"Ctrl++", MenuAccelerator{Ctrl: true, VK: 0xBB}},
		{"Ctrl+-", MenuAccelerator{Ctrl: true, VK: 0xBD}},
		{"Shift+KeyQ", MenuAccelerator{Shift: true, VK: 'Q'}},
		{"Ctrl+Digit1", MenuAccelerator{Ctrl: true, VK: '1'}},
		{"F12", MenuAccelerator{VK: 0x7B}},
		{"Ctrl+Enter", MenuAccelerator{Ctrl: true, VK: 0x0D}},
	}
	for _, c := range cases {
		got, err := ParseMenuAccelerator(c.in)
		if err != nil || got != c.want {
			t.Errorf("ParseMenuAccelerator(%q) = (%+v, %v), want %+v", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "Super+K", "Ctrl+Hyper+K", "Ctrl+NoSuchKey", "F25"} {
		if _, err := ParseMenuAccelerator(bad); err == nil {
			t.Errorf("ParseMenuAccelerator(%q) succeeded, want error", bad)
		}
	}
	if f := (MenuAccelerator{Ctrl: true, Shift: true, VK: 'K'}).FVirt(); f != accelFVirtKey|accelFControl|accelFShift {
		t.Errorf("FVirt = %#x", f)
	}
}
