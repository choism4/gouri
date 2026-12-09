package windows

// WebView2Color packs a COREWEBVIEW2_COLOR ({A, R, G, B} bytes) for a call
// by value. WebView2 only accepts alpha 0 or 255, so any non-zero alpha is
// opaque, as wry does.
func WebView2Color(rgba [4]uint8) uint32 {
	a := rgba[3]
	if a != 0 {
		a = 255
	}
	return uint32(a) | uint32(rgba[0])<<8 | uint32(rgba[1])<<16 | uint32(rgba[2])<<24
}

// ColorRef packs a COLORREF (0x00BBGGRR); Win32 window backgrounds have no
// alpha, as Tauri documents.
func ColorRef(rgba [4]uint8) uint32 {
	return uint32(rgba[0]) | uint32(rgba[1])<<8 | uint32(rgba[2])<<16
}
