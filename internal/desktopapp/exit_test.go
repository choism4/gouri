//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"os"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/pkg/core"
)

type closed func()

func (c *closed) Close() error { (*c)(); return nil }

// The runtime owns the process, so its Run ends it with the code that plugin:process|exit has asked for. The
// main of an application knows no such error and would end with 1.
func TestRunExitCode(t *testing.T) {
	for _, tc := range []struct {
		name      string
		code      int
		runReturn bool
		want      []any
	}{
		{"another code ends the process", 42, false, []any{"cleaned up", 42}},
		{"zero returns", 0, false, []any{"cleaned up", "returned"}},
		{"run_return accepts nonzero", 42, true, []any{"cleaned up", "returned"}},
		{"run_return accepts zero", 0, true, []any{"cleaned up", "returned"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desktopowner.ReleaseForTest(t)
			var got []any
			type ended struct{}
			endProcess = func(code int) { got = append(got, code); panic(ended{}) } // os.Exit does not return
			t.Cleanup(func() { endProcess = os.Exit })

			fake := &runtimetest.Fake{}
			inner, err := desktopadapter.New(func() (desktopadapter.Options, error) {
				return desktopadapter.Options{
					Runtime: fake,
					Builder: func(tauriruntime.RuntimeType) *tauri.Builder { return tauri.AdapterBuilderForTest(fake) },
					Thread:  func() (uint64, bool) { return 1, true },
					Windows: desktopadapter.Factory{}.Build,
					Hooks:   desktopadapter.NewHooks(desktopadapter.Callbacks{}),
				}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			c := closed(func() { got = append(got, "cleaned up") })
			desktopowner.OnCleanup(&c)
			inner.SetRunEventObserver(func(e tauri.RunEvent) {
				if _, ok := e.Runtime.(tauriruntime.RunEventReady); ok {
					if err := desktopowner.ProcessService().Exit(tc.code); err != nil {
						t.Error(err)
					}
				}
			})
			var app core.App = &App{platform: platform{App: inner}}
			func() {
				defer func() {
					if r := recover(); r != nil && r != any(ended{}) {
						panic(r)
					}
				}()
				if tc.runReturn {
					code, err := app.(*App).RunReturn()
					if err != nil || code != int32(tc.code) {
						t.Errorf("RunReturn returned %d, %v", code, err)
					}
				} else if err := app.Run(); err != nil {
					t.Errorf("Run: %v", err)
				}
				got = append(got, "returned")
			}()
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
