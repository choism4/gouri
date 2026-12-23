// Tests written for the Go translation; upstream has none for raw_input.rs and
// dark_mode.rs.

package windows

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
)

func TestRawInputLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit sizes")
	}
	var r RAWINPUT
	for name, got := range map[string][2]uintptr{
		"RAWINPUTDEVICE":     {unsafe.Sizeof(RAWINPUTDEVICE{}), 16},
		"RAWINPUTDEVICELIST": {unsafe.Sizeof(RAWINPUTDEVICELIST{}), 16},
		"RAWINPUTHEADER":     {unsafe.Sizeof(RAWINPUTHEADER{}), 24},
		"RAWINPUT":           {unsafe.Sizeof(r), 48},
		"RAWMOUSE":           {unsafe.Sizeof(RAWMOUSE{}), 24},
		"RAWMOUSE.buttons":   {unsafe.Offsetof(RAWMOUSE{}.UsButtonFlags), 4},
		"RAWMOUSE.lLastX":    {unsafe.Offsetof(RAWMOUSE{}.LLastX), 12},
		"RAWKEYBOARD":        {unsafe.Sizeof(RAWKEYBOARD{}), 16},
		"RID_DEVICE_INFO":    {unsafe.Sizeof(RID_DEVICE_INFO{}), 32},
	} {
		if got[0] != got[1] {
			t.Errorf("%s: %d, want %d", name, got[0], got[1])
		}
	}
}

func rawEvents(t *testing.T, f *loopFake, data *RAWINPUT) []string {
	t.Helper()
	l := newLoop(t, f)
	defer l.Close()
	r := l.target.runner
	events := []string{}
	r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) {
		if d, ok := e.(tao.EventDevice); ok {
			if !d.DeviceId.Equal(wrapDeviceID(0xD)) {
				t.Errorf("device %v", d.DeviceId)
			}
			events = append(events, strings.TrimPrefix(reflect.TypeOf(d.Event).Name(), "DeviceEvent")+eventName(e)[6:])
		}
	})
	data.Header.HDevice = 0xD
	f.raw = data
	if got := ThreadEventTargetCallback(loopWindow, WM_INPUT, 0, 0xAB); got != 0xDEF {
		t.Errorf("result %#x", got)
	}
	r.resetRunner()
	return events
}

