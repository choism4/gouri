//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	goruntime "runtime"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
)

func TestAppHandleProfiles(t *testing.T) {
	for _, osName := range []string{"darwin", "windows", "linux"} {
		t.Run(osName, func(t *testing.T) {
			goruntime.LockOSThread()
			defer goruntime.UnlockOSThread()
			app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{GOOS: osName}).Build(&tauri.Context{HostCreatesWindows: true})
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			var h AppHandle = appHandle{app.Handle()}
			for _, api := range []struct {
				name      string
				fetch     func(func([][16]byte, error)) error
				remove    func([16]byte, func(error)) error
				supported bool
			}{
				{"profile", h.FetchProfileIdentifiers, h.RemoveProfile, osName != "linux"},
				{"data store", h.FetchDataStoreIdentifiers, h.RemoveDataStore, osName == "darwin"},
			} {
				id := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
				if api.fetch(nil) == nil || api.remove(id, nil) == nil {
					t.Fatalf("%s accepted a nil completion", api.name)
				}
				got, removed := 0, 0
				check := func(err error) {
					if api.supported && err != nil || !api.supported && !errors.Is(err, rt.UnsupportedError{}) {
						t.Errorf("%s completion: %v", api.name, err)
					}
				}
				if err := api.fetch(func(ids [][16]byte, err error) {
					got++
					check(err)
					if api.supported && (len(ids) != 0 || ids == nil) {
						t.Errorf("unexpected %s list %#v", api.name, ids)
					}
				}); err != nil {
					t.Fatal(err)
				}
				if err := api.remove(id, func(err error) { removed++; check(err) }); err != nil {
					t.Fatal(err)
				}
				if got != 1 || removed != 1 {
					t.Errorf("%s completion counts %d, %d", api.name, got, removed)
				}
			}
		})
	}
}
