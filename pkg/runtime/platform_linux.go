//go:build !android

package runtime

import "github.com/choism4/gouri/internal/port/tauri"

// NativeWindowHandles borrows a GtkApplicationWindow and its default GtkBox.
// Use them on the UI thread while the window exists. Do not unref them.
type NativeWindowHandles interface {
	GTKWindow() (uintptr, error)
	DefaultVBox() (uintptr, error)
}

// TransientForRaw uses a borrowed GtkWindow as the transient parent.
// Keep the handle valid until Build returns. Use only trusted native handles.
func (b *WindowBuilder) TransientForRaw(parent uintptr) *WindowBuilder {
	return b.tryEdit(func(_ tauri.Manager, w *tauri.WindowBuilder) (*tauri.WindowBuilder, error) {
		if parent == 0 {
			return nil, &tauri.Error{Kind: tauri.ErrKindInvalidWindowHandle}
		}
		return w.TransientForRaw(parent), nil
	})
}
