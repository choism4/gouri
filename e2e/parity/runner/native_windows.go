//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// The Windows half of the parity ruler: everything is read from this process
// through user32/dwmapi, so the app under test is never asked about itself.

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	dwmapi = syscall.NewLazyDLL("dwmapi.dll")
	shell  = syscall.NewLazyDLL("shell32.dll")

	pEnumWindows        = user32.NewProc("EnumWindows")
	pEnumChildWindows   = user32.NewProc("EnumChildWindows")
	pGetWindowThreadPID = user32.NewProc("GetWindowThreadProcessId")
	pGetClassNameW      = user32.NewProc("GetClassNameW")
	pGetWindowTextW     = user32.NewProc("GetWindowTextW")
	pGetWindowLongPtrW  = user32.NewProc("GetWindowLongPtrW")
	pGetClassLongPtrW   = user32.NewProc("GetClassLongPtrW")
	pIsWindowVisible    = user32.NewProc("IsWindowVisible")
	pIsIconic           = user32.NewProc("IsIconic")
	pIsZoomed           = user32.NewProc("IsZoomed")
	pIsWindowEnabled    = user32.NewProc("IsWindowEnabled")
	pGetWindowRect      = user32.NewProc("GetWindowRect")
	pGetClientRect      = user32.NewProc("GetClientRect")
	pClientToScreen     = user32.NewProc("ClientToScreen")
	pGetDpiForWindow    = user32.NewProc("GetDpiForWindow")
	pGetWindowDpiCtx    = user32.NewProc("GetWindowDpiAwarenessContext")
	pAreDpiCtxEqual     = user32.NewProc("AreDpiAwarenessContextsEqual")
	pWindowFromPoint    = user32.NewProc("WindowFromPoint")
	pIsChild            = user32.NewProc("IsChild")
	pGetAncestor        = user32.NewProc("GetAncestor")
	pGetForeground      = user32.NewProc("GetForegroundWindow")
	pSendMessageTimeout = user32.NewProc("SendMessageTimeoutW")
	pGetPropW           = user32.NewProc("GetPropW")
	pGetMenu            = user32.NewProc("GetMenu")
	pGetSystemMenu      = user32.NewProc("GetSystemMenu")
	pGetMenuState       = user32.NewProc("GetMenuState")
	pGetCursorInfo      = user32.NewProc("GetCursorInfo")
	pLoadCursorW        = user32.NewProc("LoadCursorW")
	pDrawIconEx         = user32.NewProc("DrawIconEx")
	pGetDC              = user32.NewProc("GetDC")
	pReleaseDC          = user32.NewProc("ReleaseDC")
	pGetSystemMetrics   = user32.NewProc("GetSystemMetrics")
	pSetWinEventHook    = user32.NewProc("SetWinEventHook")
	pUnhookWinEvent     = user32.NewProc("UnhookWinEvent")
	pGetMessageW        = user32.NewProc("GetMessageW")
	pPostThreadMessageW = user32.NewProc("PostThreadMessageW")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pBitBlt             = gdi32.NewProc("BitBlt")

	pDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
	pNotifyIconGetRect     = shell.NewProc("Shell_NotifyIconGetRect")

	pGetCurrentThreadID = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId")
)

type winRect struct{ L, T, R, B int32 }
type winPoint struct{ X, Y int32 }

func (r winRect) list() []any {
	return []any{float64(r.L), float64(r.T), float64(r.R - r.L), float64(r.B - r.T)}
}

// call must keep every &x passed as a uintptr alive and in place: without the
// directive the variable could stay on the goroutine stack, which moves when a
// callback grows it, and the OS would write into freed memory.
//
//go:uintptrescapes
func call(p *syscall.LazyProc, args ...uintptr) uintptr {
	r, _, _ := p.Call(args...)
	return r
}

func intArg(v int32) uintptr { return uintptr(v) }

// enumState collects handles for the enumeration callbacks. syscall.NewCallback
// slots are never freed, so there is one callback for the whole process.
var (
	enumMu   sync.Mutex
	enumList []uintptr
	enumProc = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		enumList = append(enumList, hwnd)
		return 1
	})
)

func enumerate(parent uintptr) []uintptr {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumList = nil
	if parent == 0 {
		call(pEnumWindows, enumProc, 0)
	} else {
		call(pEnumChildWindows, parent, enumProc, 0)
	}
	return enumList
}

