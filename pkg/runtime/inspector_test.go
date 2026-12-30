//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestWebviewInspector(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
	}{{"release", false}, {"enabled", true}} {
		t.Run(tc.name, func(t *testing.T) {
			app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true, Devtools: tc.enabled})
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			pair, err := tauri.NewWebviewWindowBuilder(app.Handle(), "editor", tauriutils.DefaultWebviewUrl()).Build()
			if err != nil {
				t.Fatal(err)
			}
			h := appHandle{app.Handle()}
			w, ok := h.GetWebviewWindow("editor")
			if !ok {
				t.Fatal("missing editor window")
			}
			v, ok := h.GetWebview("editor")
			if !ok {
				t.Fatal("missing editor webview")
			}
			for _, first := range []WebviewInspector{w, v} {
				first.OpenDevtools()
				if pair.IsDevtoolsOpen() != tc.enabled || w.IsDevtoolsOpen() != tc.enabled || v.IsDevtoolsOpen() != tc.enabled {
					t.Fatalf("opening through %T did not respect the runtime setting", first)
				}
				// The fake can emulate an inspector opened outside the Go API.
				pair.OpenDevtools()
				if w.IsDevtoolsOpen() != tc.enabled || v.IsDevtoolsOpen() != tc.enabled {
					t.Fatal("unexpected inspector state")
				}
				first.CloseDevtools()
				if pair.IsDevtoolsOpen() == tc.enabled || w.IsDevtoolsOpen() || v.IsDevtoolsOpen() {
					t.Fatalf("closing through %T did not respect the runtime setting", first)
				}
				pair.CloseDevtools()
			}
		})
	}
}
