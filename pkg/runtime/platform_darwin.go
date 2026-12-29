//go:build !ios

package runtime

// NativeWindowHandles borrows the NSWindow and content NSView. Use them
// on the main thread while the window exists. Do not release them.
type NativeWindowHandles interface {
	NSWindow() (uintptr, error)
	NSView() (uintptr, error)
}
