//go:build gouri_port && ((darwin && !ios) || windows || linux)

package desktopadapter_test

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/runtime"
)

func TestPortPortable(t *testing.T) {
	guitest.Headless(t, "The tagged factory has no native implementation and fails before initialization")
	check := func(want error) {
		t.Helper()
		app, err := runtime.NewApp()
		if app != nil || !errors.Is(err, want) {
			t.Fatalf("got %T, %v, want %v", app, err, want)
		}
	}
	check(runtime.ErrPortUnavailable)
	calls := 0
	_, err := runtime.NewApp(func(*runtime.AppOptions) {
		calls++
		check(runtime.ErrPortOwnerExists)
	})
	if calls != 1 {
		t.Fatal("option calls", calls)
	}
	if !errors.Is(err, runtime.ErrPortUnavailable) {
		t.Fatal(err)
	}
	check(runtime.ErrPortUnavailable)
}