func TestRawMouse(t *testing.T) {
	for _, tc := range []struct {
		mouse RAWMOUSE
		want  []string
	}{
		{RAWMOUSE{LLastX: 2, LLastY: -3}, []string{"Motion({0 2})", "Motion({1 -3})", "MouseMotion({[2 -3]})"}},
		{RAWMOUSE{LLastY: 4}, []string{"Motion({1 4})", "MouseMotion({[0 4]})"}},
		// MOUSE_MOVE_ABSOLUTE is reported as motion, too, as upstream.
		{RAWMOUSE{UsFlags: 1, LLastX: 5}, []string{"Motion({0 5})", "MouseMotion({[5 0]})"}},
		{RAWMOUSE{}, []string{}},
		{RAWMOUSE{UsButtonFlags: RI_MOUSE_WHEEL, UsButtonData: 0xFF88}, []string{"MouseWheel({{0 -1}})"}},
		{RAWMOUSE{UsButtonFlags: RI_MOUSE_WHEEL | RI_MOUSE_LEFT_BUTTON_DOWN, UsButtonData: 120}, []string{"MouseWheel({{0 1}})", "Button({1 Pressed})"}},
		// Pressed wins over released.
		{RAWMOUSE{UsButtonFlags: RI_MOUSE_LEFT_BUTTON_DOWN | RI_MOUSE_LEFT_BUTTON_UP}, []string{"Button({1 Pressed})"}},
		{RAWMOUSE{UsButtonFlags: RI_MOUSE_LEFT_BUTTON_DOWN | RI_MOUSE_MIDDLE_BUTTON_UP | RI_MOUSE_RIGHT_BUTTON_DOWN},
			[]string{"Button({1 Pressed})", "Button({2 Released})", "Button({3 Pressed})"}},
		{RAWMOUSE{UsButtonFlags: RI_MOUSE_LEFT_BUTTON_UP | RI_MOUSE_MIDDLE_BUTTON_DOWN | RI_MOUSE_RIGHT_BUTTON_UP},
			[]string{"Button({1 Released})", "Button({2 Pressed})", "Button({3 Released})"}},
	} {
		data := &RAWINPUT{Header: RAWINPUTHEADER{DwType: RIM_TYPEMOUSE}}
		*data.mouse() = tc.mouse
		got := rawEvents(t, installLoopFake(t), data)
		for i := range got { // the enum prints as a number
			got[i] = strings.NewReplacer(" 0})", " Pressed})", " 1})", " Released})").Replace(got[i])
			if !strings.HasPrefix(got[i], "Button") {
				got[i] = strings.NewReplacer(" Pressed})", " 0})", " Released})", " 1})").Replace(got[i])
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%+v: %v, want %v", tc.mouse, got, tc.want)
		}
	}
}

func TestRawKeyboard(t *testing.T) {
	kind := func(k tao.KeyCodeKind) *tao.KeyCode { c := tao.NewKeyCode(k); return &c }
	for _, tc := range []struct {
		name  string
		key   RAWKEYBOARD
		want  *tao.KeyCode
		state tao.ElementState
	}{
		{"A", RAWKEYBOARD{MakeCode: 0x1E, VKey: 'A', Message: WM_KEYDOWN}, kind(tao.KeyCodeKindKeyA), tao.ElementStatePressed},
		{"A up", RAWKEYBOARD{MakeCode: 0x1E, VKey: 'A', Message: WM_KEYUP}, kind(tao.KeyCodeKindKeyA), tao.ElementStateReleased},
		{"Alt+A", RAWKEYBOARD{MakeCode: 0x1E, VKey: 'A', Message: WM_SYSKEYDOWN}, kind(tao.KeyCodeKindKeyA), tao.ElementStatePressed},
		{"Alt+A up", RAWKEYBOARD{MakeCode: 0x1E, VKey: 'A', Message: WM_SYSKEYUP}, kind(tao.KeyCodeKindKeyA), tao.ElementStateReleased},
		{"another message", RAWKEYBOARD{MakeCode: 0x1E, Message: WM_CHAR}, nil, 0},
		{"right Ctrl, E0", RAWKEYBOARD{MakeCode: 0x1D, Flags: RI_KEY_E0, VKey: 0x11, Message: WM_KEYDOWN}, kind(tao.KeyCodeKindControlRight), 0},
		{"media key without a scancode", RAWKEYBOARD{VKey: 0xB3, Message: WM_KEYDOWN}, kind(tao.KeyCodeKindMediaPlayPause), 0},
		// The lookup gives the extension itself.
		{"media key without a scancode, E1", RAWKEYBOARD{VKey: 0xB3, Flags: RI_KEY_E1, Message: WM_KEYDOWN}, kind(tao.KeyCodeKindMediaPlayPause), 0},
		{"fake Shift of numpad 9", RAWKEYBOARD{MakeCode: 0x49, VKey: VK_SHIFT, Message: WM_KEYUP}, nil, 0},
		{"first half of Pause", RAWKEYBOARD{MakeCode: 0x1D, Flags: RI_KEY_E1, Message: WM_KEYDOWN}, nil, 0},
		{"first half of PrtSc", RAWKEYBOARD{MakeCode: 0x2A, Flags: RI_KEY_E0, Message: WM_KEYDOWN}, nil, 0},
		{"NumLock", RAWKEYBOARD{MakeCode: 0x45, VKey: VK_NUMLOCK, Message: WM_KEYDOWN}, kind(tao.KeyCodeKindNumLock), 0},
		{"Pause", RAWKEYBOARD{MakeCode: 0x45, VKey: 0x13, Message: WM_KEYDOWN}, kind(tao.KeyCodeKindPause), 0},
		{"Shift", RAWKEYBOARD{MakeCode: 0x2A, VKey: VK_SHIFT, Message: WM_KEYDOWN}, kind(tao.KeyCodeKindShiftLeft), 0},
		{"fake Shift of a numpad key", RAWKEYBOARD{MakeCode: 0x47, VKey: VK_SHIFT, Message: WM_KEYUP}, nil, 0},
		{"fake Shift of the numpad comma", RAWKEYBOARD{MakeCode: 0x53, VKey: VK_SHIFT, Message: WM_KEYUP}, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installLoopFake(t)
			var got *tao.RawKeyEvent
			r := newEventLoopRunner(loopWindow, 0)
			r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) {
				if d, ok := e.(tao.EventDevice); ok {
					k := d.Event.(tao.DeviceEventKey).Event
					got = &k
				}
			})
			data := &RAWINPUT{Header: RAWINPUTHEADER{DwType: RIM_TYPEKEYBOARD}}
			*data.keyboard() = tc.key
			_ = f
			handleRawInput(r, data)
			if (got == nil) != (tc.want == nil) {
				t.Fatalf("event %+v, want %v", got, tc.want)
			}
			if got != nil && (!got.PhysicalKey.Equal(*tc.want) || got.State != tc.state) {
				t.Errorf("event %+v, want %v %v", got, tc.want, tc.state)
			}
		})
	}
	f := installLoopFake(t)
	if got := rawEvents(t, f, &RAWINPUT{Header: RAWINPUTHEADER{DwType: RIM_TYPEHID}}); len(got) != 0 {
		t.Errorf("events of a HID device: %v", got)
	}
}

