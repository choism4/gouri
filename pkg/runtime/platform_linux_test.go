//go:build !android

package runtime

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
)

func TestTransientForRawWindow(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h := appHandle{app.Handle()}
	invalid, err := NewWindowBuilder(h, "plain").TransientForRaw(0).BuildOptional()
	var e *tauri.Error
	if invalid != nil || !errors.As(err, &e) || e.Kind != tauri.ErrKindInvalidWindowHandle {
		t.Fatalf("missing handle: window %v, err %v", invalid, err)
	}
	if _, ok := h.GetWindow("plain"); ok {
		t.Fatal("invalid parent registered a window")
	}
	if _, err := NewWindowBuilder(h, "plain").TransientForRaw(15).TransientForRaw(16).Build(); err != nil {
		t.Fatal(err)
	}
}
