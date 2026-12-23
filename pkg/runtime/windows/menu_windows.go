//go:build windows

package windows

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

const (
	WM_COMMAND = 0x0111

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfPopup     = 0x00000010
	mfGrayed    = 0x00000001
	mfChecked   = 0x00000008

	// Command IDs of the declarative core menu (App.SetMenu). Plugin menus use their
	// own range below this; a window has at most one menu bar, and handlers check the
	// bar actually attached to the window before claiming a command.
	coreMenuFirstCmdID = 0x8000
)

var (
	procCreateMenu      = syswin32.User32DLL.NewProc("CreateMenu")
	procCreatePopupMenu = syswin32.User32DLL.NewProc("CreatePopupMenu")
	procAppendMenuW     = syswin32.User32DLL.NewProc("AppendMenuW")
	procSetMenu         = syswin32.User32DLL.NewProc("SetMenu")
	procGetMenu         = syswin32.User32DLL.NewProc("GetMenu")
	procDrawMenuBar     = syswin32.User32DLL.NewProc("DrawMenuBar")
	procDestroyMenu     = syswin32.User32DLL.NewProc("DestroyMenu")
	procSendInput       = syswin32.User32DLL.NewProc("SendInput")
)

// MenuCommandHandler handles a WM_COMMAND menu selection on a Gouri window. It runs on
// the window's UI thread and returns true when it owns the command.
type MenuCommandHandler func(hwnd uintptr, cmdID uint16) bool

// WindowLifecycleHandler observes Gouri window creation and destruction (UI thread).
type WindowLifecycleHandler func(hwnd uintptr, label string)

type hookEntry[T any] struct {
	id uint64
	fn T
}

var (
	hooksMu        sync.RWMutex
	hookNextID     atomic.Uint64
	menuCmdHooks   []hookEntry[MenuCommandHandler]
	winCreateHooks []hookEntry[WindowLifecycleHandler]
	winDestroyHook []hookEntry[WindowLifecycleHandler]
)

func addHook[T any](list *[]hookEntry[T], fn T) func() {
	id := hookNextID.Add(1)
	hooksMu.Lock()
	*list = append(*list, hookEntry[T]{id: id, fn: fn})
	hooksMu.Unlock()
	return func() {
		hooksMu.Lock()
		defer hooksMu.Unlock()
		for i, h := range *list {
			if h.id == id {
				*list = append((*list)[:i:i], (*list)[i+1:]...)
				return
			}
		}
	}
}

// AddMenuCommandHandler registers fn for menu-bar selections on Gouri windows.
func AddMenuCommandHandler(fn MenuCommandHandler) (remove func()) {
	return addHook(&menuCmdHooks, fn)
}

// AddWindowCreatedHandler registers fn to run on the UI thread after each Gouri
// window is created (before its WebView2 controller exists).
func AddWindowCreatedHandler(fn WindowLifecycleHandler) (remove func()) {
	return addHook(&winCreateHooks, fn)
}

// AddWindowDestroyedHandler registers fn to run on the UI thread when a Gouri window
// is destroyed (its menu bar is destroyed with it).
func AddWindowDestroyedHandler(fn WindowLifecycleHandler) (remove func()) {
	return addHook(&winDestroyHook, fn)
}

func snapshotHooks[T any](list []hookEntry[T]) []T {
	hooksMu.RLock()
	defer hooksMu.RUnlock()
	out := make([]T, len(list))
	for i, h := range list {
		out[i] = h.fn
	}
	return out
}

// WindowHWNDs returns label -> HWND for every live Gouri window.
func WindowHWNDs() map[string]uintptr {
	hwndRegistryMu.RLock()
	defer hwndRegistryMu.RUnlock()
	out := make(map[string]uintptr, len(hwndWindows))
	for hwnd, w := range hwndWindows {
		if w != nil {
			out[w.id] = hwnd
		}
	}
	return out
}

