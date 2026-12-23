//go:build windows

// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
)

// TestMatchesUpstream runs testdata/scenarios.txt on this package, with real windows and menus, and
// compares every line with what the program in testdata/upstream printed for the unmodified crate.
// MUDA_REFERENCE is the file with that output; .github/workflows/muda-windows-compare.yml makes it.
//
// The scenarios run in a process of their own, so that the command ids start at 1000 in both programs.
func TestMatchesUpstream(t *testing.T) {
	reference := os.Getenv("MUDA_REFERENCE")
	if reference == "" {
		t.Skip("MUDA_REFERENCE is not set")
	}
	want, err := os.ReadFile(reference)
	if err != nil {
		t.Fatal(err)
	}
	out := cmp.Or(os.Getenv("MUDA_GO_OUTPUT"), filepath.Join(t.TempDir(), "go.txt"))
	run := exec.Command(os.Args[0], "-test.run=^TestScenarioProcess$")
	run.Env = append(os.Environ(), "MUDA_SCENARIO_OUTPUT="+out)
	log, runErr := run.CombinedOutput()
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	if runErr != nil {
		t.Errorf("%v\n%s", runErr, log)
	}

	split := func(b []byte) []string {
		return strings.Split(strings.TrimSpace(strings.ReplaceAll(string(b), "\r", "")), "\n")
	}
	wants, gots := split(want), split(got)
	scenario, operation, different := "", "", 0
	for i := range max(len(wants), len(gots)) {
		line := func(lines []string) string {
			if i < len(lines) {
				return lines[i]
			}
			return "(end)"
		}
		w, g := line(wants), line(gots)
		if name, ok := strings.CutPrefix(w, "scenario "); ok {
			scenario = name
		} else if !strings.HasPrefix(w, "  ") {
			operation = w
		}
		if w != g {
			different++
			if different <= 40 {
				t.Errorf("line %d, scenario %q, %q:\nupstream %s\n      go %s", i+1, scenario, operation, w, g)
			}
		}
	}
	t.Logf("%d lines, %d different", len(wants), different)
	for name, lines := range map[string][]string{"upstream": wants, "go": gots} {
		scenarios := 0
		for _, line := range lines {
			if strings.HasPrefix(line, "scenario ") {
				scenarios++
			}
		}
		if scenarios != scenarioCount {
			t.Errorf("%s ran %d scenarios, not %d", name, scenarios, scenarioCount)
		}
	}
}

// scenarioCount is how many testdata/scenarios.txt has. Change it with the file, so that none is lost
// on both sides.
const scenarioCount = 27

func TestScenarioProcess(t *testing.T) {
	path := os.Getenv("MUDA_SCENARIO_OUTPUT")
	if path == "" {
		t.Skip("only runs as a child of TestMatchesUpstream")
	}
	runtime.LockOSThread()
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	text, err := os.ReadFile("testdata/scenarios.txt")
	if err != nil {
		t.Fatal(err)
	}
	r := newScenarioRunner(out)
	stockIcons()
	for line := range strings.Lines(string(text)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fmt.Fprintln(out, line)
		if strings.HasPrefix(line, "scenario ") {
			r.reset()
			continue
		}
		r.run(scenarioWords(line))
	}
	r.reset()
	checkNothingLeft(t, System)
}

// win32Call calls a function that only the tests use.
//
//go:uintptrescapes
func win32Call(proc *syscall.LazyProc, args ...uintptr) uintptr {
	r, _, _ := proc.Call(args...)
	return r
}

var (
	tCallNextHookEx         = user32.NewProc("CallNextHookEx")
	tCopyAcceleratorTableW  = user32.NewProc("CopyAcceleratorTableW")
	tCreateWindowExW        = user32.NewProc("CreateWindowExW")
	tDefWindowProcW         = user32.NewProc("DefWindowProcW")
	tDestroyWindow          = user32.NewProc("DestroyWindow")
	tDispatchMessageW       = user32.NewProc("DispatchMessageW")
	tEndMenu                = user32.NewProc("EndMenu")
	tFindWindowW            = user32.NewProc("FindWindowW")
	tGetDlgItem             = user32.NewProc("GetDlgItem")
	tGetGuiResources        = user32.NewProc("GetGuiResources")
	tGetWindow              = user32.NewProc("GetWindow")
	tGetWindowTextW         = user32.NewProc("GetWindowTextW")
	tIsIconic               = user32.NewProc("IsIconic")
	tIsMenu                 = user32.NewProc("IsMenu")
	tIsWindow               = user32.NewProc("IsWindow")
	tIsWindowVisible        = user32.NewProc("IsWindowVisible")
	tIsZoomed               = user32.NewProc("IsZoomed")
	tKillTimer              = user32.NewProc("KillTimer")
	tPeekMessageW           = user32.NewProc("PeekMessageW")
	tRegisterClassW         = user32.NewProc("RegisterClassW")
	tSetCursorPos           = user32.NewProc("SetCursorPos")
	tSetKeyboardState       = user32.NewProc("SetKeyboardState")
	tSetProcessDpiAwareness = user32.NewProc("SetProcessDpiAwarenessContext")
	tSetTimer               = user32.NewProc("SetTimer")
	tSetWindowsHookExW      = user32.NewProc("SetWindowsHookExW")
	tTranslateAcceleratorW  = user32.NewProc("TranslateAcceleratorW")
	tTranslateMessage       = user32.NewProc("TranslateMessage")
	tUnhookWindowsHookEx    = user32.NewProc("UnhookWindowsHookEx")

	tGdiFlush       = gdi32.NewProc("GdiFlush")
	tGetSubMenu     = user32.NewProc("GetSubMenu")
	tGetDIBits      = gdi32.NewProc("GetDIBits")
	tGetObjectW     = gdi32.NewProc("GetObjectW")
	tGetPixel       = gdi32.NewProc("GetPixel")
	tGetStockObject = gdi32.NewProc("GetStockObject")
)

