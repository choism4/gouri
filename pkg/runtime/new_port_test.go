//go:build gouri_port && ((darwin && !ios) || windows || linux)

package runtime_test

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/runtime"
)

func TestPortConstructors(t *testing.T) {
	guitest.Require(t)
	if app, err := directConstructor(); app != nil || !errors.Is(err, runtime.ErrPortUnavailable) {
		t.Fatalf("direct before NewApp: %T %v, want %v", app, err, runtime.ErrPortUnavailable)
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
	if again, err := runtime.NewApp(); again != nil || !errors.Is(err, runtime.ErrPortOwnerExists) {
		t.Fatalf("second portable: %T %v, want %v", again, err, runtime.ErrPortOwnerExists)
	}
	if again, err := directConstructor(); again != nil || !errors.Is(err, runtime.ErrPortOwnerExists) {
		t.Fatalf("direct after NewApp: %T %v, want %v", again, err, runtime.ErrPortOwnerExists)
	}
}