// ErrNotGouriWindow is returned for an HWND that is not (or no longer) a live Gouri window.
var ErrNotGouriWindow = errors.New("not a Gouri window")

// RunOnWindowThread runs fn synchronously on the UI thread that owns hwnd.
func RunOnWindowThread(hwnd uintptr, fn func()) error {
	hwndRegistryMu.RLock()
	w := hwndWindows[hwnd]
	hwndRegistryMu.RUnlock()
	if w == nil || w.app == nil {
		return fmt.Errorf("windows: HWND %#x: %w", hwnd, ErrNotGouriWindow)
	}
	return w.app.dispatchMainSync(fn)
}

// SetWindowMenuBar attaches hMenu (0 removes the bar) to hwnd. Must run on the
// window's UI thread (see RunOnWindowThread). The client area shrinks by the bar
// height, so the WebView2 bounds are refreshed.
func SetWindowMenuBar(hwnd, hMenu uintptr) error {
	if r, _, err := procSetMenu.Call(hwnd, hMenu); r == 0 {
		return fmt.Errorf("SetMenu(%#x): %v", hwnd, err)
	}
	_, _, _ = procDrawMenuBar.Call(hwnd)
	hwndRegistryMu.RLock()
	w := hwndWindows[hwnd]
	hwndRegistryMu.RUnlock()
	if w != nil {
		w.resizeWebViewToClient()
	}
	return nil
}

// AttachedMenuBar returns the menu bar currently attached to hwnd.
func AttachedMenuBar(hwnd uintptr) uintptr {
	h, _, _ := procGetMenu.Call(hwnd)
	return h
}

func dispatchMenuCommand(hwnd uintptr, cmdID uint16) bool {
	for _, fn := range snapshotHooks(menuCmdHooks) {
		if fn != nil && fn(hwnd, cmdID) {
			return true
		}
	}
	return false
}

func notifyWindowCreated(hwnd uintptr, label string) {
	for _, fn := range snapshotHooks(winCreateHooks) {
		if fn != nil {
			fn(hwnd, label)
		}
	}
}

func notifyWindowDestroyed(hwnd uintptr, label string) {
	for _, fn := range snapshotHooks(winDestroyHook) {
		if fn != nil {
			fn(hwnd, label)
		}
	}
}

// --- Declarative core menu (App.SetMenu / WithMenu) ---

type coreMenuAction struct {
	id   string
	role string
}

type coreMenuBar struct {
	hMenu     uintptr
	actions   map[uint16]coreMenuAction
	accels    []WindowAccelerator
	accelErrs []error
}

// isEditRole reports roles that act by re-sending their own shortcut to the web
// view; they get no accelerator entry, or the forwarded key would loop.
func isEditRole(role string) bool {
	_, ok := EditRoleShortcut(role)
	return ok
}

// NormalizeMenuRole lowercases a core.MenuItem role and strips separators.
func NormalizeMenuRole(role string) string {
	return strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.TrimSpace(role)))
}

// CoreMenuLabel returns the Win32 menu text for item, including the accelerator hint.
func CoreMenuLabel(item core.MenuItem) string {
	label := strings.TrimSpace(item.Label)
	if label == "" {
		label = item.ID
	}
	if label == "" {
		label = item.Role
	}
	if accel := strings.TrimSpace(item.Accelerator); accel != "" {
		accel = strings.NewReplacer("CmdOrCtrl", "Ctrl", "CommandOrControl", "Ctrl", "Cmd", "Ctrl", "Command", "Ctrl").Replace(accel)
		label += "\t" + accel
	}
	return label
}