type testMSG struct {
	hwnd           HWND
	message        uint32
	wparam, lparam uintptr
	time           uint32
	pt             POINT
	private        uint32
}

type testWNDCLASSW struct {
	style                  uint32
	wndProc                uintptr
	clsExtra, wndExtra     int32
	instance, icon, cursor uintptr
	background, menuName   uintptr
	className              *uint16
}

// testWindows is what the window procedure of the tests knows. It has no parameter to find it with.
var testWindows struct {
	out    io.Writer
	names  map[HWND]string
	keys   []string // to press in an open context menu, one per tick of the timer
	hooked []string
	// message, if set, sees every message first.
	message func(hwnd HWND, msg uint32, wparam uintptr)
}

var (
	testWndProc = syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) uintptr {
		name := testWindows.names[hwnd]
		if testWindows.message != nil {
			testWindows.message(hwnd, uint32(msg), wparam)
		}
		switch msg {
		case WM_CLOSE:
			fmt.Fprintf(testWindows.out, "  %s: close\n", name)
		case WM_COMMAND:
			fmt.Fprintf(testWindows.out, "  %s: command %d\n", name, wparam&0xffff)
		case 0x0113: // WM_TIMER
			pressNext(hwnd)
			return 0
		case WM_NCDESTROY:
			delete(testWindows.names, hwnd)
		}
		return win32Call(tDefWindowProcW, hwnd, msg, wparam, lparam)
	})
	testKeyboardHook = syscall.NewCallback(func(code, wparam, lparam uintptr) uintptr {
		if int32(code) < 0 {
			return win32Call(tCallNextHookEx, 0, code, wparam, lparam)
		}
		info := at[struct{ vk, scan, flags uint32 }](lparam)
		sign := "+"
		if info.flags&0x80 != 0 {
			sign = "-"
		}
		testWindows.hooked = append(testWindows.hooked, fmt.Sprintf("%s%02x", sign, info.vk))
		return 1 // nothing else sees the key
	})
)

// pressNext runs inside TrackPopupMenu.
func pressNext(hwnd HWND) {
	class := encodeWide("#32768")
	menu := win32Call(tFindWindowW, uintptr(unsafe.Pointer(&class[0])), 0)
	if menu == 0 || win32Call(tIsWindowVisible, menu) == 0 {
		return
	}
	if len(testWindows.keys) == 0 {
		win32Call(tKillTimer, hwnd, 1)
		win32Call(tEndMenu)
		return
	}
	key := testWindows.keys[0]
	testWindows.keys = testWindows.keys[1:]
	switch key {
	case "rect":
		var rc RECT
		System.GetWindowRect(menu, &rc)
		fmt.Fprintf(testWindows.out, "  popup at %d,%d\n", rc.Left, rc.Top)
	case "cancel":
		win32Call(tEndMenu)
	case "destroy":
		fmt.Fprintf(testWindows.out, "  destroyed %v\n", win32Call(tDestroyWindow, hwnd) != 0)
	default:
		vk := map[string]uintptr{"down": VK_DOWN, "right": VK_RIGHT, "enter": VK_RETURN, "esc": VK_ESCAPE}[key]
		System.PostMessageW(menu, 0x0100, vk, 0) // WM_KEYDOWN
	}
}

