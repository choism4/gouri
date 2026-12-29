package runtime

import "github.com/choism4/gouri/internal/port/tauri"

// NativeWindowHandles borrows the HWND of this window. Use the handle
// on the UI thread while the window exists. The runtime owns the window.
type NativeWindowHandles interface {
	HWND() (uintptr, error)
}

// OwnerRaw sets the native HWND that owns this top-level window.
// Keep the handle valid until Build returns. Use only trusted native handles.
func (b *WindowBuilder) OwnerRaw(owner uintptr) *WindowBuilder {
	return b.edit(func(w *tauri.WindowBuilder) *tauri.WindowBuilder { return w.OwnerRaw(owner) })
}

// ParentRaw creates a child window in the given HWND.
// Keep the handle valid until Build returns. Use only trusted native handles.
func (b *WindowBuilder) ParentRaw(parent uintptr) *WindowBuilder {
	return b.edit(func(w *tauri.WindowBuilder) *tauri.WindowBuilder { return w.ParentRaw(parent) })
}