// buildCoreMenuBar creates a Win32 menu bar for items. Must run on the UI thread.
func buildCoreMenuBar(items []core.MenuItem) (*coreMenuBar, error) {
	bar, _, err := procCreateMenu.Call()
	if bar == 0 {
		return nil, fmt.Errorf("CreateMenu: %v", err)
	}
	mb := &coreMenuBar{hMenu: bar, actions: make(map[uint16]coreMenuAction)}
	next := uint16(coreMenuFirstCmdID)
	var populate func(parent uintptr, specs []core.MenuItem) error
	populate = func(parent uintptr, specs []core.MenuItem) error {
		for _, spec := range specs {
			role := NormalizeMenuRole(spec.Role)
			if role == "separator" {
				_, _, _ = procAppendMenuW.Call(parent, mfSeparator, 0, 0)
				continue
			}
			label := CoreMenuLabel(spec)
			if label == "" {
				continue
			}
			flags := uintptr(mfString)
			if !spec.IsEnabled() {
				flags |= mfGrayed
			}
			if spec.Checked != nil && *spec.Checked {
				flags |= mfChecked
			}
			text := syswin32.UTF16Ptr(label)
			if len(spec.Submenu) > 0 {
				sub, _, subErr := procCreatePopupMenu.Call()
				if sub == 0 {
					return fmt.Errorf("CreatePopupMenu: %v", subErr)
				}
				if err := populate(sub, spec.Submenu); err != nil {
					return err
				}
				if r, _, aErr := procAppendMenuW.Call(parent, flags|mfPopup, sub, uintptr(unsafe.Pointer(text))); r == 0 {
					return fmt.Errorf("AppendMenuW(%q): %v", label, aErr)
				}
				continue
			}
			cmd := next
			next++
			mb.actions[cmd] = coreMenuAction{id: spec.ID, role: role}
			if accel := strings.TrimSpace(spec.Accelerator); accel != "" && !isEditRole(role) {
				if parsed, pErr := ParseMenuAccelerator(accel); pErr != nil {
					mb.accelErrs = append(mb.accelErrs, fmt.Errorf("menu item %q: %w", label, pErr))
				} else {
					mb.accels = append(mb.accels, WindowAccelerator{Accel: parsed, Cmd: cmd})
				}
			}
			if r, _, aErr := procAppendMenuW.Call(parent, flags, uintptr(cmd), uintptr(unsafe.Pointer(text))); r == 0 {
				return fmt.Errorf("AppendMenuW(%q): %v", label, aErr)
			}
		}
		return nil
	}
	if err := populate(bar, items); err != nil {
		_, _, _ = procDestroyMenu.Call(bar)
		return nil, err
	}
	return mb, nil
}

// applyCoreMenuOnMain installs the App's declarative menu bar on w (UI thread).
func (a *App) applyCoreMenuOnMain(w *Window) {
	a.mu.RLock()
	items := append([]core.MenuItem(nil), a.menuItems...)
	a.mu.RUnlock()

	w.mu.Lock()
	hwnd := w.hwnd
	old := w.coreMenu
	w.mu.Unlock()
	if hwnd == 0 {
		return
	}
	var mb *coreMenuBar
	if len(items) > 0 {
		var err error
		if mb, err = buildCoreMenuBar(items); err != nil {
			a.logger.Error("windows_menu_build_failed", "window", w.id, "error", err.Error())
			return
		}
	}
	var hMenu uintptr
	if mb != nil {
		hMenu = mb.hMenu
	}
	if old == nil && hMenu == 0 {
		return
	}
	if mb != nil {
		for _, aErr := range mb.accelErrs {
			a.logger.Error("windows_menu_accelerator_invalid", "window", w.id, "error", aErr.Error())
		}
	}
	if err := SetWindowMenuBar(hwnd, hMenu); err != nil {
		a.logger.Error("windows_menu_attach_failed", "window", w.id, "error", err.Error())
		if mb != nil {
			_, _, _ = procDestroyMenu.Call(mb.hMenu)
		}
		return
	}
	if _, err := w.open(); err != nil {
		// Changing the menu bar resizes the client area, and a resize hook closed
		// the window. Its attached menu was destroyed with it.
		if old != nil {
			_, _, _ = procDestroyMenu.Call(old.hMenu)
		}
		return
	}
	var accels []WindowAccelerator
	if mb != nil {
		accels = mb.accels
	}
	if err := SetWindowAccelerators(hwnd, "core", accels); err != nil {
		a.logger.Error("windows_menu_accelerators_failed", "window", w.id, "error", err.Error())
	}
	w.mu.Lock()
	w.coreMenu = mb
	w.mu.Unlock()
	if old != nil {
		_, _, _ = procDestroyMenu.Call(old.hMenu)
	}
}