func windowPID(hwnd uintptr) uint32 {
	var pid uint32
	call(pGetWindowThreadPID, hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func windowText(p *syscall.LazyProc, hwnd uintptr) string {
	var buf [512]uint16
	call(p, hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:])
}

//go:uintptrescapes
func sendTimeout(hwnd uintptr, msg uint32, w, l uintptr) (uintptr, bool) {
	var result uintptr
	const abortIfHung = 0x0002
	ok := call(pSendMessageTimeout, hwnd, uintptr(msg), w, l, abortIfHung, 2000, uintptr(unsafe.Pointer(&result)))
	return result, ok != 0
}

type styleFlag struct {
	bit  uint32
	name string
}

var styleFlags = []styleFlag{
	{0x80000000, "POPUP"}, {0x40000000, "CHILD"}, {0x20000000, "MINIMIZE"}, {0x10000000, "VISIBLE"},
	{0x08000000, "DISABLED"}, {0x04000000, "CLIPSIBLINGS"}, {0x02000000, "CLIPCHILDREN"}, {0x01000000, "MAXIMIZE"},
	{0x00800000, "BORDER"}, {0x00400000, "DLGFRAME"}, {0x00080000, "SYSMENU"}, {0x00040000, "THICKFRAME"},
	{0x00020000, "MINIMIZEBOX"}, {0x00010000, "MAXIMIZEBOX"},
}

var exStyleFlags = []styleFlag{
	{0x00000001, "DLGMODALFRAME"}, {0x00000008, "TOPMOST"}, {0x00000010, "ACCEPTFILES"}, {0x00000020, "TRANSPARENT"},
	{0x00000080, "TOOLWINDOW"}, {0x00000100, "WINDOWEDGE"}, {0x00000200, "CLIENTEDGE"}, {0x00020000, "STATICEDGE"},
	{0x00040000, "APPWINDOW"}, {0x00080000, "LAYERED"}, {0x00200000, "NOREDIRECTIONBITMAP"}, {0x02000000, "COMPOSITED"},
	{0x08000000, "NOACTIVATE"},
}

// flags gives each style bit its own key, so one wrong bit is one difference.
func flags(v uint32, names []styleFlag) map[string]any {
	out := map[string]any{}
	for _, f := range names {
		out[f.name] = v&f.bit != 0
	}
	return out
}

func rectOf(p *syscall.LazyProc, hwnd uintptr) winRect {
	var r winRect
	call(p, hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}

func clientOnScreen(hwnd uintptr) winRect {
	r := rectOf(pGetClientRect, hwnd)
	var p winPoint
	call(pClientToScreen, hwnd, uintptr(unsafe.Pointer(&p)))
	return winRect{p.X, p.Y, p.X + r.R, p.Y + r.B}
}

func dwmValue(hwnd uintptr, attr uint32) any {
	var v uint32
	if hr := call(pDwmGetWindowAttribute, hwnd, uintptr(attr), uintptr(unsafe.Pointer(&v)), 4); hr != 0 {
		return "unavailable"
	}
	return float64(v)
}

func dwmRect(hwnd uintptr, attr uint32) (winRect, bool) {
	var r winRect
	hr := call(pDwmGetWindowAttribute, hwnd, uintptr(attr), uintptr(unsafe.Pointer(&r)), 16)
	return r, hr == 0
}

var hitNames = map[int32]string{
	-2: "TRANSPARENT?", -1: "TRANSPARENT", 0: "NOWHERE", 1: "CLIENT", 2: "CAPTION", 3: "SYSMENU", 8: "MINBUTTON",
	9: "MAXBUTTON", 10: "LEFT", 11: "RIGHT", 12: "TOP", 13: "TOPLEFT", 14: "TOPRIGHT", 15: "BOTTOM",
	16: "BOTTOMLEFT", 17: "BOTTOMRIGHT", 18: "BORDER", 20: "CLOSE",
}

func hitTest(hwnd uintptr, x, y int32) string {
	r, ok := sendTimeout(hwnd, 0x0084, 0, uintptr(uint32(uint16(int16(x)))|uint32(uint16(int16(y)))<<16))
	if !ok {
		return "timeout"
	}
	if n := hitNames[int32(r)]; n != "" {
		return n
	}
	return fmt.Sprint(int32(r))
}

// hits asks the window what each part of its frame is, which is what decides
// where the user can drag, resize and find the caption buttons.
func hits(hwnd uintptr) map[string]any {
	r := rectOf(pGetWindowRect, hwnd)
	if ext, ok := dwmRect(hwnd, 9); ok { // DWMWA_EXTENDED_FRAME_BOUNDS: without the invisible border
		r = ext
	}
	mx, my := (r.L+r.R)/2, (r.T+r.B)/2
	out := map[string]any{
		"caption": hitTest(hwnd, mx, r.T+15), "topEdge": hitTest(hwnd, mx, r.T+1), "bottomEdge": hitTest(hwnd, mx, r.B+2),
		"leftEdge": hitTest(hwnd, r.L-3, my), "rightEdge": hitTest(hwnd, r.R+2, my),
		"topLeft": hitTest(hwnd, r.L-1, r.T+1), "topRight": hitTest(hwnd, r.R, r.T+1),
		"bottomLeft": hitTest(hwnd, r.L-1, r.B+1), "bottomRight": hitTest(hwnd, r.R, r.B+1),
		"center": hitTest(hwnd, mx, my), "icon": hitTest(hwnd, r.L+14, r.T+15),
	}
	for name, p := range captionButtons(hwnd, r) {
		out[name+"Button"] = float64(r.R) - p.X // distance from the right edge
	}
	return out
}

// captionButtons finds the caption buttons the window claims to have by asking
// it what every fourth pixel of its caption is. The answers follow the classic
// button width, not the wider buttons the compositor draws and hit-tests: they
// are compared, but captionPoint is where to click.
func captionButtons(hwnd uintptr, frame winRect) map[string]point {
	names := map[string]string{"CLOSE": "close", "MAXBUTTON": "maximize", "MINBUTTON": "minimize"}
	from, to := map[string]int32{}, map[string]int32{}
	y := frame.T + 15
	for x := frame.R - 4; x > frame.R-240 && x > frame.L; x -= 4 {
		name := names[hitTest(hwnd, x, y)]
		if name == "" {
			continue
		}
		if _, ok := to[name]; !ok {
			to[name] = x
		}
		from[name] = x
	}
	out := map[string]point{}
	for name := range from {
		out[name] = point{float64(from[name]+to[name]) / 2, float64(y)}
	}
	return out
}

// captionPoint is the centre of the drawn button at slot from the right edge.
func captionPoint(hwnd uintptr, frame winRect, slot float64) point {
	scale := float64(call(pGetDpiForWindow, hwnd)) / 96
	return point{float64(frame.R) - (slot+0.5)*46*scale, float64(frame.T) + 15*scale}
}

type bitmapInfoHeader struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	imageSize     uint32
	xppm, yppm    int32
	used, imp     uint32
	_             uint32
}

// dib runs draw on a 32-bit top-down memory bitmap and returns its pixels, four bytes each.
func dib(w, h int32, draw func(dc uintptr)) []byte {
	dc := call(pCreateCompatibleDC, 0)
	defer call(pDeleteDC, dc)
	hdr := bitmapInfoHeader{size: 40, width: w, height: -h, planes: 1, bits: 32}
	var bits unsafe.Pointer
	bmp := call(pCreateDIBSection, dc, uintptr(unsafe.Pointer(&hdr)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return nil
	}
	defer call(pDeleteObject, bmp)
	old := call(pSelectObject, dc, bmp)
	defer call(pSelectObject, dc, old)
	draw(dc)
	return append([]byte(nil), unsafe.Slice((*byte)(bits), int(w)*int(h)*4)...)
}

// iconFingerprint is the icon as an 8x8 grid of 4-bit colours, like the macOS probe's.
func iconFingerprint(icon uintptr) string {
	if icon == 0 {
		return "none"
	}
	px := dib(32, 32, func(dc uintptr) { call(pDrawIconEx, dc, 0, 0, icon, 32, 32, 0, 0, 3) })
	if px == nil {
		return "unreadable"
	}
	var b strings.Builder
	for gy := 0; gy < 8; gy++ {
		for gx := 0; gx < 8; gx++ {
			for c := 0; c < 4; c++ {
				sum := 0
				for y := 0; y < 4; y++ {
					for x := 0; x < 4; x++ {
						sum += int(px[((gy*4+y)*32+gx*4+x)*4+c])
					}
				}
				fmt.Fprintf(&b, "%x", (sum/16)>>4)
			}
		}
	}
	return b.String()
}

var cursorNames = map[uintptr]string{
	32512: "arrow", 32513: "ibeam", 32514: "wait", 32515: "cross", 32642: "sizenwse", 32643: "sizenesw",
	32644: "sizewe", 32645: "sizens", 32646: "sizeall", 32648: "no", 32649: "hand", 32650: "appstarting",
}

func cursorName(pid uint32) string {
	var ci struct {
		size   uint32
		flags  uint32
		cursor uintptr
		pos    winPoint
	}
	ci.size = uint32(unsafe.Sizeof(ci))
	if call(pGetCursorInfo, uintptr(unsafe.Pointer(&ci))) == 0 {
		return "unavailable"
	}
	if ci.flags == 0 {
		return "hidden"
	}
	// Over another process's window the cursor is that window's choice.
	under := call(pWindowFromPoint, uintptr(uint32(ci.pos.X))|uintptr(uint32(ci.pos.Y))<<32)
	if windowPID(call(pGetAncestor, under, 2)) != pid {
		return "outside"
	}
	for id, name := range cursorNames {
		if call(pLoadCursorW, 0, id) == ci.cursor {
			return name
		}
	}
	return "custom:" + iconFingerprint(ci.cursor)
}

func hasDropTarget(hwnd uintptr) bool {
	name, _ := syscall.UTF16PtrFromString("OleDropTargetInterface")
	return call(pGetPropW, hwnd, uintptr(unsafe.Pointer(name))) != 0
}

func windowFacts(hwnd uintptr, pid uint32) map[string]any {
	const gwlStyle, gwlExStyle, gwlOwner = -16, -20, -8
	style := uint32(call(pGetWindowLongPtrW, hwnd, intArg(gwlStyle)))
	ex := uint32(call(pGetWindowLongPtrW, hwnd, intArg(gwlExStyle)))
	outer, client := rectOf(pGetWindowRect, hwnd), clientOnScreen(hwnd)
	f := map[string]any{
		"class": windowText(pGetClassNameW, hwnd), "title": windowText(pGetWindowTextW, hwnd),
		"style": flags(style, styleFlags), "exStyle": flags(ex, exStyleFlags),
		"visible": call(pIsWindowVisible, hwnd) != 0, "minimized": call(pIsIconic, hwnd) != 0,
		"maximized": call(pIsZoomed, hwnd) != 0, "enabled": call(pIsWindowEnabled, hwnd) != 0,
		"foreground": call(pGetForeground) == hwnd, "hasOwner": call(pGetWindowLongPtrW, hwnd, intArg(gwlOwner)) != 0,
		"outer": outer.list(), "client": client.list(), "dpi": float64(call(pGetDpiForWindow, hwnd)),
		"perMonitorV2": call(pAreDpiCtxEqual, call(pGetWindowDpiCtx, hwnd), ^uintptr(3)) != 0,
		"darkTitleBar": dwmValue(hwnd, 20), "cloaked": dwmValue(hwnd, 14), "ncRendering": dwmValue(hwnd, 1),
		"dropTarget": hasDropTarget(hwnd), "menuBar": call(pGetMenu, hwnd) != 0,
	}
	if ext, ok := dwmRect(hwnd, 9); ok {
		f["frame"] = ext.list()
	}
	// WM_GETICON asks the window; the class icon is the fallback the shell uses.
	icons := map[string]any{}
	for name, kind := range map[string]uintptr{"small": 0, "big": 1, "small2": 2} {
		h, _ := sendTimeout(hwnd, 0x007F, kind, 0)
		icons[name] = iconFingerprint(h)
	}
	icons["class"] = iconFingerprint(call(pGetClassLongPtrW, hwnd, intArg(-14)))
	icons["classSmall"] = iconFingerprint(call(pGetClassLongPtrW, hwnd, intArg(-34)))
	f["icon"] = icons

	menu := map[string]any{}
	if sys := call(pGetSystemMenu, hwnd, 0); sys != 0 {
		for name, id := range map[string]uintptr{"size": 0xF000, "move": 0xF010, "minimize": 0xF020, "maximize": 0xF030, "close": 0xF060, "restore": 0xF120} {
			state := uint32(call(pGetMenuState, sys, id, 0))
			switch {
			case state == 0xFFFFFFFF:
				menu[name] = "absent"
			case state&3 != 0:
				menu[name] = "disabled"
			default:
				menu[name] = "enabled"
			}
		}
	}
	f["systemMenu"] = menu
	if call(pIsWindowVisible, hwnd) != 0 && call(pIsIconic, hwnd) == 0 {
		f["hit"] = hits(hwnd)
	}

	// Direct structure of the app's own child windows; WebView2's belong to other processes.
	count := map[string]int{}
	children := map[string]any{}
	for _, c := range enumerate(hwnd) {
		if windowPID(c) != pid {
			continue
		}
		class := windowText(pGetClassNameW, c)
		count[class]++
		r := rectOf(pGetWindowRect, c)
		children[fmt.Sprintf("%s#%d", class, count[class])] = map[string]any{
			"visible": call(pIsWindowVisible, c) != 0, "dropTarget": hasDropTarget(c),
			"rect": winRect{r.L - client.L, r.T - client.T, r.R - client.L, r.B - client.T}.list(),
		}
	}
	f["children"] = children
	return f
}

// nativeState reads every top-level window of pid, front to back.
func (a *app) nativeState() (*nativeState, error) {
	pid := uint32(a.pid())
	st := &nativeState{Windows: map[string]*nativeWindow{}, Facts: map[string]any{}}
	var order, helpers, others []string
	total := 0
	for _, hwnd := range enumerate(0) { // EnumWindows is in z-order
		if windowPID(hwnd) != pid {
			continue
		}
		class, title := windowText(pGetClassNameW, hwnd), windowText(pGetWindowTextW, hwnd)
		visible := call(pIsWindowVisible, hwnd) != 0
		key := windowKey(title)
		if key == "" {
			// A zero-sized window shows nothing even when its visible bit is set.
			if r := rectOf(pGetWindowRect, hwnd); visible && r.R > r.L && r.B > r.T {
				others = append(others, class)
			} else {
				helpers = append(helpers, class)
			}
			continue
		}
		total++
		if visible {
			order = append(order, key)
		}
		client := clientOnScreen(hwnd)
		w := &nativeWindow{
			Handle: hwnd, Visible: visible, Minimized: call(pIsIconic, hwnd) != 0,
			Content: rect{float64(client.L), float64(client.T), float64(client.R - client.L), float64(client.B - client.T)},
		}
		frame := rectOf(pGetWindowRect, hwnd)
		if ext, ok := dwmRect(hwnd, 9); ok {
			frame = ext
		}
		w.Frame = rect{float64(frame.L), float64(frame.T), float64(frame.R - frame.L), float64(frame.B - frame.T)}
		if visible && !w.Minimized {
			b := captionButtons(hwnd, frame)
			for slot, at := range map[string]*point{"close": &w.Close, "maximize": &w.Zoom, "minimize": &w.Minimize} {
				if _, ok := b[slot]; ok {
					*at = captionPoint(hwnd, frame, map[string]float64{"close": 0, "maximize": 1, "minimize": 2}[slot])
				}
			}
		}
		st.Windows[key] = w
		facts := windowFacts(hwnd, pid)
		if views := nativeViews(hwnd, w); len(views) > 0 {
			facts["nativeViews"] = views
		}
		st.Facts[key] = facts
	}
	sort.Strings(helpers)
	if len(others) > 0 {
		classes := map[string]any{}
		for _, class := range others {
			n, _ := classes[class].(float64)
			classes[class] = n + 1
		}
		st.Facts["otherVisibleWindows"] = classes
	}
	st.Facts["windowCount"] = float64(total)
	st.Facts["order"] = strings.Join(order, " > ")
	st.Facts["helperWindows"] = strings.Join(helpers, ", ")
	st.Facts["cursor"] = cursorName(pid)
	st.Facts["foregroundIsApp"] = windowPID(call(pGetForeground)) == pid
	return st, nil
}

// nativeViews reads the child windows that the app itself put with the webview.
// Where there are any, the page is aimed at through the window of the webview:
// it need not fill the client area.
func nativeViews(hwnd uintptr, w *nativeWindow) map[string]any {
	pid := windowPID(hwnd)
	var webview uintptr
	var own []uintptr
	order := map[uintptr]string{}
	for _, c := range enumerate(hwnd) { // front to back
		if windowPID(c) != pid {
			continue
		}
		switch windowText(pGetClassNameW, c) {
		case "WRY_WEBVIEW":
			if webview == 0 {
				webview = c
			}
		case "ParityNativeView":
			own = append(own, c)
			order[c] = "above"
			if webview != 0 {
				order[c] = "below"
			}
		}
	}
	if len(own) == 0 {
		return nil
	}
	client := w.Content
	if webview != 0 {
		r := rectOf(pGetWindowRect, webview)
		w.Content = rect{float64(r.L), float64(r.T), float64(r.R - r.L), float64(r.B - r.T)}
	}
	w.Views = map[string]rect{}
	facts := map[string]any{}
	for _, c := range own {
		r := rectOf(pGetWindowRect, c)
		at := rect{float64(r.L), float64(r.T), float64(r.R - r.L), float64(r.B - r.T)}
		name := windowText(pGetWindowTextW, c)
		w.Views[name] = at
		hit := "other"
		middle := at.center()
		switch under := call(pWindowFromPoint, uintptr(uint32(int32(middle.X)))|uintptr(uint32(int32(middle.Y)))<<32); {
		case under == c:
			hit = "view"
		case webview != 0 && (under == webview || call(pIsChild, webview, under) != 0):
			hit = "webview"
		}
		if webview == 0 {
			order[c] = "elsewhere"
		}
		facts[name] = map[string]any{
			"rectInClient": []any{at.X - client.X, at.Y - client.Y, at.W, at.H},
			"order":        order[c], "hit": hit, "visible": call(pIsWindowVisible, c) != 0,
			"exStyle": flags(uint32(call(pGetWindowLongPtrW, c, intArg(-20))), exStyleFlags),
		}
	}
	return facts
}

// ---- WinEvents ---------------------------------------------------------------

var winEventNames = map[uint32]string{
	0x0003: "foreground", 0x0004: "menu-start", 0x0005: "menu-end", 0x0006: "popup-start", 0x0007: "popup-end",
	0x000A: "movesize-start", 0x000B: "movesize-end", 0x0016: "minimize-start", 0x0017: "minimize-end",
	0x8001: "destroy", 0x8002: "show", 0x8003: "hide", 0x800B: "location-change", 0x800C: "name-change",
}

type winEventSink struct {
	mu     sync.Mutex
	pid    uint32
	names  map[uintptr]string
	add    func(nativeEvent)
	thread uint32
}

var (
	sinkMu   sync.Mutex
	sink     *winEventSink
	winEvent = syscall.NewCallback(func(_, event, hwnd, object, child, _, _ uintptr) uintptr {
		sinkMu.Lock()
		s := sink
		sinkMu.Unlock()
		if s != nil && int32(object) == 0 && int32(child) == 0 && hwnd != 0 {
			s.handle(uint32(event), hwnd)
		}
		return 0
	})
)

func (s *winEventSink) handle(event uint32, hwnd uintptr) {
	name := winEventNames[event]
	if name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key, seen := s.names[hwnd]
	if key == "" && event != 0x8001 {
		if s.pid == 0 || windowPID(hwnd) != s.pid || call(pGetAncestor, hwnd, 2) != hwnd {
			return
		}
		if key = windowKey(windowText(pGetWindowTextW, hwnd)); key == "" {
			return // helper windows are covered by the state, not the event order
		}
		s.names[hwnd] = key
	} else if !seen {
		return
	}
	ev := nativeEvent{Name: name + "@" + key}
	if event == 0x800B {
		r := rectOf(pGetWindowRect, hwnd)
		ev.Data = map[string]any{"rect": r.list()}
	}
	if event == 0x8001 {
		delete(s.names, hwnd)
	}
	s.add(ev)
}

// watchNative records WinEvents of the app's titled top-level windows until
// the returned function is called.
func (a *app) watchNative(add func(nativeEvent)) (func(), error) {
	s := &winEventSink{pid: uint32(a.pid()), names: map[uintptr]string{}, add: add}
	ready := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		s.thread = uint32(call(pGetCurrentThreadID))
		sinkMu.Lock()
		sink = s
		sinkMu.Unlock()
		// WINEVENT_OUTOFCONTEXT: callbacks run on this thread, nothing is injected.
		low := call(pSetWinEventHook, 0x0003, 0x0017, 0, winEvent, 0, 0, 0)
		high := call(pSetWinEventHook, 0x8001, 0x800C, 0, winEvent, 0, 0, 0)
		if low == 0 || high == 0 {
			ready <- fmt.Errorf("SetWinEventHook failed")
			return
		}
		ready <- nil
		var msg [64]byte
		for int32(call(pGetMessageW, uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)) > 0 {
		}
		call(pUnhookWinEvent, low)
		call(pUnhookWinEvent, high)
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	return func() {
		call(pPostThreadMessageW, uintptr(s.thread), 0x0012, 0, 0) // WM_QUIT
		<-done
	}, nil
}

// prepareLaunch adds nothing on Windows: the app is observed from outside.
func (a *app) prepareLaunch() []string { return nil }

func (a *app) closeNative() {}

type probe struct{}

// ---- screenshots and tray ------------------------------------------------------

func captureScreen(path string) (image.Image, error) {
	x, y := int32(call(pGetSystemMetrics, 76)), int32(call(pGetSystemMetrics, 77))
	w, h := int32(call(pGetSystemMetrics, 78)), int32(call(pGetSystemMetrics, 79))
	screen := call(pGetDC, 0)
	defer call(pReleaseDC, 0, screen)
	const srcCopy, captureBlt = 0x00CC0020, 0x40000000
	px := dib(w, h, func(dc uintptr) {
		call(pBitBlt, dc, 0, 0, uintptr(w), uintptr(h), screen, intArg(x), intArg(y), srcCopy|captureBlt)
	})
	if px == nil {
		return nil, fmt.Errorf("cannot create a %dx%d capture bitmap", w, h)
	}
	img := image.NewNRGBA(image.Rect(int(x), int(y), int(x+w), int(y+h)))
	for i := 0; i < len(px); i += 4 {
		n := i / 4
		img.SetNRGBA(int(x)+n%int(w), int(y)+n/int(w), color.NRGBA{px[i+2], px[i+1], px[i], 255})
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return img, png.Encode(f, img)
}

// trayPoint asks the shell where the app's notification icon is. The icon's
// identity is (window, id); both runtimes use a hidden window and a small id.
func (a *app) trayPoint() (point, error) {
	pid := uint32(a.pid())
	for _, hwnd := range enumerate(0) {
		if windowPID(hwnd) != pid {
			continue
		}
		for id := uint32(0); id < 64; id++ {
			ident := struct {
				size uint32
				_    uint32
				hwnd uintptr
				id   uint32
				guid [16]byte
				_    uint32
			}{hwnd: hwnd, id: id}
			ident.size = uint32(unsafe.Sizeof(ident))
			var r winRect
			if hr := call(pNotifyIconGetRect, uintptr(unsafe.Pointer(&ident)), uintptr(unsafe.Pointer(&r))); hr == 0 && r.R > r.L {
				return point{float64(r.L+r.R) / 2, float64(r.T+r.B) / 2}, nil
			}
		}
	}
	return point{}, fmt.Errorf("the shell reports no notification icon rectangle for the app")
}

func prepareMachine() error { return nil }

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pOpenClipboard              = user32.NewProc("OpenClipboard")
	pCloseClipboard             = user32.NewProc("CloseClipboard")
	pEmptyClipboard             = user32.NewProc("EmptyClipboard")
	pEnumClipboardFormat        = user32.NewProc("EnumClipboardFormats")
	pClipboardFormatName        = user32.NewProc("GetClipboardFormatNameW")
	pGetClipboardData           = user32.NewProc("GetClipboardData")
	pSetClipboardData           = user32.NewProc("SetClipboardData")
	pGetClipboardOwner          = user32.NewProc("GetClipboardOwner")
	pGetOpenClipboardWindow     = user32.NewProc("GetOpenClipboardWindow")
	pGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	pGlobalAlloc                = kernel32.NewProc("GlobalAlloc")
	pGlobalFree                 = kernel32.NewProc("GlobalFree")
	pGlobalLock                 = kernel32.NewProc("GlobalLock")
	pGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	pGlobalSize                 = kernel32.NewProc("GlobalSize")
	pSetLastError               = kernel32.NewProc("SetLastError")
	pRtlMoveMemory              = kernel32.NewProc("RtlMoveMemory")
	pOpenProcess                = kernel32.NewProc("OpenProcess")
	pCloseHandle                = kernel32.NewProc("CloseHandle")
	pQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
)

const cfUnicodeText = 13

func clipboardWindowProcess(proc *syscall.LazyProc) string {
	hwnd, _, _ := proc.Call()
	if hwnd == 0 {
		return "none"
	}
	pid := windowPID(hwnd)
	if pid == 0 {
		return fmt.Sprintf("hwnd=0x%x (no pid)", hwnd)
	}
	const processQueryLimitedInfo = 0x1000
	h, _, _ := pOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return fmt.Sprintf("pid=%d", pid)
	}
	defer pCloseHandle.Call(h)
	var buf [1024]uint16
	n := uint32(len(buf))
	if ok, _, _ := pQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); ok == 0 {
		return fmt.Sprintf("pid=%d", pid)
	}
	return fmt.Sprintf("%s (pid=%d)", filepath.Base(syscall.UTF16ToString(buf[:n])), pid)
}

