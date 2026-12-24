//go:build (darwin && !ios) || windows || (linux && !android)

package runtime_test

import (
	"errors"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/runtime"
)

// The constructors of pkg/runtime and of the package of the system share the process.
func TestPortConstructors(t *testing.T) {
	guitest.Require(t)
	if goruntime.GOOS == "windows" { // the option does nothing elsewhere; the process is free again afterwards
		app, err := runtime.NewApp(runtime.WithDirectComposition(true))
		if app != nil || !errors.Is(err, runtime.ErrPortUnavailable) || !strings.Contains(err.Error(), "WithDirectComposition") {
			t.Fatalf("with DirectComposition: %T %v", app, err)
		}
	}
	calls := 0
	app, err := runtime.NewApp(func(*runtime.AppOptions) {
		calls++
		if inner, err := runtime.NewApp(); inner != nil || !errors.Is(err, runtime.ErrPortOwnerExists) {
			t.Fatalf("reentrant portable: %T %v, want %v", inner, err, runtime.ErrPortOwnerExists)
		}
		if inner, err := directConstructor(); inner != nil || !errors.Is(err, runtime.ErrPortOwnerExists) {
			t.Fatalf("reentrant direct: %T %v, want %v", inner, err, runtime.ErrPortOwnerExists)
		}
	})
	if calls != 1 {
		t.Fatal("option calls", calls)
	}
	if err != nil || app == nil {
		t.Fatalf("portable NewApp: %T %v", app, err)
	}
	if _, ok := app.(*desktopApp); !ok {
		t.Fatalf("NewApp made a %T, applications expect the App of the package of the system", app)
	}
	if again, err := runtime.NewApp(); again != nil || !errors.Is(err, runtime.ErrPortOwnerExists) {
		t.Fatalf("second portable: %T %v, want %v", again, err, runtime.ErrPortOwnerExists)
	}
	if again, err := directConstructor(); again != nil || !errors.Is(err, runtime.ErrPortOwnerExists) {
		t.Fatalf("direct after NewApp: %T %v, want %v", again, err, runtime.ErrPortOwnerExists)
	}
}
