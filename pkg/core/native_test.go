package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseHexColor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in      string
		r, g, b uint8
		a       uint8
		wantOK  bool
	}{
		{"#123456", 0x12, 0x34, 0x56, 0xff, true},
		{"#12345680", 0x12, 0x34, 0x56, 0x80, true},
		{"#abc", 0xaa, 0xbb, 0xcc, 0xff, true},
		{"#abcd", 0xaa, 0xbb, 0xcc, 0xdd, true},
		{" 0f0f10 ", 0x0f, 0x0f, 0x10, 0xff, true},
		{"#00000000", 0, 0, 0, 0, true},
		{"#FFFFFF", 0xff, 0xff, 0xff, 0xff, true},
		{"", 0, 0, 0, 0, false},
		{"#12", 0, 0, 0, 0, false},
		{"#12345", 0, 0, 0, 0, false},
		{"#1234567", 0, 0, 0, 0, false},
		{"#zzzzzz", 0, 0, 0, 0, false},
	}

	for _, tc := range cases {
		r, g, b, a, ok := ParseHexColor(tc.in)
		if ok != tc.wantOK {
			t.Errorf("ParseHexColor(%q) ok = %v, want %v", tc.in, ok, tc.wantOK)
			continue
		}
		if ok && (r != tc.r || g != tc.g || b != tc.b || a != tc.a) {
			t.Errorf("ParseHexColor(%q) = (%x,%x,%x,%x), want (%x,%x,%x,%x)",
				tc.in, r, g, b, a, tc.r, tc.g, tc.b, tc.a)
		}
	}
}

func TestParseConfigAcceptsWindowSurfaceAndLifecycleOptions(t *testing.T) {
	t.Parallel()

	raw := `{
		"productName": "SurfaceApp",
		"version": "1.0.0",
		"identifier": "com.example.surface",
		"app": {
			"macOSPrivateApi": true,
			"windows": [{
				"label": "main",
				"title": "Main",
				"width": 1280,
				"height": 720,
				"transparent": true,
				"backgroundColor": "#141416",
				"fullscreen": true,
				"acceptFirstMouse": true,
				"backgroundThrottling": "disabled"
			}]
		}
	}`
	cfg, err := ParseConfig([]byte(raw))
	if err != nil {
		t.Fatalf("ParseConfig failed: %v", err)
	}
	if !cfg.App.MacOSPrivateApi {
		t.Fatal("expected App.MacOSPrivateApi == true")
	}
	w := cfg.App.Windows[0]
	if w.BackgroundColor != "#141416" || !w.Fullscreen || !w.AcceptFirstMouse || w.BackgroundThrottling != "disabled" {
		t.Fatalf("unexpected decoded window options: %+v", w)
	}

	// Valid backgroundThrottling values (case-insensitive).
	for _, policy := range []string{"disabled", "suspend", "throttle", "DISABLED", "Suspend"} {
		body := `{"productName":"A","identifier":"com.example.a","app":{"windows":[{"backgroundThrottling":"` + policy + `"}]}}`
		if _, err := ParseConfig([]byte(body)); err != nil {
			t.Errorf("backgroundThrottling=%q should be accepted, got: %v", policy, err)
		}
	}

	// Invalid backgroundColor must be rejected.
	if _, err := ParseConfig([]byte(`{"productName":"A","identifier":"com.example.a","app":{"windows":[{"backgroundColor":"not-a-hex"}]}}`)); err == nil || !strings.Contains(err.Error(), "backgroundColor") {
		t.Fatalf("expected invalid backgroundColor error, got: %v", err)
	}

	// Invalid backgroundThrottling must be rejected.
	if _, err := ParseConfig([]byte(`{"productName":"A","identifier":"com.example.a","app":{"windows":[{"backgroundThrottling":"invalid"}]}}`)); err == nil || !strings.Contains(err.Error(), "backgroundThrottling") {
		t.Fatalf("expected invalid backgroundThrottling error, got: %v", err)
	}
}

func TestMonitorInfoJSONShape(t *testing.T) {
	t.Parallel()

	name := "Built-in Display"
	info := MonitorInfo{
		Name:        &name,
		Size:        MonitorSize{Width: 3024, Height: 1964},
		Position:    MonitorPosition{X: 0, Y: 0},
		WorkArea:    MonitorWorkArea{Position: MonitorPosition{X: 0, Y: 74}, Size: MonitorSize{Width: 3024, Height: 1890}},
		ScaleFactor: 2.0,
	}
	data, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("marshal MonitorInfo: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal MonitorInfo: %v", err)
	}
	for _, key := range []string{"name", "size", "position", "workArea", "scaleFactor"} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("MonitorInfo JSON missing key %q: %s", key, string(data))
		}
	}
}

func TestNativeZOrderAndLifecycleHooksTypes(t *testing.T) {
	t.Parallel()

	if NativeZOrderAbove == NativeZOrderBelow {
		t.Fatal("NativeZOrderAbove and NativeZOrderBelow must be distinct")
	}

	var resized bool
	hooks := WindowLifecycleHooks{
		OnCloseRequested: func(string) bool { return false },
		OnResized:        func(string, int, int) { resized = true },
	}
	if hooks.OnCloseRequested("main") {
		t.Fatal("expected veto (false)")
	}
	hooks.OnResized("main", 800, 600)
	if !resized {
		t.Fatal("expected OnResized to fire")
	}
}
