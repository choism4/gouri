//go:build !android

package runtime

// NativeWindowHandles borrows a GtkApplicationWindow and its default GtkBox.
// Use them on the UI thread while the window exists. Do not unref them.
type NativeWindowHandles interface {
	GTKWindow() (uintptr, error)
	DefaultVBox() (uintptr, error)
}