func clipboardFormatLabel(format uintptr) string {
	var buf [256]uint16
	if n, _, _ := pClipboardFormatName.Call(format, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); n > 0 {
		return syscall.UTF16ToString(buf[:n])
	}
	return fmt.Sprintf("CF %d", format)
}

func withClipboard(f func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		r, _, err := pOpenClipboard.Call(0)
		if r != 0 {
			break
		}
		if time.Now().After(end) {
			return fmt.Errorf("OpenClipboard: %w (open_by=%s)", err, clipboardWindowProcess(pGetOpenClipboardWindow))
		}
	}
	defer pCloseClipboard.Call()
	return f()
}

// readClipboard returns the content of every format on the clipboard, also of those that Windows makes of others.
func readClipboard() (map[string][]byte, error) {
	all := map[string][]byte{}
	return all, withClipboard(func() error {
		for format := uintptr(0); ; {
			if format, _, _ = pEnumClipboardFormat.Call(format); format == 0 {
				return nil
			}
			name := clipboardFormatLabel(format)
			all[name] = nil
			switch format {
			case 2, 3, 9, 14: // handles of a bitmap, a metafile, a palette and an enhanced metafile
				continue
			}
			h, _, err := pGetClipboardData.Call(format)
			if h == 0 {
				return fmt.Errorf("GetClipboardData(%s): %w", name, err)
			}
			p, _, err := pGlobalLock.Call(h)
			if p == 0 {
				return fmt.Errorf("GlobalLock(%s): %w", name, err)
			}
			size, _, _ := pGlobalSize.Call(h)
			b := make([]byte, size+1)
			_, _, _ = pRtlMoveMemory.Call(uintptr(unsafe.Pointer(&b[0])), p, size)
			_, _, _ = pGlobalUnlock.Call(h)
			all[name] = b[:size]
		}
	})
}

