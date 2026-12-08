//go:build gate4

package gate4

import "testing"

// TestSetBackgroundColorReachesNativeWindow drives Window.setBackgroundColor
// (plugin:window|set_background_color) and Webview.setBackgroundColor
// (plugin:webview|set_webview_background_color) with every Color form
// @tauri-apps/api accepts, then null to restore the default, and checks that
// a malformed color is rejected instead of being ignored. Each accepted call
// runs the native setter (NSWindow/WKWebView, WebView2 + WM_ERASEBKGND,
// GTK CSS + WebKitGTK) on the window's UI thread.
func TestSetBackgroundColorReachesNativeWindow(t *testing.T) {
	a := LaunchWithoutInput(t)
	type result struct {
		OK       bool   `json:"ok"`
		Rejected string `json:"rejected"`
		Error    string `json:"error"`
	}
	values := []any{
		"#ff000080",
		"0f0",
		[]int{0, 0, 255},
		[]int{10, 20, 30, 0},
		map[string]int{"red": 200, "green": 100, "blue": 50, "alpha": 255},
		nil,
	}
	for _, webview := range []bool{false, true} {
		for _, v := range values {
			var out result
			a.Page("main", "setBackgroundColor", map[string]any{"webview": webview, "value": v}, &out)
			if !out.OK {
				t.Fatalf("setBackgroundColor(%v) webview=%v: rejected=%q error=%q", v, webview, out.Rejected, out.Error)
			}
		}
		var bad result
		a.Page("main", "setBackgroundColor", map[string]any{"webview": webview, "value": "#12345"}, &bad)
		if bad.OK || bad.Rejected == "" {
			t.Fatalf("malformed color accepted (webview=%v): %+v", webview, bad)
		}
	}
	a.AssertAlive()
}
