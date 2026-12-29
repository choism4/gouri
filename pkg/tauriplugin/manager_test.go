//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

func TestPluginManagerHandles(t *testing.T) {
	app := build(t, Store(), FS())
	h, err := gourirt.AppHandleFor(app)
	if err != nil {
		t.Fatal(err)
	}
	view, ok := h.GetWebview("main")
	if !ok {
		t.Fatal("missing webview")
	}
	win, ok := h.GetWebviewWindow("main")
	if !ok {
		t.Fatal("missing window")
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := OpenStore(h, path, StoreManualSave())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, manager := range []Manager{app, h, view, win, view.Window()} {
		other, err := GetStore(manager, path)
		if err != nil || other == nil {
			t.Fatalf("get store from %T: %v", manager, err)
		}
		if err = other.Set("index", i); err != nil {
			t.Fatal(err)
		}
		var index int
		if found, err := s.Get("index", &index); !found || err != nil || index != i {
			t.Fatalf("shared store from %T: %d %v", manager, index, err)
		}
		if _, err = FSScope(manager); err != nil {
			t.Fatal(err)
		}
	}
	var missing *tauri.Window
	if _, err = GetStore(missing, path); !errors.Is(err, ErrNotBuilt) {
		t.Fatal(err)
	}
	if _, err = GetStore(nil, path); !errors.Is(err, ErrNotBuilt) {
		t.Fatal(err)
	}
}