// setClipboardImage copies an image as a program does that offers only a bitmap without transparency (CF_DIB).
func setClipboardImage() error {
	const w, h = 4, 2
	b := make([]byte, 40+4*w*h)
	for at, v := range map[int]uint32{0: 40, 4: w, 8: h, 12: 1 | 32<<16} {
		binary.LittleEndian.PutUint32(b[at:], v)
	}
	for i := range w * h {
		x, y := i%w, h-1-i/w // The lowest row comes first.
		c := foreignColor(x, y)
		copy(b[40+4*i:], []byte{c.B, c.G, c.R, 0})
	}
	return withClipboard(func() error {
		_, _, _ = pEmptyClipboard.Call()
		m, _, err := pGlobalAlloc.Call(0x42, uintptr(len(b))) // GHND
		if m == 0 {
			return fmt.Errorf("GlobalAlloc: %w", err)
		}
		p, _, err := pGlobalLock.Call(m)
		if p == 0 {
			return fmt.Errorf("GlobalLock: %w", err)
		}
		_, _, _ = pRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		_, _, _ = pGlobalUnlock.Call(m)
		if r, _, err := pSetClipboardData.Call(8, m); r == 0 {
			return fmt.Errorf("SetClipboardData: %w", err)
		}
		return nil
	})
}

