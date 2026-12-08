package windows

// Non-client hit-test codes for the window borders.
const (
	htLeft        = 10
	htRight       = 11
	htTop         = 12
	htTopLeft     = 13
	htTopRight    = 14
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17
)

// ResizeHitTest maps a Tauri ResizeDirection to the border hit-test code tao
// posts with WM_NCLBUTTONDOWN (tao ResizeDirection::to_win32).
func ResizeHitTest(direction string) (uintptr, bool) {
	switch direction {
	case "East":
		return htRight, true
	case "North":
		return htTop, true
	case "NorthEast":
		return htTopRight, true
	case "NorthWest":
		return htTopLeft, true
	case "South":
		return htBottom, true
	case "SouthEast":
		return htBottomRight, true
	case "SouthWest":
		return htBottomLeft, true
	case "West":
		return htLeft, true
	}
	return 0, false
}
