package plugin

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

type captureCreateController struct {
	got []core.WindowOptions
}

func (c *captureCreateController) WindowExists(string) bool            { return false }
func (c *captureCreateController) SetWindowTitle(string, string) error { return nil }
func (c *captureCreateController) ShowWindow(string) error             { return nil }
func (c *captureCreateController) HideWindow(string) error             { return nil }
func (c *captureCreateController) CloseWindow(string) error            { return nil }
func (c *captureCreateController) CreateWindow(opts core.WindowOptions) (core.Window, error) {
	c.got = append(c.got, opts)
	return nil, nil
}

// new WebviewWindow(label, { dragDropEnabled }) must reach the runtime (Tauri
// WebviewWindowBuilder::drag_and_drop / dragDropEnabled), defaulting to enabled.
func TestWindowCreatePassesDragDropEnabled(t *testing.T) {
	ctrl := &captureCreateController{}
	p := NewWindowPlugin(WithWindowPluginController(ctrl))
	for _, payload := range []string{
		`{"label":"off","dragDropEnabled":false}`,
		`{"label":"on","dragDropEnabled":true}`,
		`{"label":"default"}`,
	} {
		if _, err := p.handleCreate(context.Background(), json.RawMessage(payload)); err != nil {
			t.Fatalf("create %s: %v", payload, err)
		}
	}
	want := map[string]bool{"off": false, "on": true, "default": true}
	if len(ctrl.got) != 3 {
		t.Fatalf("created %d windows, want 3", len(ctrl.got))
	}
	for _, o := range ctrl.got {
		if o.IsDragDropEnabled() != want[o.Label] {
			t.Errorf("window %q IsDragDropEnabled = %v, want %v", o.Label, o.IsDragDropEnabled(), want[o.Label])
		}
	}
	if ctrl.got[2].DragDropEnabled != nil {
		t.Errorf("unset dragDropEnabled should stay nil, got %v", *ctrl.got[2].DragDropEnabled)
	}
}