func TestInputMessagesWithoutAnEvent(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	r := l.target.runner
	var events []string
	r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) {
		if d, ok := e.(tao.EventDevice); ok {
			events = append(events, d.DeviceId.String()+reflect.TypeOf(d.Event).Name())
		}
	})
	ThreadEventTargetCallback(loopWindow, WM_INPUT, 0, 0xAB)
	wantCalls(t, "unreadable input", f.take(), "DefWindowProc(0xff)")
	for w := uintptr(1); w <= 3; w++ {
		if got := ThreadEventTargetCallback(loopWindow, WM_INPUT_DEVICE_CHANGE, w, 6); got != 0 {
			t.Errorf("result %#x", got)
		}
	}
	if len(events) != 2 || !strings.HasSuffix(events[0], "DeviceEventAdded") || !strings.HasSuffix(events[1], "DeviceEventRemoved") {
		t.Errorf("events %v", events)
	}
	if r.takePanicError() != nil {
		t.Error("panic")
	}
	r.resetRunner()
}

type deviceFake struct {
	fakeUser32
	devices  []RAWINPUTDEVICELIST
	unplug   bool
	fail     int // call that fails, from 1
	calls    int
	info     RID_DEVICE_INFO
	name     string
	sizeCall uint32
	noInfo   bool
	shorter  int // the second name has so many characters less
}

func (f *deviceFake) failing() bool { f.calls++; return f.calls == f.fail }
func (f *deviceFake) GetRawInputDeviceList(list []RAWINPUTDEVICELIST) (uint32, bool) {
	if f.failing() {
		return 0, false
	}
	if list == nil {
		return uint32(len(f.devices)), true
	}
	n := copy(list, f.devices)
	if f.unplug {
		n--
	}
	return uint32(n), true
}
func (f *deviceFake) GetRawInputDeviceInfo(_ uintptr, info *RID_DEVICE_INFO) uint32 {
	if f.failing() {
		return ^uint32(0)
	}
	if info.CbSize != 32 || f.noInfo {
		return 0
	}
	*info = f.info
	return 32
}
func (f *deviceFake) GetRawInputDeviceName(_ uintptr, name []uint16, size *uint32) uint32 {
	if f.failing() {
		return ^uint32(0)
	}
	if name == nil {
		*size = uint32(len(f.name))
		return f.sizeCall
	}
	*size = uint32(copy(name, encodeWide(f.name)[:len(f.name)-f.shorter]))
	return *size
}

func TestRawInputDevices(t *testing.T) {
	old := sys
	defer func() { sys = old }()
	use := func(f *deviceFake) { sys = f }

	two := []RAWINPUTDEVICELIST{{1, RIM_TYPEMOUSE}, {2, RIM_TYPEKEYBOARD}}
	use(&deviceFake{devices: two})
	if got, ok := getRawInputDeviceList(); !ok || !reflect.DeepEqual(got, two) {
		t.Errorf("devices %v %v", got, ok)
	}
	use(&deviceFake{devices: two, unplug: true})
	if got, ok := getRawInputDeviceList(); !ok || len(got) != 1 {
		t.Errorf("devices %v %v", got, ok)
	}
	for fail := 1; fail <= 2; fail++ {
		use(&deviceFake{devices: two, fail: fail})
		if _, ok := getRawInputDeviceList(); ok {
			t.Errorf("call %d failed, but there is a list", fail)
		}
	}

	for kind, want := range map[uint32]rawDeviceInfo{
		RIM_TYPEMOUSE:    RID_DEVICE_INFO_MOUSE{1, 2, 3, 4},
		RIM_TYPEKEYBOARD: RID_DEVICE_INFO_KEYBOARD{1, 2, 3, 4, 5, 6},
		RIM_TYPEHID:      RID_DEVICE_INFO_HID{1, 2, 3, 4, 0},
		9:                nil,
	} {
		use(&deviceFake{info: RID_DEVICE_INFO{DwType: kind, Union: [6]uint32{1, 2, 3, 4, 5, 6}}})
		if got, ok := getRawInputDeviceInfo(1); ok != (want != nil) || !reflect.DeepEqual(got, want) {
			t.Errorf("type %d: %#v %v, want %#v", kind, got, ok, want)
		}
	}
	for _, f := range []*deviceFake{{fail: 1}, {noInfo: true}} {
		use(f)
		if _, ok := getRawInputDeviceInfo(1); ok {
			t.Errorf("%+v: info", f)
		}
	}

	use(&deviceFake{name: `\\?\HID`})
	if got, ok := DeviceID(1).PersistentIdentifier(); !ok || got != `\\?\HID` {
		t.Errorf("name %q %v", got, ok)
	}
	use(&deviceFake{name: "device", shorter: 2})
	if got, ok := DeviceID(1).PersistentIdentifier(); !ok || got != "devi" {
		t.Errorf("name %q %v", got, ok)
	}
	for _, f := range []*deviceFake{{name: "x", fail: 1}, {name: "x", fail: 2}, {name: "x", sizeCall: 1}, {name: ""}} {
		use(f)
		if got, ok := DeviceID(1).PersistentIdentifier(); ok {
			t.Errorf("%+v: name %q", f, got)
		}
	}
}
