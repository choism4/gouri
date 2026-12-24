package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// nativeView is a view of the app itself that lies with the webview, as the
// picture of a video player does. The page says where, in CSS pixels, and says
// it again whenever its layout changes. src-tauri/src/native_view.rs is the other
// half: the view is the same there, only the way to the window differs.
type nativeView struct {
	Name string `json:"name"`
	// Mode is "above" the webview and takes clicks, "through" is above it and
	// lets them pass, "below" lies under it, and "beside" takes the Leave
	// logical pixels at the right edge that the webview gives up.
	Mode  string  `json:"mode"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Inner float64 `json:"inner"` // height of the viewport
	Leave float64 `json:"leave"`
}

func (v nativeView) check() error {
	switch v.Mode {
	case "above", "through", "below", "beside":
		return nil
	}
	return fmt.Errorf("unknown mode %q", v.Mode)
}

// viewKey names a native view in its window.
type viewKey struct{ label, name string }

func (k viewKey) data() map[string]any { return map[string]any{"label": k.label, "name": k.name} }

// Reported by the view itself: a press that reached it, and that it left its window.
func viewPressed(k viewKey) { host("native-view-down", k.data()) }
func viewGone(k viewKey)    { host("native-view-gone", k.data()) }

// viewColors are red, green and blue. The runner looks for them on the screen.
var viewColors = map[string][3]uint8{
	"above": {0x20, 0x60, 0xe0}, "through": {0xe0, 0x80, 0x20}, "below": {0x20, 0xa0, 0x40}, "beside": {0xa0, 0x30, 0xc0},
}

// nativeHost is what an application gets from Gouri to host a native view.
type nativeHost interface {
	core.NativeWindowController
	core.NativeChildHost
	core.MainThreadDispatcher
}

func bindNativeView(router *ipc.Router, app core.App) {
	router.Bind("native_view", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var v nativeView
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		if err := v.check(); err != nil {
			return nil, err
		}
		h, ok := app.(nativeHost)
		if !ok {
			return nil, errors.New("the runtime hosts no native views")
		}
		var clicks string
		err := errors.New("the main thread did not run the call")
		h.DispatchMainSync(func() { clicks, err = placeNativeView(h, viewKey{ipc.WindowLabelFromContext(ctx), v.Name}, v) })
		if err != nil {
			return nil, err
		}
		return map[string]any{"clicks": clicks}, nil
	})
}
