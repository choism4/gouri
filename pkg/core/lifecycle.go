package core

// WindowLifecycleHooks groups cross-platform window and application lifecycle
// callbacks supported across Darwin, Windows, and Linux runtimes.
//
// Callbacks that return bool are vetoable: returning false cancels the action
// (e.g. prevents a window from closing or defers application exit), while
// returning true allows it to proceed.
type WindowLifecycleHooks struct {
	OnResized func(label string, width, height int)
	// OnMoved reports the outer position in physical pixels, including negative coordinates.
	OnMoved          func(label string, x, y int)
	OnFocused        func(label string, focused bool)
	OnCloseRequested func(label string) bool
	OnDestroyed      func(label string)
	OnLiveResize     func(label string, resizing bool)
	OnDPIChanged     func(label string, scaleFactor float64)
	OnExitRequested  func() bool
	OnReopen         func(hasVisibleWindows bool) bool
}

// WindowLifecycleHookSetter installs a batch of cross-platform lifecycle hooks
// on a runtime App.
type WindowLifecycleHookSetter interface {
	SetWindowLifecycleHooks(hooks WindowLifecycleHooks)
}
