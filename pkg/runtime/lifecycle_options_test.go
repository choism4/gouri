package runtime

import (
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestLifecycleAppOptionsPopulateConfig(t *testing.T) {
	t.Parallel()

	var cfg AppOptions
	opts := []AppOption{
		WithOnWindowCloseRequested(func(string) bool { return false }),
		WithOnExitRequested(func() bool { return false }),
		WithOnWindowFocusChanged(func(string, bool) {}),
		WithOnWindowResized(func(string, int, int) {}),
		WithOnWindowMoved(func(string, int, int) {}),
		WithOnWindowDestroyed(func(string) {}),
		WithOnWindowLiveResize(func(string, bool) {}),
		WithOnWindowDPIChanged(func(string, float64) {}),
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.OnWindowCloseRequested == nil ||
		cfg.OnExitRequested == nil ||
		cfg.OnWindowFocusChanged == nil ||
		cfg.OnWindowResized == nil ||
		cfg.OnWindowMoved == nil ||
		cfg.OnWindowDestroyed == nil ||
		cfg.OnWindowLiveResize == nil ||
		cfg.OnWindowDPIChanged == nil {
		t.Fatal("expected all individual lifecycle hooks to be populated")
	}

	var cfg2 AppOptions
	WithWindowLifecycleHooks(core.WindowLifecycleHooks{
		OnCloseRequested: func(string) bool { return true },
		OnExitRequested:  func() bool { return true },
		OnFocused:        func(string, bool) {},
		OnResized:        func(string, int, int) {},
		OnMoved:          func(string, int, int) {},
		OnDestroyed:      func(string) {},
		OnLiveResize:     func(string, bool) {},
		OnDPIChanged:     func(string, float64) {},
		OnReopen:         func(bool) bool { return true },
	})(&cfg2)
	if cfg2.OnWindowCloseRequested == nil ||
		cfg2.OnExitRequested == nil ||
		cfg2.OnWindowFocusChanged == nil ||
		cfg2.OnWindowResized == nil ||
		cfg2.OnWindowMoved == nil ||
		cfg2.OnWindowDestroyed == nil ||
		cfg2.OnWindowLiveResize == nil ||
		cfg2.OnWindowDPIChanged == nil ||
		cfg2.OnReopen == nil {
		t.Fatal("expected WithWindowLifecycleHooks to populate all hooks")
	}
}

func TestWithDirectCompositionOption(t *testing.T) {
	t.Parallel()

	var cfg AppOptions
	if cfg.DirectComposition {
		t.Fatal("DirectComposition should default to false")
	}
	WithDirectComposition(true)(&cfg)
	if !cfg.DirectComposition {
		t.Fatal("WithDirectComposition(true) did not enable DirectComposition")
	}
	WithDirectComposition(false)(&cfg)
	if cfg.DirectComposition {
		t.Fatal("WithDirectComposition(false) did not disable DirectComposition")
	}
}
