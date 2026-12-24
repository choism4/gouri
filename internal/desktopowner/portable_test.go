//go:build gouri_port && ((darwin && !ios) || windows || linux)

package desktopowner_test

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/runtime"
)

func TestPortPortable(t *testing.T) {
	guitest.Headless(t, "The tagged factory owns the process while initializing and returns the port app")
	calls := 0
	app, err := runtime.NewApp(func(*runtime.AppOptions) {
		calls++
		if inner, err := runtime.NewApp(); inner != nil || !errors.Is(err, runtime.ErrPortOwnerExists) {
			t.Fatalf("reentrant got %T, %v, want %v", inner, err, runtime.ErrPortOwnerExists)
		}
	})
	if calls != 1 {
		t.Fatal("option calls", calls)
	}
	if err != nil || app == nil {
		t.Fatalf("got %T, %v, want non-nil app", app, err)
	}
	if again, err := runtime.NewApp(); again != nil || !errors.Is(err, runtime.ErrPortOwnerExists) {
		t.Fatalf("second got %T, %v, want %v", again, err, runtime.ErrPortOwnerExists)
	}
}
