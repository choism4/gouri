//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"errors"
	"testing"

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
