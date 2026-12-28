//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"errors"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/pkg/core"
)

func TestSetupAroundConfiguredWindows(t *testing.T) {
	failure := errors.New("setup failed")
	for _, tc := range []struct {
		name       string
		fail       bool
		configured bool
	}{
		{"both", false, true},
		{"setup only", false, false},
		{"setup error", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desktopowner.ReleaseForTest(t)
			var steps []string
			app := &App{}
			fake := &runtimetest.Fake{}
			off := false
			cfg := core.Config{ProductName: "Setup", Identifier: "org.example.setup", Version: "1.0.0"}
			cfg.App.TauriWindowDefaults = true
			if tc.configured {
				cfg.App.Windows = []core.WindowOptions{{Label: "auto", Visible: &off}}
			}
			panel := core.WindowOptions{Label: "panel", Create: &off, Visible: &off}
			cfg.App.Windows = append(cfg.App.Windows, panel)
			WithSetup(func(core.App) error { t.Error("previous hook survived"); return nil })(app)
			WithSetup(func(got core.App) error {
				steps = append(steps, "setup")
				if got != app {
					t.Error("received different app")
				}
				if _, ok := app.WindowByLabel("auto"); ok != tc.configured {
					t.Error("configured windows were not ready")
				}
				if _, ok := app.WindowByLabel("panel"); ok {
					t.Error("created a deferred window early")
				}
				if tc.fail {
					return failure
				}
				_, err := got.CreateWindow(panel)
				return err
			})(app)
			inner, err := desktopadapter.New(func() (desktopadapter.Options, error) {
				return desktopadapter.Options{
					Runtime: fake,
					Builder: func(tauriruntime.RuntimeType) *tauri.Builder { return tauri.AdapterBuilderForTest(fake) },
					Thread:  func() (uint64, bool) { return 1, true },
					Windows: desktopadapter.Factory{}.Build,
					Hooks:   desktopadapter.NewHooks(desktopadapter.Callbacks{}),
					Connect: []func(*tauri.Builder, *tauri.Context, desktopadapter.Application) (*tauri.Builder, error){app.connectSetup},
				}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			app.platform = platform{App: inner}
			if err := app.Configure(cfg); err != nil {
				t.Fatal(err)
			}
			inner.SetRunEventObserver(func(e tauri.RunEvent) {
				if _, ok := e.Runtime.(tauriruntime.RunEventReady); ok {
					steps = append(steps, "ready")
					if _, ok := app.WindowByLabel("panel"); !ok {
						t.Error("setup window was not ready")
					}
					app.Quit()
				}
			})
			err = app.Run()
			if tc.fail {
				if !errors.Is(err, failure) || !slices.Equal(steps, []string{"setup"}) {
					t.Fatalf("setup error %v, steps %v", err, steps)
				}
			} else if err != nil || !slices.Equal(steps, []string{"setup", "ready"}) {
				t.Fatalf("start error %v, steps %v", err, steps)
			}
		})
	}
}
