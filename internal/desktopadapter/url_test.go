package desktopadapter_test

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauriutils"
	porturl "github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/windows"
)

// TestFirstPage compares the first page of a window with the rule of the current Windows backend,
// which has the same rule as the other two. The port writes an address in its normal form.
func TestFirstPage(t *testing.T) {
	yes := []bool{false, true}
	n, empty := 0, 0
	for _, own := range []string{"", " ", "index.html", "/hub", "?window=a", "#x", "a/../b.html?q=1#f", "http://example.org", "HTTPS://Example.org/A", "gouri://localhost/x", "file:///a", "about:blank", "ABOUT:blank", "tauri://localhost", "//example.org/x", "a b.html", "GOURI://LOCALHOST/"} {
		for _, dev := range []string{"", " http://localhost:5173 ", "http://localhost:5173/app/", "https://example.org/a?b", "Gouri://localhost/", "gouri://Other/"} {
			for _, envDevURL := range []string{"", " ", "http://127.0.0.1:9/env", "GOURI://LOCALHOST/", "gouri://Other/"} {
				for _, envDev := range []string{"", "0", "TRUE"} {
					for _, devMode := range yes {
						for _, smoke := range yes {
							for _, configured := range []bool{false, false, true, true} { // without and with the scheme
								scheme := n%2 == 1
								n++
								o := core.WindowOptions{URL: own}
								cfg := &core.Config{Build: core.BuildConfig{DevURL: dev}}
								if !configured {
									cfg = nil
								}
								var given core.Config
								if cfg != nil {
									given = *cfg
								}
								old := windows.ResolveInitialURL(o, given, configured, smoke, devMode, scheme, envDevURL, envDev)
								w, err := desktopadapter.ConvertWindow(cfg, o, desktopadapter.Settings{DevMode: devMode, SmokeTest: smoke, AppScheme: scheme, EnvDevURL: envDevURL, EnvDev: envDev})
								if err != nil {
									t.Fatalf("%q dev %q: %v, today %q", own, dev, err, old)
								}
								if w.NoFirstPage != (old == "") {
									t.Fatalf("%q env %q configured %v scheme %v: no first page %v, today %q", own, envDevURL, configured, scheme, w.NoFirstPage, old)
								}
								if w.NoFirstPage {
									old, empty = "about:blank", empty+1
								}
								want, err := porturl.Parse(old)
								if err != nil || w.Config.URL.Value != want.AsStr() {
									t.Fatalf("%q dev %q env %q %q mode %v smoke %v: %q, today %q", own, dev, envDevURL, envDev, devMode, smoke, w.Config.URL.Value, old)
								}
								if web := strings.HasPrefix(want.AsStr(), "http"); web != (w.Config.URL.Kind == tauriutils.WebviewUrlExternal) {
									t.Fatalf("%q is of kind %v", want.AsStr(), w.Config.URL.Kind)
								}
							}
						}
					}
				}
			}
		}
	}
	// Two empty window addresses without GOURI_DEV_URL (two spellings), without a configuration and
	// without the scheme.
	if n != 17*6*5*3*4*4 || empty != 2*6*2*3*4 {
		t.Error(n, "cases,", empty, "without a page")
	}

	for _, own := range []string{"about:blank", "ABOUT:blank"} {
		w, err := desktopadapter.ConvertWindow(nil, core.WindowOptions{URL: own}, desktopadapter.Settings{EnvDevURL: "http://[wrong"})
		if err != nil || w.Config.URL.Value != "about:blank" {
			t.Errorf("%s with a wrong server: %q %v", own, w.Config.URL.Value, err)
		}
	}
	bad := &core.Config{Build: core.BuildConfig{DevURL: "not an address"}}
	if _, err := desktopadapter.ConvertWindow(bad, core.WindowOptions{}, desktopadapter.Settings{}); err != nil {
		t.Error("a wrong devUrl does not matter outside development:", err)
	}
	if _, err := desktopadapter.ConvertWindow(bad, core.WindowOptions{}, desktopadapter.Settings{DevMode: true}); err == nil {
		t.Error("a wrong devUrl in development was accepted")
	}
}
