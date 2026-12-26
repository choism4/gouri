//go:build (darwin && !ios) || windows || (linux && !android)

package tauripluginsingleinstance

import (
	"encoding/json"
	"runtime"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriplugindeeplink"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestURLOfASecondInstance(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const url = "my-app://open"
	for _, forward := range []bool{false, true} {
		b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(tauriplugindeeplink.Init())
		if err != nil {
			t.Fatal(err)
		}
		app, err := b.Build(&tauri.Context{Config: tauriutils.Config{Identifier: "io.github.choism4.gouri.test",
			Plugins: tauriutils.PluginConfig{"deep-link": json.RawMessage(`{"desktop":{"schemes":["my-app"]}}`)}}})
		if err != nil {
			t.Fatal(err)
		}
		links, ok := tauri.TryState[*tauriplugindeeplink.DeepLink](app.Handle())
		if !ok {
			t.Fatal("the plugin left no state")
		}
		var known, got []string // known is what the callback finds
		instance := NewBuilder().Callback(func(_ *tauri.AppHandle, args []string, _ string) {
			known, got = (*links.Inner()).Current(), args
		})
		instance.DeepLink = forward
		instance.started()(app.Handle(), []string{"app", url}, "/")
		var want []string
		if forward && runtime.GOOS != "darwin" { // macOS tells the running application of a URL by itself
			want = []string{url}
		}
		if !slices.Equal(known, want) || !slices.Equal(got, []string{"app", url}) {
			t.Errorf("forward %v: %q %q", forward, known, got)
		}
		app.Close()
	}
}
