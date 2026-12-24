//go:build windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-single-instance 2.5.5, src/platform_impl/windows.rs.
//
// Note: Go runs the hidden target window (<id>-sic / <id>-siw) on a dedicated
// LockOSThread goroutine pumping its own Win32 message queue so SendMessageTimeoutW
// receives WM_COPYDATA immediately both before and during app.Run().
// CreateMutexW reads the 3rd return value (callErr) directly rather than calling
// GetLastError separately, because the Go runtime resets last-error between syscalls.

package tauripluginsingleinstance

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"runtime"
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
	wmQuit     = 0x0012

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
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	user32                      = syscall.NewLazyDLL("user32.dll")
	procCreateMutexW            = kernel32.NewProc("CreateMutexW")
	procReleaseMutex            = kernel32.NewProc("ReleaseMutex")
	procCloseHandle             = kernel32.NewProc("CloseHandle")
	procGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW        = user32.NewProc("RegisterClassExW")
	procCreateWindowExW         = user32.NewProc("CreateWindowExW")
	procDestroyWindow           = user32.NewProc("DestroyWindow")
	procPostMessageW            = user32.NewProc("PostMessageW")
	procFindWindowW             = user32.NewProc("FindWindowW")
	procGetWindowThreadProcID   = user32.NewProc("GetWindowThreadProcessId")
	procAllowSetForegroundWin   = user32.NewProc("AllowSetForegroundWindow")
	procSendMessageTimeoutW     = user32.NewProc("SendMessageTimeoutW")
	procDefWindowProcW          = user32.NewProc("DefWindowProcW")
	procSetWindowLongPtrW       = user32.NewProc("SetWindowLongPtrW")
	procGetWindowLongPtrW       = user32.NewProc("GetWindowLongPtrW")
	procGetMessageW             = user32.NewProc("GetMessageW")
	procTranslateMessage        = user32.NewProc("TranslateMessage")
	procDispatchMessageW        = user32.NewProc("DispatchMessageW")
	procPostQuitMessage         = user32.NewProc("PostQuitMessage")
)

type copyDataStruct struct {
	dwData uintptr
	cbData uint32
	lpData uintptr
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

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

type winUserData struct {
	app      *tauri.AppHandle
	callback Callback
}

var (
	winProcOnce sync.Once
	winProcPtr  uintptr
	winDataMu   sync.RWMutex
	winDataMap  = map[uintptr]*winUserData{}
)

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

func (l *windowsInstanceLock) Close() {
	if l.hwnd != 0 {
		_, _, _ = procPostMessageW.Call(l.hwnd, wmDestroy, 0, 0)
	}
	if l.mutex != 0 {
		_, _, _ = procReleaseMutex.Call(l.mutex)
		_, _, _ = procCloseHandle.Call(l.mutex)
		l.mutex = 0
	}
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
		return 0
	case wmCopyData:
		cds := atPtr[copyDataStruct](lparam)
		if cds == nil {
			return 1
		}
		var raw []byte
		if cds.lpData != 0 && cds.cbData > 0 {
			raw = unsafe.Slice(atPtr[byte](cds.lpData), int(cds.cbData))
		}
		if args, cwd, ok := decodeCopyData(cds.dwData, raw); ok {
			winDataMu.RLock()
			ud := winDataMap[hwnd]
			winDataMu.RUnlock()
			if ud != nil && ud.callback != nil {
				ud.callback(ud.app, args, cwd)
			}
		}
		return 1
	case wmDestroy:
		winDataMu.Lock()
		delete(winDataMap, hwnd)
		winDataMu.Unlock()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	default:
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
		return ret
	}
}

func platformInit(cb Callback, _ *string) *tauri.Plugin {
	return &tauri.Plugin{
		Name: "single-instance",
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			id := app.Config().Identifier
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
					var b strings.Builder
					b.WriteString(cwd)
					for _, a := range os.Args {
						b.WriteByte(0)
						b.WriteString(a)
					}
					data := []byte(b.String())
					cds := copyDataStruct{
						dwData: wmCopyDataSingleInstanceDataNUL,
						cbData: uint32(len(data)),
						lpData: uintptr(unsafe.Pointer(&data[0])),
					}
					sent, _, sendErr := procSendMessageTimeoutW.Call(
						hwnd,
						wmCopyData,
						0,
						uintptr(unsafe.Pointer(&cds)),
						smtoNormal,
						forwardTimeoutMs,
						0,
					)
					if sent == 0 {
						slog.Warn("single_instance failed to forward arguments to the running instance", "error", sendErr)
					}
				} else {
					slog.Warn("single_instance detected an existing instance mutex, but the target window was not found within 1000ms")
				}
				app.CleanupBeforeExit()
				os.Exit(0)
			}

			ready := make(chan uintptr, 1)
			go func() {
				runtime.LockOSThread()
				defer runtime.UnlockOSThread()
				hinst, _, _ := procGetModuleHandleW.Call(0)
				cls := wndClassExW{
					cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
					lpfnWndProc:   getWinProc(),
					hInstance:     hinst,
					lpszClassName: &className[0],
				}
				_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&cls)))
				exStyle := uintptr(wsExNoActivate | wsExTransparent | wsExLayered | wsExToolWindow)
				hwnd, _, _ := procCreateWindowExW.Call(
					exStyle,
					uintptr(unsafe.Pointer(&className[0])),
					uintptr(unsafe.Pointer(&windowName[0])),
					wsOverlapped,
					0, 0, 0, 0,
					0, 0, hinst, 0,
				)
				if hwnd != 0 {
					winDataMu.Lock()
					winDataMap[hwnd] = &winUserData{app: app, callback: cb}
					winDataMu.Unlock()
					_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlStyle, wsVisible|wsPopup)
				}
				ready <- hwnd
				if hwnd == 0 {
					return
				}
				var m winMsg
				for {
					ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
					if int32(ret) <= 0 {
						break
					}
					_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
					_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
				}
			}()
			hwnd := <-ready
			manageInstanceLock(app, &windowsInstanceLock{mutex: hmutex, hwnd: hwnd})
			return nil
		},
	}
}