// handleCoreMenuCommand runs on the UI thread for WM_COMMAND on w.
func (a *App) handleCoreMenuCommand(w *Window, hwnd uintptr, cmdID uint16) bool {
	w.mu.Lock()
	mb := w.coreMenu
	w.mu.Unlock()
	if mb == nil || AttachedMenuBar(hwnd) != mb.hMenu {
		return false
	}
	act, ok := mb.actions[cmdID]
	if !ok {
		return false
	}
	switch act.role {
	case "quit":
		go a.RequestExit()
		return true
	case "close":
		go func() { _ = w.Close() }()
		return true
	case "minimize", "hide":
		go func() { _ = w.Minimize() }()
		return true
	case "zoom":
		go func() { _ = w.ToggleMaximize() }()
		return true
	case "togglefullscreen":
		go func() { _ = w.SetFullscreen(!w.IsFullscreen()) }()
		return true
	case "undo", "redo", "cut", "copy", "paste", "selectall":
		// Edit roles act on the focused page element, like muda's predefined items:
		// the menu loop has ended and focus is back in WebView2, so replay the
		// standard shortcut as keyboard input.
		if err := sendEditShortcut(act.role); err != nil {
			a.logger.Error("windows_menu_edit_role_failed", "role", act.role, "error", err.Error())
		}
		return true
	}
	if act.id == "" {
		return true
	}
	a.mu.RLock()
	handler := a.menuHandler
	a.mu.RUnlock()
	if handler != nil {
		go func(id string) {
			defer func() {
				if r := recover(); r != nil {
					a.Logger().Error("menu_handler_panic", "id", id, "panic", fmt.Sprintf("%v", r))
				}
			}()
			handler(id)
		}(act.id)
	}
	go func(id string) {
		if err := a.Emit("menu-event", map[string]any{"id": id}); err != nil {
			a.Logger().Error("menu_event_emit_failed", "id", id, "error", err.Error())
		}
	}(act.id)
	return true
}

type keybdInput struct {
	typ     uint32
	_       uint32
	wVk     uint16
	wScan   uint16
	dwFlags uint32
	time    uint32
	extra   uintptr
	_       [8]byte
}

// EditRoleShortcut returns the Ctrl(+Shift) shortcut virtual keys for an edit role.
func EditRoleShortcut(role string) (vks []uint16, ok bool) {
	const vkControl, vkShift = 0x11, 0x10
	switch role {
	case "undo":
		return []uint16{vkControl, 'Z'}, true
	case "redo":
		return []uint16{vkControl, vkShift, 'Z'}, true
	case "cut":
		return []uint16{vkControl, 'X'}, true
	case "copy":
		return []uint16{vkControl, 'C'}, true
	case "paste":
		return []uint16{vkControl, 'V'}, true
	case "selectall":
		return []uint16{vkControl, 'A'}, true
	}
	return nil, false
}

func sendEditShortcut(role string) error {
	vks, ok := EditRoleShortcut(role)
	if !ok {
		return fmt.Errorf("no shortcut for role %q", role)
	}
	const inputKeyboard, keyUp = 1, 0x0002
	in := make([]keybdInput, 0, len(vks)*2)
	for _, vk := range vks {
		in = append(in, keybdInput{typ: inputKeyboard, wVk: vk})
	}
	for i := len(vks) - 1; i >= 0; i-- {
		in = append(in, keybdInput{typ: inputKeyboard, wVk: vks[i], dwFlags: keyUp})
	}
	n, _, err := procSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(n) != len(in) {
		return fmt.Errorf("SendInput injected %d of %d events: %v", n, len(in), err)
	}
	return nil
}
