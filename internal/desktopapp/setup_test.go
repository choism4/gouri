//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func TestSetupReceivesTheConfiguredApp(t *testing.T) {
	failure := errors.New("setup failed")
	app := &App{}
	WithSetup(func(core.App) error { t.Error("previous hook survived"); return nil })(app)
	WithSetup(func(got core.App) error {
		if got != app {
			t.Error("received a different application")
		}
		return failure
	})(app)
	if err := app.set.setup(); !errors.Is(err, failure) {
		t.Errorf("setup error %v", err)
	}
	WithSetup(nil)(app)
	if app.set.setup != nil {
		t.Fatal("setup callback survived reset")
	}
}

func TestDesktopOwnerForManager(t *testing.T) {
	if FromManager(nil) != nil {
		t.Error("missing manager returned an app")
	}
	for _, owner := range []*App{nil, {}, {}} {
		b := tauri.AdapterBuilderForTest(&runtimetest.Fake{})
		if owner != nil {
			WithState(desktopOwner{owner})(owner)
			var err error
			b, err = owner.set.states[0](b)
			if err != nil {
				t.Fatal(err)
			}
		}
		app, err := b.Build(&tauri.Context{HostCreatesWindows: true})
		if err != nil {
			t.Fatal(err)
		}
		defer app.Close()
		pair, err := tauri.NewWebviewWindowBuilder(app.Handle(), "editor", tauriutils.DefaultWebviewUrl()).Build()
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []tauri.Manager{app.Handle(), pair, pair.Window, pair.Webview} {
			got := FromManager(m)
			if (owner == nil && got != nil) || (owner != nil && got != owner) {
				t.Errorf("manager %T resolved owner %p, want %p", m, got, owner)
			}
		}
	}
}
