// AppKit boundary for the TaoView input callbacks. All calls are synchronous,
// on the main thread. Window returns +1. Key borrows the callback's NSEvent.
package macos

type viewSystem interface {
	Key(ID) KeyEventSource
	IsRepeat(event ID) bool
	Interpret(view, event ID)
	DiscardMarkedText(view ID)
	Window(view ID) ID
	IsFirstResponder(window, view ID) bool
	SelectKeyView(window, view ID, back bool)
	Location(view, event ID) NSPoint
	PressedButtons() uint
	ButtonNumber(event ID) int
	Scrolling(event ID) (x, y float64, precise bool)
	Phase(event ID) uint
	Pressure(event ID) (float32, int64)
}

var input viewSystem
