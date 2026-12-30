//go:build darwin && !ios

package wkwebview

import "testing"

func TestIsolatedWebviewNavigation(t *testing.T) {
	for _, raw := range []string{"javascript:alert(1)", "file:///tmp/test", "gouri://localhost", "https://example.org@evil.test", "https:///missing-host", "data:text/plain,test"} {
		if AllowedWebAddress(raw) {
			t.Errorf("accepted %q", raw)
		}
	}
	if !AllowedWebAddress("https://example.org/?q=one#next") {
		t.Fatal("HTTP(S) page rejected")
	}
}

func TestIsolatedWebviewsLifecycle(t *testing.T) {
	var views IsolatedWebviews
	tab := IsolatedWebviewID{ID: "one"}
	views.Hide(tab)
	views.Close(tab)
	views.Reset()
	views.Reset()
	if err := views.Navigate(tab, "https://example.org"); err == nil {
		t.Fatal("navigation on missing tab")
	}
	if _, _, err := views.Status(tab); err == nil {
		t.Fatal("status on missing tab")
	}
}

func TestIsolatedWebviewPlacement(t *testing.T) {
	r := WebviewPlacement{X: 100, Y: 25, Width: 480, Height: 200, ViewportWidth: 800, DesktopWidth: 1920}
	x, y, w, h, zoom, err := r.Resolve(1600, 1000, false)
	if err != nil || x != 200 || y != 550 || w != 960 || h != 400 || zoom != .5 {
		t.Fatalf("%v %v %v %v %v %v", x, y, w, h, zoom, err)
	}
	r.DesktopWidth = 0
	_, y, _, _, zoom, err = r.Resolve(1600, 1000, true)
	if err != nil || y != 50 || zoom != 1 {
		t.Fatalf("%v %v %v", y, zoom, err)
	}
	r.Width = -1
	if _, _, _, _, _, err = r.Resolve(1600, 1000, true); err == nil {
		t.Fatal("invalid width accepted")
	}
}