func pump(d time.Duration) {
	end := time.Now().Add(d)
	for {
		var msg testMSG
		for win32Call(tPeekMessageW, uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) != 0 {
			if msg.message == 0x0012 { // WM_QUIT
				fmt.Fprintf(testWindows.out, "  quit %d\n", msg.wparam)
				continue
			}
			win32Call(tTranslateMessage, uintptr(unsafe.Pointer(&msg)))
			win32Call(tDispatchMessageW, uintptr(unsafe.Pointer(&msg)))
		}
		if !time.Now().Before(end) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

var testClass = encodeWide("muda reference")

// setUpTestWindows runs once per process, on the thread of the windows.
func setUpTestWindows(out io.Writer) {
	testWindows.out = out
	if testWindows.names != nil {
		return
	}
	testWindows.names = map[HWND]string{}
	const perMonitorAwareV2 = ^uintptr(3) // -4
	win32Call(tSetProcessDpiAwareness, perMonitorAwareV2)
	class := testWNDCLASSW{
		wndProc: testWndProc, instance: System.GetInstanceHandle(), className: &testClass[0],
		background: win32Call(tGetStockObject, 0),
	}
	if win32Call(tRegisterClassW, uintptr(unsafe.Pointer(&class))) == 0 {
		panic("RegisterClassW failed")
	}
}

func createTestWindow(name string) HWND {
	const overlappedWindow = 0x00cf0000
	title := encodeWide(name)
	hwnd := win32Call(tCreateWindowExW, 0, uintptr(unsafe.Pointer(&testClass[0])), uintptr(unsafe.Pointer(&title[0])),
		overlappedWindow, 100, 100, 640, 400, 0, 0, System.GetInstanceHandle(), 0)
	if hwnd == 0 {
		panic("CreateWindowExW failed")
	}
	testWindows.names[hwnd] = name
	return hwnd
}

func quoted(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\t", `\t`, "\n", `\n`, "\r", `\r`).Replace(s) + `"`
}

func fnv(data []byte) uint64 {
	h := uint64(0xcbf29ce484222325)
	for _, b := range data {
		h = (h ^ uint64(b)) * 0x100000001b3
	}
	return h
}

func bitmapHash(bitmap HBITMAP) string {
	var bm struct {
		kind, width, height, widthBytes int32
		planes, bitsPixel               uint16
		bits                            uintptr
	}
	if win32Call(tGetObjectW, bitmap, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))) == 0 {
		return "dead"
	}
	info := BITMAPINFO{BmiHeader: BITMAPINFOHEADER{BiSize: 40, BiWidth: bm.width, BiHeight: bm.height, BiPlanes: 1, BiBitCount: 32}}
	bits := make([]byte, bm.width*bm.height*4)
	dc := System.GetDC(0)
	win32Call(tGetDIBits, dc, bitmap, 0, uintptr(bm.height), uintptr(unsafe.Pointer(&bits[0])), uintptr(unsafe.Pointer(&info)), 0)
	System.ReleaseDC(0, dc)
	hash := fnv(bits)
	if name, ok := stockIcons()[hash]; ok {
		return name
	}
	return fmt.Sprintf("%dx%dx%d:%016x", bm.width, bm.height, bm.bitsPixel, hash)
}

// stockIcons draws every stock icon, without the package. The icon cache of the shell gives some of
// them other pixels once a first process has asked, so the dumps have the number of the icon instead.
var stockIcons = sync.OnceValue(func() map[uint64]string {
	names := map[uint64]string{}
	const size = 16
	for id := range uintptr(181) { // SIID_MAX_ICONS
		info := shStockIconInfo{cbSize: uint32(unsafe.Sizeof(shStockIconInfo{}))}
		const smallIcon = 0x100 | 0x1
		if hr := win32Call(procSHGetStockIconInfo, id, smallIcon, uintptr(unsafe.Pointer(&info))); int32(hr) < 0 {
			continue
		}
		dc := win32Call(procCreateCompatibleDC, 0)
		header := BITMAPINFO{BmiHeader: BITMAPINFOHEADER{BiSize: 40, BiWidth: size, BiHeight: size, BiPlanes: 1, BiBitCount: 32}}
		var bits unsafe.Pointer
		bitmap := win32Call(procCreateDIBSection, dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
		old := win32Call(procSelectObject, dc, bitmap)
		win32Call(procDrawIconEx, dc, 0, 0, info.hIcon, size, size, 0, 0, 3)
		win32Call(tGdiFlush)
		hash := fnv(unsafe.Slice((*byte)(bits), size*size*4))
		if _, ok := names[hash]; !ok {
			names[hash] = fmt.Sprintf("stock icon %d", id)
		}
		win32Call(procSelectObject, dc, old)
		win32Call(procDeleteObject, bitmap)
		win32Call(procDeleteDC, dc)
		win32Call(procDestroyIcon, info.hIcon)
	}
	return names
})

// menuRow reads a row of a real menu back.
func menuRow(menu HMENU, position uint32) (MENUITEMINFOW, string, bool) {
	text := make([]uint16, 1024)
	info := MENUITEMINFOW{
		CbSize: menuItemInfoSize, FMask: MIIM_FTYPE | MIIM_STATE | MIIM_ID | MIIM_SUBMENU | MIIM_STRING | MIIM_BITMAP,
		DwTypeData: &text[0], Cch: uint32(len(text)),
	}
	if !System.GetMenuItemInfoW(menu, position, true, &info) {
		return info, "", false
	}
	return info, string(utf16.Decode(text[:info.Cch])), true
}

func dumpMenu(out io.Writer, menu HMENU, indent string) {
	if win32Call(tIsMenu, menu) == 0 {
		fmt.Fprintf(out, "%s  no menu\n", indent)
		return
	}
	for position := range uint32(max(System.GetMenuItemCount(menu), 0)) {
		info, text, ok := menuRow(menu, position)
		if !ok {
			fmt.Fprintf(out, "%s  %d unreadable\n", indent, position)
			continue
		}
		id := "wrong"
		switch {
		case info.HSubMenu == 0 && info.WID > 0xffff:
			id = "dead submenu"
		case info.HSubMenu == 0:
			id = strconv.Itoa(int(info.WID))
		case info.WID == uint32(info.HSubMenu):
			id = "submenu"
		}
		bitmap := "-"
		if info.HbmpItem != 0 {
			bitmap = bitmapHash(info.HbmpItem)
		}
		fmt.Fprintf(out, "%s  %d id=%s type=%x state=%x bitmap=%s %s\n", indent, position, id, info.FType, info.FState, bitmap, quoted(text))
		if info.HSubMenu != 0 {
			dumpMenu(out, info.HSubMenu, indent+"  ")
		}
	}
}

// scenarioWords splits a line at spaces. "..." is text with \t, \" and \\.
func scenarioWords(line string) (out []string) {
	for {
		line = strings.TrimLeft(line, " ")
		if line == "" {
			return out
		}
		if line[0] != '"' {
			word, rest, _ := strings.Cut(line, " ")
			out, line = append(out, word), rest
			continue
		}
		var word strings.Builder
		i := 1
		for ; line[i] != '"'; i++ {
			if line[i] != '\\' {
				word.WriteByte(line[i])
				continue
			}
			i++
			if line[i] == 't' {
				word.WriteByte('\t')
			} else {
				word.WriteByte(line[i])
			}
		}
		out, line = append(out, word.String()), line[i+1:]
	}
}

type scenarioRunner struct {
	out     io.Writer
	backend *Backend
	objects map[string]interface{ Close() }
	windows map[string]HWND
	bars    map[string]HMENU
	hook    uintptr
}

func newScenarioRunner(out io.Writer) *scenarioRunner {
	setUpTestWindows(out)
	return &scenarioRunner{
		out: out, backend: NewBackend(System, func(fn func()) { fn() }),
		objects: map[string]interface{ Close() }{}, windows: map[string]HWND{}, bars: map[string]HMENU{},
	}
}

func (r *scenarioRunner) printf(format string, args ...any) {
	fmt.Fprintf(r.out, "  "+format+"\n", args...)
}

func (r *scenarioRunner) result(err error) {
	if err != nil {
		r.printf("error: %v", err)
	} else {
		r.printf("ok")
	}
}

func (r *scenarioRunner) menu(name string) *muda.Menu { return r.objects[name].(*muda.Menu) }

func (r *scenarioRunner) nativeMenu(name string) HMENU {
	kind, name, _ := strings.Cut(name, ":")
	switch kind {
	case "bar":
		return r.bars[name]
	case "popup":
		return Hpopupmenu(r.objects[name].(muda.ContextMenu))
	default:
		return System.GetMenu(r.windows[name])
	}
}

func scenarioTheme(name string) muda.MenuTheme {
	switch name {
	case "dark":
		return muda.MenuThemeDark
	case "light":
		return muda.MenuThemeLight
	}
	return muda.MenuThemeAuto
}

func (r *scenarioRunner) icon(spec string) (muda.Icon, muda.BadIcon) {
	kind, rest, _ := strings.Cut(spec, ":")
	switch kind {
	case "path":
		return r.backend.IconFromPath(filepath.Join("testdata", rest), nil)
	case "path32":
		return r.backend.IconFromPath(filepath.Join("testdata", rest), &[2]uint32{32, 32})
	case "resource":
		ordinal, _ := strconv.Atoi(rest)
		return r.backend.IconFromResource(uint16(ordinal), nil)
	}
	var w, h uint32
	var seed int
	if _, err := fmt.Sscanf(spec, "rgba:%dx%d:%d", &w, &h, &seed); err != nil {
		panic(err)
	}
	var rgba []byte
	for i := range int(w * h) {
		rgba = append(rgba, byte(i*7+seed), byte(i*3), byte(seed), byte(255-i*5%256))
	}
	return muda.IconFromRGBA(r.backend, rgba, w, h)
}

func nativeIconNamed(name string) muda.NativeIconValue {
	if id, err := strconv.Atoi(name); err == nil {
		return muda.NativeIconFromID(int32(id))
	}
	kind, ok := map[string]muda.NativeIcon{
		"Add": muda.NativeIconAdd, "Advanced": muda.NativeIconAdvanced, "Caution": muda.NativeIconCaution,
		"Computer": muda.NativeIconComputer, "Everyone": muda.NativeIconEveryone, "Folder": muda.NativeIconFolder,
		"FolderBurnable": muda.NativeIconFolderBurnable, "FolderSmart": muda.NativeIconFolderSmart,
		"FollowLinkFreestanding": muda.NativeIconFollowLinkFreestanding, "Home": muda.NativeIconHome,
		"Info": muda.NativeIconInfo, "InvalidDataFreestanding": muda.NativeIconInvalidDataFreestanding,
		"LockLocked": muda.NativeIconLockLocked, "LockUnlocked": muda.NativeIconLockUnlocked,
		"MobileMe": muda.NativeIconMobileMe, "MultipleDocuments": muda.NativeIconMultipleDocuments,
		"Network": muda.NativeIconNetwork, "PreferencesGeneral": muda.NativeIconPreferencesGeneral,
		"QuickLook": muda.NativeIconQuickLook, "Remove": muda.NativeIconRemove,
		"RevealFreestanding": muda.NativeIconRevealFreestanding, "Share": muda.NativeIconShare,
		"SmartBadge": muda.NativeIconSmartBadge, "TrashEmpty": muda.NativeIconTrashEmpty,
		"TrashFull": muda.NativeIconTrashFull, "User": muda.NativeIconUser,
		"UserAccounts": muda.NativeIconUserAccounts, "UserGroup": muda.NativeIconUserGroup,
		"UserGuest": muda.NativeIconUserGuest,
	}[name]
	if !ok {
		panic("native icon " + name)
	}
	return muda.NativeIconFromKind(kind)
}

func (r *scenarioRunner) predefined(kind string, text *string) *muda.PredefinedMenuItem {
	make, ok := map[string]func(muda.PlatformBackend, muda.TargetOS, int, *string) *muda.PredefinedMenuItem{
		"copy": muda.NewCopy, "cut": muda.NewCut, "paste": muda.NewPaste, "selectall": muda.NewSelectAll,
		"undo": muda.NewUndo, "redo": muda.NewRedo, "minimize": muda.NewMinimize, "maximize": muda.NewMaximize,
		"hide": muda.NewHide, "closewindow": muda.NewCloseWindow, "quit": muda.NewQuit,
		"fullscreen": muda.NewFullscreen, "services": muda.NewServices,
	}[kind]
	switch {
	case ok:
		return make(r.backend, muda.TargetOSWindows, 0, text)
	case kind == "separator":
		return muda.NewSeparator(r.backend, muda.TargetOSWindows, 0)
	case kind == "aboutnothing":
		return muda.NewAbout(r.backend, muda.TargetOSWindows, 0, text, nil)
	case kind == "about":
		return muda.NewAbout(r.backend, muda.TargetOSWindows, 0, text, &muda.AboutMetadata{
			Name: ptr("Reference é"), Version: ptr("1.2"), ShortVersion: ptr("34"), Authors: []string{"One", "Two"},
			Comments: ptr("Comments"), Copyright: ptr("Copyright"), License: ptr("License"),
			Website: ptr("https://example.com"), WebsiteLabel: ptr("Label"),
		})
	}
	panic(kind)
}

// acceleratorItem is an item with an accelerator.
type acceleratorItem interface {
	SetAccelerator(*muda.Accelerator) error
	SetKeyAccelerator(*muda.KeyAccelerator) error
}

func setAcceleratorSpec(item acceleratorItem, spec string) error {
	if spec == "-" {
		return item.SetAccelerator(nil)
	}
	if key, ok := strings.CutPrefix(spec, "key:"); ok {
		a, err := muda.ParseKeyAcceleratorFor(key, muda.TargetOSWindows)
		if err != nil {
			return err
		}
		return item.SetKeyAccelerator(&a)
	}
	a, err := muda.ParseAcceleratorFor(spec, muda.TargetOSWindows)
	if err != nil {
		return err
	}
	return item.SetAccelerator(&a)
}

// nativeAccelerators reads an accelerator table back.
func nativeAccelerators(table HACCEL) []ACCEL {
	count := win32Call(tCopyAcceleratorTableW, table, 0, 0)
	if count == 0 {
		return nil
	}
	accels := make([]ACCEL, count)
	win32Call(tCopyAcceleratorTableW, table, uintptr(unsafe.Pointer(&accels[0])), count)
	slices.SortFunc(accels, func(a, b ACCEL) int {
		return cmp.Or(cmp.Compare(a.Cmd, b.Cmd), cmp.Compare(a.Key, b.Key), cmp.Compare(a.FVirt, b.FVirt))
	})
	return accels
}

func (r *scenarioRunner) uah(w HWND, msg, position, state uint32, width, height int32) {
	dc := System.CreateCompatibleDC(0)
	info := BITMAPINFO{BmiHeader: BITMAPINFOHEADER{BiSize: 40, BiWidth: width, BiHeight: -height, BiPlanes: 1, BiBitCount: 32}}
	var bits unsafe.Pointer
	bitmap := win32Call(procCreateDIBSection, dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	old := System.SelectObject(dc, bitmap)
	all := RECT{Right: width, Bottom: height}
	System.FillRect(dc, &all, win32Call(tGetStockObject, 0))
	um := UAHMENU{HMenu: System.GetMenu(w), HDC: dc}
	var answer uintptr
	if msg == WM_UAHDRAWMENU {
		answer = win32Call(procSendMessageW, w, uintptr(msg), 0, uintptr(unsafe.Pointer(&um)))
	} else {
		item := UAHDRAWMENUITEM{Dis: DRAWITEMSTRUCT{ItemState: state, RcItem: all, HDC: dc}, Um: um, Umi: UAHMENUITEM{IPosition: position}}
		answer = win32Call(procSendMessageW, w, uintptr(msg), 0, uintptr(unsafe.Pointer(&item)))
	}
	win32Call(tGdiFlush)
	pixels := bytes.Clone(unsafe.Slice((*byte)(bits), width*height*4))
	pixel := func(x, y int32) string {
		i := (y*width + x) * 4
		return fmt.Sprintf("%02x%02x%02x", pixels[i+2], pixels[i+1], pixels[i])
	}
	r.printf("answer=%d pixels=%016x corner=%s middle=%s", answer, fnv(pixels), pixel(1, 1), pixel(1, height-2))
	System.SelectObject(dc, old)
	System.DeleteObject(bitmap)
	System.DeleteDC(dc)
}

func (r *scenarioRunner) run(w []string) {
	b := r.backend
	number := func(i, base int) int {
		n, err := strconv.ParseInt(w[i], base, 32)
		if err != nil {
			panic(err)
		}
		return int(n)
	}
	enabled := func(i int) bool { return w[i] == "enabled" }
	switch w[0] {
	// Making things.
	case "menu":
		r.objects[w[1]] = made(muda.NewMenu(b))
	case "submenu":
		r.objects[w[1]] = made(muda.NewSubmenuWithID(b, muda.NewMenuId(w[1]), w[2], enabled(3)))
	case "item":
		r.objects[w[1]] = muda.NewMenuItemWithID(b, muda.NewMenuId(w[1]), w[2], enabled(3), nil)
	case "check":
		r.objects[w[1]] = muda.NewCheckMenuItemWithID(b, muda.NewMenuId(w[1]), w[2], enabled(3), w[4] == "checked", nil)
	case "icon":
		r.objects[w[1]] = muda.NewIconMenuItemWithID(b, muda.NewMenuId(w[1]), w[2], enabled(3), nil, nil)
	case "predefined":
		var text *string
		if w[3] != "-" {
			text = &w[3]
		}
		r.objects[w[1]] = r.predefined(w[2], text)
	case "drop":
		r.objects[w[1]].Close()
		delete(r.objects, w[1])

	// Containers.
	case "append":
		r.result(r.objects[w[1]].(interface{ Append(muda.IsMenuItem) error }).Append(r.objects[w[2]].(muda.IsMenuItem)))
	case "insert":
		r.result(r.objects[w[1]].(interface {
			Insert(muda.IsMenuItem, int) error
		}).Insert(r.objects[w[2]].(muda.IsMenuItem), number(3, 10)))
	case "remove":
		r.result(r.objects[w[1]].(interface{ Remove(muda.IsMenuItem) error }).Remove(r.objects[w[2]].(muda.IsMenuItem)))
	case "removeat":
		removed, err := r.objects[w[1]].(interface {
			RemoveAt(int) (muda.MenuItemKind, error)
		}).RemoveAt(number(2, 10))
		if err != nil {
			panic(err)
		}
		if removed != nil {
			removed.Close()
		}
		r.printf("%v", removed != nil)

	// Items.
	case "settext":
		made(0, r.objects[w[1]].(interface{ SetText(string) error }).SetText(w[2]))
	case "setenabled":
		made(0, r.objects[w[1]].(interface{ SetEnabled(bool) error }).SetEnabled(enabled(2)))
	case "setchecked":
		made(0, r.objects[w[1]].(*muda.CheckMenuItem).SetChecked(w[2] == "checked"))
	case "setaccelerator":
		r.result(setAcceleratorSpec(r.objects[w[1]].(acceleratorItem), w[2]))
	case "seticon":
		item := r.objects[w[1]].(interface {
			SetIcon(*muda.Icon) error
			SetNativeIcon(*muda.NativeIconValue) error
		})
		if name, ok := strings.CutPrefix(w[2], "native:"); ok {
			made(0, item.SetNativeIcon(ptr(nativeIconNamed(name))))
		} else if w[2] == "-" {
			made(0, item.SetIcon(nil))
		} else if icon, err := r.icon(w[2]); err != nil {
			r.printf("error: %v", err)
		} else {
			made(0, item.SetIcon(&icon))
			icon.Close()
		}
	case "get":
		text := quoted(r.objects[w[1]].(interface{ Text() string }).Text())
		if item, ok := r.objects[w[1]].(interface{ IsEnabled() bool }); ok {
			text += fmt.Sprintf(" %v", item.IsEnabled())
		}
		if item, ok := r.objects[w[1]].(*muda.CheckMenuItem); ok {
			text += fmt.Sprintf(" %v", item.IsChecked())
		}
		r.printf("%s", text)

	// Windows.
	case "window", "hiddenwindow":
		r.windows[w[1]] = createTestWindow(w[1])
		if w[0] == "window" {
			System.ShowWindow(r.windows[w[1]], 5)
			pump(50 * time.Millisecond)
		}
	case "destroywindow":
		r.printf("%v", win32Call(tDestroyWindow, r.windows[w[1]]) != 0)
	case "windowstate":
		hwnd := r.windows[w[1]]
		is := func(proc *syscall.LazyProc) bool { return win32Call(proc, hwnd) != 0 }
		r.printf("exists=%v visible=%v minimized=%v maximized=%v", is(tIsWindow), is(tIsWindowVisible), is(tIsIconic), is(tIsZoomed))
	case "init":
		hwnd := r.windows[w[2]]
		if w[3] == "default" {
			r.result(InitForHwnd(r.menu(w[1]), hwnd))
		} else {
			r.result(InitForHwndWithTheme(r.menu(w[1]), hwnd, scenarioTheme(w[3])))
		}
		if bar := System.GetMenu(hwnd); bar != 0 {
			r.bars[w[1]] = bar
		}
	case "deinit":
		r.result(RemoveForHwnd(r.menu(w[1]), r.windows[w[2]]))
	case "hide":
		r.result(HideForHwnd(r.menu(w[1]), r.windows[w[2]]))
	case "show":
		r.result(ShowForHwnd(r.menu(w[1]), r.windows[w[2]]))
	case "visible":
		r.printf("%v", IsVisibleOnHwnd(r.menu(w[1]), r.windows[w[2]]))
	case "theme":
		r.result(SetThemeForHwnd(r.menu(w[1]), r.windows[w[2]], scenarioTheme(w[3])))
	case "attach":
		AttachMenuSubclassForHwnd(r.objects[w[1]].(muda.ContextMenu), r.windows[w[2]])
	case "detach":
		DetachMenuSubclassFromHwnd(r.objects[w[1]].(muda.ContextMenu), r.windows[w[2]])

	// What Windows says.
	case "dump":
		dumpMenu(r.out, r.nativeMenu(w[1]), "")
	case "alive":
		r.printf("%v", win32Call(tIsMenu, r.nativeMenu(w[1])) != 0)
	case "accelerators":
		table := Haccel(r.menu(w[1]))
		if table == 0 {
			r.printf("no table")
			return
		}
		for _, a := range nativeAccelerators(table) {
			r.printf("%d flags=%x key=%x", a.Cmd, a.FVirt, a.Key)
		}

	// Input.
	case "click":
		menu := r.nativeMenu(w[2])
		path := strings.Split(w[3], "/")
		for _, position := range path[:len(path)-1] {
			i, _ := strconv.Atoi(position)
			menu = win32Call(tGetSubMenu, menu, uintptr(i))
		}
		i, _ := strconv.Atoi(path[len(path)-1])
		info, _, _ := menuRow(menu, uint32(i))
		r.printf("answer=%d", System.SendMessageW(r.windows[w[1]], WM_COMMAND, uintptr(info.WID), 0))
	case "command":
		r.printf("answer=%d", System.SendMessageW(r.windows[w[1]], WM_COMMAND, uintptr(number(2, 10)), 0))
	case "key":
		var state [256]byte
		msg := testMSG{hwnd: r.windows[w[2]], message: 0x0100, wparam: uintptr(number(3, 16))}
		for _, modifier := range w[4:] {
			state[map[string]int{"shift": VK_SHIFT, "ctrl": VK_CONTROL, "alt": VK_MENU}[modifier]] = 0x80
			if modifier == "alt" {
				msg.message = 0x0104 // WM_SYSKEYDOWN
			}
		}
		win32Call(tSetKeyboardState, uintptr(unsafe.Pointer(&state)))
		translated := win32Call(tTranslateAcceleratorW, msg.hwnd, Haccel(r.menu(w[1])), uintptr(unsafe.Pointer(&msg)))
		r.printf("translated=%v", translated != 0)
		state = [256]byte{}
		win32Call(tSetKeyboardState, uintptr(unsafe.Pointer(&state)))
	case "popup":
		hwnd := r.windows[w[2]]
		var position dpi.Position
		var x, y float64
		if w[3] == "cursor" {
			win32Call(tSetCursorPos, 300, 300)
		} else if _, err := fmt.Sscanf(w[3][2:], "%f:%f", &x, &y); err != nil {
			panic(err)
		} else if w[3][0] == 'L' {
			position = dpi.LogicalPosition{X: x, Y: y}
		} else {
			position = dpi.PhysicalPosition{X: int32(x), Y: int32(y)}
		}
		testWindows.keys = slices.Clone(w[4:])
		win32Call(tSetTimer, hwnd, 1, 100, 0)
		r.printf("selected=%v", ShowContextMenuForHwnd(r.objects[w[1]].(muda.ContextMenu), hwnd, position))
		win32Call(tKillTimer, hwnd, 1)
	case "pump":
		pump(100 * time.Millisecond)
	case "events":
		for {
			event, ok := muda.MenuEventReceiver().TryRecv()
			if !ok {
				return
			}
			r.printf("%s", event.ID())
		}
	case "hookkeys":
		r.hook = win32Call(tSetWindowsHookExW, 13, testKeyboardHook, System.GetInstanceHandle(), 0) // WH_KEYBOARD_LL
		r.printf("%v", r.hook != 0)
	case "hookedkeys":
		pump(200 * time.Millisecond)
		win32Call(tUnhookWindowsHookEx, r.hook)
		r.printf("%s", strings.Join(testWindows.hooked, " "))
		testWindows.hooked = nil
	case "dialog":
		r.dialog(w[1], r.windows[w[2]])

	// Drawing.
	case "drawbar":
		r.uah(r.windows[w[1]], WM_UAHDRAWMENU, 0, 0, 640, 60)
	case "drawitem":
		r.uah(r.windows[w[1]], WM_UAHDRAWMENUITEM, uint32(number(2, 10)), uint32(number(3, 16)), 120, 24)
	case "line":
		hwnd := r.windows[w[1]]
		r.printf("answer=%d", System.SendMessageW(hwnd, WM_NCPAINT, 1, 0))
		var client, window RECT
		System.GetClientRect(hwnd, &client)
		System.MapWindowPoints(hwnd, 0, &client)
		System.GetWindowRect(hwnd, &window)
		dc := System.GetWindowDC(hwnd)
		for _, dy := range []int32{-1, 0} {
			pixel := win32Call(tGetPixel, dc, uintptr(client.Left-window.Left+5), uintptr(client.Top-window.Top+dy))
			r.printf("%d: %06x", dy, uint32(pixel))
		}
		System.ReleaseDC(hwnd, dc)
	case "acceleratorfile":
		r.acceleratorFile(w[1])
	default:
		panic("unknown operation " + w[0])
	}
}

func (r *scenarioRunner) dialog(title string, owner HWND) {
	wide := encodeWide(title)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); pump(20 * time.Millisecond) {
		dialog := win32Call(tFindWindowW, 0, uintptr(unsafe.Pointer(&wide[0])))
		if dialog == 0 || win32Call(tIsWindowVisible, dialog) == 0 {
			continue
		}
		text := make([]uint16, 2048)
		label := win32Call(tGetDlgItem, dialog, 0xffff)
		n := win32Call(tGetWindowTextW, label, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
		const gwOwner = 4
		r.printf("%s parent=%v", quoted(string(utf16.Decode(text[:n]))), win32Call(tGetWindow, dialog, gwOwner) == owner)
		System.PostMessageW(dialog, WM_CLOSE, 0, 0)
		for win32Call(tIsWindow, dialog) != 0 {
			pump(10 * time.Millisecond)
		}
		return
	}
	r.printf("no dialog")
}

// acceleratorFile sets every line of a file as an accelerator.
func (r *scenarioRunner) acceleratorFile(name string) {
	text, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		panic(err)
	}
	menu := made(muda.NewMenu(r.backend))
	defer menu.Close()
	item := muda.NewMenuItem(r.backend, "t", true, nil)
	defer item.Close()
	if err := menu.Append(item); err != nil {
		panic(err)
	}
	for line := range strings.Lines(string(text)) {
		line = strings.TrimRight(line, "\r\n")
		if err := item.SetAccelerator(nil); err != nil {
			panic(err)
		}
		if err := setAcceleratorSpec(item, line); err != nil {
			r.printf("%s: error: %v", line, err)
			continue
		}
		a := nativeAccelerators(Haccel(menu))[0]
		_, text, _ := menuRow(Hpopupmenu(menu), 0)
		r.printf("%s: flags=%x key=%x %s", line, a.FVirt, a.Key, quoted(text))
	}
}

// reset destroys the windows first, as the other program does.
func (r *scenarioRunner) reset() {
	for _, w := range r.windows {
		if _, ok := testWindows.names[w]; ok {
			win32Call(tDestroyWindow, w)
		}
	}
	for _, object := range r.objects {
		object.Close()
	}
	clear(r.windows)
	clear(r.objects)
	clear(r.bars)
	pump(20 * time.Millisecond)
	for {
		if _, ok := muda.MenuEventReceiver().TryRecv(); !ok {
			return
		}
	}
}
