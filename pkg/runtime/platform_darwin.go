//go:build !ios

package runtime

import "github.com/choism4/gouri/internal/port/tauri"

// NativeWindowHandles borrows the NSWindow and content NSView. Use them
// on the main thread while the window exists. Do not release them.
type NativeWindowHandles interface {
	NSWindow() (uintptr, error)
	NSView() (uintptr, error)
}

// ParentRaw adds the new window as a child of the given NSWindow.
// Keep the handle valid until Build returns. Use only trusted native handles.
func (b *WindowBuilder) ParentRaw(parent uintptr) *WindowBuilder {
	return b.edit(func(w *tauri.WindowBuilder) *tauri.WindowBuilder { return w.ParentRaw(parent) })
}
