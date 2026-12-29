package runtime

// NativeWindowHandles borrows the HWND of this window. Use the handle
// on the UI thread while the window exists. The runtime owns the window.
type NativeWindowHandles interface {
	HWND() (uintptr, error)
}
