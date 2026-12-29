//go:build windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-single-instance 2.5.5, src/platform_impl/windows.rs.
//
// The hidden target window (<id>-sic / <id>-siw) belongs to the thread that runs the
// setup of the plugins, the main thread, whose event loop gives it its messages. The
// callback therefore runs there too, and a second instance waits for the loop.
// CreateMutexW reads the 3rd return value (callErr) directly rather than calling
// GetLastError separately, because the Go runtime resets last-error between syscalls.

package tauripluginsingleinstance

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tauri"
)

const (
	wmCopyDataSingleInstanceData    uintptr = 1542
	wmCopyDataSingleInstanceDataNUL uintptr = 1543

	forwardTimeoutMs uintptr = 10_000

	errorAlreadyExists syscall.Errno = 183

	wmCreate   = 0x0001
	wmDestroy  = 0x0002
	wmCopyData = 0x004A

	gwlStyle     = ^uintptr(16 - 1) // -16
	gwlpUserData = ^uintptr(21 - 1) // -21

	wsOverlapped = 0x00000000
	wsPopup      = 0x80000000
	wsVisible    = 0x10000000

	wsExToolWindow  = 0x00000080
	wsExLayered     = 0x00080000
	wsExTransparent = 0x00000020
	wsExNoActivate  = 0x08000000

	smtoNormal = 0x0000
)

var (
	kernel32                  = syscall.NewLazyDLL("kernel32.dll")
	user32                    = syscall.NewLazyDLL("user32.dll")
	procCreateMutexW          = kernel32.NewProc("CreateMutexW")
	procReleaseMutex          = kernel32.NewProc("ReleaseMutex")
	procCloseHandle           = kernel32.NewProc("CloseHandle")
	procGetModuleHandleW      = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW      = user32.NewProc("RegisterClassExW")
	procCreateWindowExW       = user32.NewProc("CreateWindowExW")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procFindWindowW           = user32.NewProc("FindWindowW")
	procGetWindowThreadProcID = user32.NewProc("GetWindowThreadProcessId")
	procAllowSetForegroundWin = user32.NewProc("AllowSetForegroundWindow")
	procSendMessageTimeoutW   = user32.NewProc("SendMessageTimeoutW")
	procDefWindowProcW        = user32.NewProc("DefWindowProcW")
	procSetWindowLongPtrW     = user32.NewProc(windowLong("SetWindowLong"))
	procGetWindowLongPtrW     = user32.NewProc(windowLong("GetWindowLong"))
)

// windowLong is the function for a value as wide as a pointer: 32-bit Windows has
// only SetWindowLongW and GetWindowLongW, which do the same there.
func windowLong(name string) string {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		return name + "W"
	}
	return name + "PtrW"
}

type copyDataStruct struct {
	dwData uintptr
	cbData uint32
	lpData *byte
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

// winUserData mirrors UserData. The window keeps a number for it, because Windows
// must not hold a pointer of Go.
type winUserData struct {
	app      *tauri.AppHandle
	callback Callback
}

var (
	winProcOnce sync.Once
	winProcPtr  uintptr
	winDataMu   sync.Mutex
	winDataNext uintptr
	winDataMap  = map[uintptr]*winUserData{}
)

// userDataFromHwnd mirrors UserData::from_hwnd.
func userDataFromHwnd(hwnd uintptr) (id uintptr, data *winUserData) {
	id, _, _ = procGetWindowLongPtrW.Call(hwnd, gwlpUserData)
	winDataMu.Lock()
	defer winDataMu.Unlock()
	return id, winDataMap[id]
}

func getWinProc() uintptr {
	winProcOnce.Do(func() {
		winProcPtr = syscall.NewCallback(singleInstanceWndProc)
	})
	return winProcPtr
}

type windowsInstanceLock struct {
	mutex uintptr
	hwnd  uintptr
}

func (l *windowsInstanceLock) ResourceName() string { return "single-instance-lock" }

// Close mirrors <InstanceLock as Drop>::drop. Only the thread that made the window
// can destroy it; AppHandle.CleanupBeforeExit runs there.
func (l *windowsInstanceLock) Close() {
	_, _, _ = procReleaseMutex.Call(l.mutex)
	_, _, _ = procCloseHandle.Call(l.mutex)
	_, _, _ = procDestroyWindow.Call(l.hwnd)
}

func encodeWide(s string) []uint16 {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return []uint16{0}
	}
	return u
}

func decodeCopyData(dwData uintptr, raw []byte) (args []string, cwd string, ok bool) {
	var sep string
	switch dwData {
	case wmCopyDataSingleInstanceDataNUL:
		sep = "\x00"
	case wmCopyDataSingleInstanceData:
		sep = "|"
		if idx := bytes.IndexByte(raw, 0); idx >= 0 {
			raw = raw[:idx]
		}
	default:
		return nil, "", false
	}
	parts := strings.Split(string(raw), sep)
	if len(parts) == 0 {
		return []string{}, "", true
	}
	return parts[1:], parts[0], true
}

func atPtr[T any](p uintptr) *T { return (*T)(*(*unsafe.Pointer)(unsafe.Pointer(&p))) }

func singleInstanceWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch uint32(msg) {
	case wmCreate:
		// CREATESTRUCTW begins with lpCreateParams.
		id := *atPtr[uintptr](lparam)
		_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlpUserData, id)
		return 0
	case wmCopyData:
		cds := atPtr[copyDataStruct](lparam)
		if cds == nil {
			return 1
		}
		var raw []byte
		if cds.lpData != nil {
			raw = unsafe.Slice(cds.lpData, int(cds.cbData))
		}
		if args, cwd, ok := decodeCopyData(cds.dwData, raw); ok {
			if _, data := userDataFromHwnd(hwnd); data != nil {
				data.callback(data.app, args, cwd)
			}
		}
		return 1
	case wmDestroy:
		// No PostQuitMessage: the event loop of the application runs on this thread.
		id, _ := userDataFromHwnd(hwnd)
		winDataMu.Lock()
		delete(winDataMap, id)
		winDataMu.Unlock()
		return 0
	default:
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
		return ret
	}
}

func copyDataPayload(cwd string, args []string, legacy bool) (uintptr, []byte) {
	if legacy {
		// The original receiver reads a C string separated by pipes.
		return wmCopyDataSingleInstanceData, []byte(cwd + "|" + strings.Join(args, "|") + "\x00")
	}
	// Neither the cwd nor an argument can contain a NUL on Windows.
	return wmCopyDataSingleInstanceDataNUL, []byte(strings.Join(append([]string{cwd}, args...), "\x00"))
}

// forwardArguments sends what this instance was started with to the event target
// window of the running one, and waits until its callback has returned.
func forwardArguments(hwnd uintptr, cwd string, args []string, legacy bool) (bool, error) {
	kind, data := copyDataPayload(cwd, args, legacy)
	cds := copyDataStruct{
		dwData: kind,
		cbData: uint32(len(data)),
		lpData: unsafe.SliceData(data),
	}
	sent, _, err := procSendMessageTimeoutW.Call(
		hwnd,
		wmCopyData,
		0,
		uintptr(unsafe.Pointer(&cds)),
		smtoNormal,
		forwardTimeoutMs,
		0,
	)
	return sent != 0, err
}

func platformInit(cb Callback, options instanceOptions) *tauri.Plugin {
	return &tauri.Plugin{
		Name: "single-instance",
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			id := app.Config().Identifier + options.suffix(app)
			className := encodeWide(id + "-sic")
			windowName := encodeWide(id + "-siw")
			mutexName := encodeWide(id + "-sim")

			hmutex, _, callErr := procCreateMutexW.Call(0, 1, uintptr(unsafe.Pointer(&mutexName[0])))
			if callErr == errorAlreadyExists {
				var hwnd uintptr
				for range 40 {
					hwnd, _, _ = procFindWindowW.Call(
						uintptr(unsafe.Pointer(&className[0])),
						uintptr(unsafe.Pointer(&windowName[0])),
					)
					if hwnd != 0 {
						break
					}
					time.Sleep(25 * time.Millisecond)
				}
				if hwnd != 0 {
					var pid uint32
					_, _, _ = procGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
					if pid != 0 {
						_, _, _ = procAllowSetForegroundWin.Call(uintptr(pid))
					}
					cwd, _ := os.Getwd()
					sent, sendErr := forwardArguments(hwnd, cwd, os.Args, before(app.PluginVersion("single-instance"), 5, 4))
					if !sent {
						slog.Warn("single_instance failed to forward arguments to the running instance", "error", sendErr)
					}
				} else {
					slog.Warn("single_instance detected an existing instance mutex, but the target window was not found within 1000ms")
				}
				app.CleanupBeforeExit()
				os.Exit(0)
			}

			hwnd := createEventTargetWindow(className, windowName, &winUserData{app: app, callback: cb})
			manageInstanceLock(app, &windowsInstanceLock{mutex: hmutex, hwnd: hwnd})
			return nil
		},
	}
}

// createEventTargetWindow mirrors create_event_target_window.
func createEventTargetWindow(className, windowName []uint16, data *winUserData) uintptr {
	winDataMu.Lock()
	winDataNext++
	id := winDataNext
	winDataMap[id] = data
	winDataMu.Unlock()

	hinst, _, _ := procGetModuleHandleW.Call(0)
	cls := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   getWinProc(),
		hInstance:     hinst,
		lpszClassName: &className[0],
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&cls)))
	// WS_EX_TOOLWINDOW prevents this window from ever showing up in the taskbar. Without
	// it, it does not show up at first but can later, for example when Explorer restarts.
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExNoActivate|wsExTransparent|wsExLayered|wsExToolWindow,
		uintptr(unsafe.Pointer(&className[0])),
		uintptr(unsafe.Pointer(&windowName[0])),
		wsOverlapped,
		0, 0, 0, 0,
		0, 0, hinst, id,
	)
	// The window technically has to be visible to receive WM_PAINT messages, but it is
	// not displayed to the user because of the LAYERED style.
	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlStyle, wsVisible|wsPopup)
	return hwnd
}
