//go:build darwin

package tray

const (
	nsTrackingMouseEnteredAndExited = uintptr(0x01)
	nsTrackingMouseMoved            = uintptr(0x02)
	nsTrackingActiveAlways          = uintptr(0x80)
	nsTrackingInVisibleRect         = uintptr(0x200)
)