type winClipboardOps struct{}

// write sets CF_UNICODETEXT via withClipboard.
// Microsoft docs say OpenClipboard(NULL) + EmptyClipboard leaves the owner NULL
// so SetClipboardData fails; on Windows that applies only to delayed rendering
// (hMem == NULL), and eager writes with non-NULL hMem succeed here like setClipboardImage.
func (winClipboardOps) write(text string) (uint32, error) {
	utf16, err := syscall.UTF16FromString(text)
	if err != nil {
		return 0, fmt.Errorf("UTF16FromString: %w", err)
	}
	size := uintptr(len(utf16) * 2)
	var seq uint32
	err = withClipboard(func() error {
		if r, _, err := pEmptyClipboard.Call(); r == 0 {
			return fmt.Errorf("EmptyClipboard: %w", err)
		}
		m, _, err := pGlobalAlloc.Call(0x42, size) // GHND
		if m == 0 {
			return fmt.Errorf("GlobalAlloc: %w", err)
		}
		p, _, err := pGlobalLock.Call(m)
		if p == 0 {
			_, _, _ = pGlobalFree.Call(m)
			return fmt.Errorf("GlobalLock: %w", err)
		}
		_, _, _ = pRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&utf16[0])), size)
		_, _, _ = pSetLastError.Call(0)
		if r, _, err := pGlobalUnlock.Call(m); r == 0 && err != syscall.Errno(0) {
			_, _, _ = pGlobalFree.Call(m)
			return fmt.Errorf("GlobalUnlock: %w", err)
		}
		if r, _, err := pSetClipboardData.Call(cfUnicodeText, m); r == 0 {
			_, _, _ = pGlobalFree.Call(m)
			return fmt.Errorf("SetClipboardData(CF_UNICODETEXT): %w", err)
		}
		s, _, _ := pGetClipboardSequenceNumber.Call()
		seq = uint32(s)
		return nil
	})
	return seq, err
}

