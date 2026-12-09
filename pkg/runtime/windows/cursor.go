package windows

// Standard cursor resource ids (IDC_*).
const (
	idcIBeam       = 32513
	idcWait        = 32514
	idcCross       = 32515
	idcSizeNWSE    = 32642
	idcSizeNESW    = 32643
	idcSizeWE      = 32644
	idcSizeNS      = 32645
	idcSizeAll     = 32646
	idcNo          = 32648
	idcHand        = 32649
	idcAppStarting = 32650
	idcHelp        = 32651
)

// CursorResource maps a Tauri CursorIcon to the IDC_* cursor tao loads
// (tao CursorIcon::to_windows_cursor). Icons without a Windows cursor use
// the arrow, as tao does; ok is false only for a name that is not a
// CursorIcon.
func CursorResource(icon string) (idc uintptr, ok bool) {
	switch icon {
	case "default", "arrow":
		return IDC_ARROW, true
	case "hand":
		return idcHand, true
	case "crosshair":
		return idcCross, true
	case "text", "verticalText":
		return idcIBeam, true
	case "notAllowed", "noDrop":
		return idcNo, true
	case "grab", "grabbing", "move", "allScroll":
		return idcSizeAll, true
	case "eResize", "wResize", "ewResize", "colResize":
		return idcSizeWE, true
	case "nResize", "sResize", "nsResize", "rowResize":
		return idcSizeNS, true
	case "neResize", "swResize", "neswResize":
		return idcSizeNESW, true
	case "nwResize", "seResize", "nwseResize":
		return idcSizeNWSE, true
	case "wait":
		return idcWait, true
	case "progress":
		return idcAppStarting, true
	case "help":
		return idcHelp, true
	case "contextMenu", "cell", "alias", "copy", "zoomIn", "zoomOut":
		return IDC_ARROW, true
	}
	return 0, false
}
