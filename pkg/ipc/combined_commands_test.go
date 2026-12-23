package ipc

import "testing"

// plugin:window|create makes a web view too, so the permission for a bare window
// must not be enough for it.
func TestCombinedCommandNeedsTheGrantForAllItDoes(t *testing.T) {
	const window, webview = "plugin:window|create", "plugin:webview|create_webview_window"
	for _, c := range []struct {
		allow, deny []string
		want        bool
	}{
		{[]string{window}, nil, false},
		{[]string{webview}, nil, true},
		{[]string{window, webview}, nil, true},
		{[]string{webview}, []string{window}, false},
		{[]string{"*"}, []string{webview}, false},
		{[]string{"*"}, nil, true},
		{nil, nil, false},
	} {
		p := &IPCPolicy{DefaultDeny: true, Rules: []CapabilityRule{{Windows: []string{"main"}, Local: true, AllowedCommands: c.allow, DeniedCommands: c.deny}}}
		if err := p.Authorize("main", "gouri://localhost", "gouri://localhost/", window); (err == nil) != c.want {
			t.Errorf("allow %v deny %v: %v, want allowed %v", c.allow, c.deny, err, c.want)
		}
	}
}