func (winClipboardOps) read() (clipboardSnapshot, error) {
	var snap clipboardSnapshot
	err := withClipboard(func() error {
		s, _, _ := pGetClipboardSequenceNumber.Call()
		snap.Seq = uint32(s)
		snap.Owner = clipboardWindowProcess(pGetClipboardOwner)
		snap.OpenBy = clipboardWindowProcess(pGetOpenClipboardWindow)
		for format := uintptr(0); ; {
			if format, _, _ = pEnumClipboardFormat.Call(format); format == 0 {
				return nil
			}
			name := clipboardFormatLabel(format)
			switch format {
			case 2, 3, 9, 14:
				snap.Formats = append(snap.Formats, clipboardFormatInfo{Name: name, Length: -1})
				continue
			}
			h, _, err := pGetClipboardData.Call(format)
			if h == 0 {
				snap.Formats = append(snap.Formats, clipboardFormatInfo{Name: name, Length: -1, Note: "error: " + err.Error()})
				continue
			}
			size, _, _ := pGlobalSize.Call(h)
			snap.Formats = append(snap.Formats, clipboardFormatInfo{Name: name, Length: int(size)})
			if format == cfUnicodeText && size >= 2 {
				p, _, err := pGlobalLock.Call(h)
				if p == 0 {
					return fmt.Errorf("GlobalLock(CF_UNICODETEXT): %w", err)
				}
				b := make([]byte, size)
				_, _, _ = pRtlMoveMemory.Call(uintptr(unsafe.Pointer(&b[0])), p, size)
				_, _, _ = pGlobalUnlock.Call(h)
				u16 := make([]uint16, size/2)
				for i := range u16 {
					u16[i] = binary.LittleEndian.Uint16(b[i*2:])
				}
				snap.Text = syscall.UTF16ToString(u16)
			}
		}
	})
	return snap, err
}

func (winClipboardOps) warn(msg string) {
	fmt.Println(msg)
}

func setClipboard(text string) error {
	return setClipboardVerified(text, winClipboardOps{})
}
