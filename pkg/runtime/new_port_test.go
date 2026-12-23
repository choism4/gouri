//go:build gouri_port && ((darwin && !ios) || windows || linux)

package runtime_test

import (
	"errors"
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/runtime"
	"testing"
)

func TestPortConstructors(t *testing.T) {
	guitest.Require(t)
	check := func(want error) {
		t.Helper()
		if app, err := runtime.NewApp(); app != nil || !errors.Is(err, want) {
			t.Fatalf("portable: %T %v", app, err)
		}
		if app, err := directConstructor(); app != nil || !errors.Is(err, want) {
			t.Fatalf("direct: %T %v", app, err)
		}
	}
	check(runtime.ErrPortUnavailable)
	_, err := desktopadapter.Construct(func() (bool, error) { check(runtime.ErrPortOwnerExists); return false, runtime.ErrPortUnavailable })
	if !errors.Is(err, runtime.ErrPortUnavailable) {
		t.Fatal(err)
	}
	check(runtime.ErrPortUnavailable)
}
