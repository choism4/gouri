package guitest

import (
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var (
	user32                         = syscall.NewLazyDLL("user32.dll")
	procSetForegroundWindow        = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId   = user32.NewProc("GetWindowThreadProcessId")
	procGetClassNameW              = user32.NewProc("GetClassNameW")
	procSendInput                  = user32.NewProc("SendInput")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
)

// keyInput is INPUT with a KEYBDINPUT on 64-bit Windows.
type keyInput struct {
	typ   uint32
	_     uint32
	vk    uint16
	scan  uint16
	flags uint32
	time  uint32
	extra uintptr
	_     [8]byte
}

const (
	inputKeyboard = 1
	keyUp         = 0x2
	vkMenu        = 0x12
	vkUnassigned  = 0xE8
)

// Foreground makes hwnd the foreground window, so that keys which a test sends reach it.
// It fails t with the name of the window in front if that does not work.
//
// SetForegroundWindow alone is not enough, for two reasons. Windows refuses it to a process
// that did not get the last input. And after the window in front was closed, the desktop
// can stay with another one, on the hosted runners a dialog of the system: the call then
// succeeds, but GetForegroundWindow goes on naming that dialog until the next input
// arrives. A press of Alt ends both. It is sent only while another window is in front, and
// with an unassigned key inside it, because Alt alone opens the menu of the window it
// reaches.
func Foreground(t testing.TB, hwnd uintptr) {
	t.Helper()
	refuseHeadless(t, "guitest.Foreground")
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		_, _, _ = procSetForegroundWindow.Call(hwnd)
		if fg, _, _ := procGetForegroundWindow.Call(); fg == hwnd {
			return
		}
		keys := [...]keyInput{
			{typ: inputKeyboard, vk: vkMenu},
			{typ: inputKeyboard, vk: vkUnassigned},
			{typ: inputKeyboard, vk: vkUnassigned, flags: keyUp},
			{typ: inputKeyboard, vk: vkMenu, flags: keyUp},
		}
		n, _, err := procSendInput.Call(uintptr(len(keys)), uintptr(unsafe.Pointer(&keys[0])), unsafe.Sizeof(keys[0]))
		if int(n) != len(keys) {
			t.Fatalf("SendInput took %d of %d events: %v", n, len(keys), err)
		}
	}
	t.Fatalf("window %#x never became the foreground window; in front is %s", hwnd, ForegroundWindow())
}

// ForegroundWindow describes the window in front: its handle, class and program.
func ForegroundWindow() string {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "no window"
	}
	var class [256]uint16
	_, _, _ = procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return fmt.Sprintf("%#x (class %q, %s)", hwnd, syscall.UTF16ToString(class[:]), program(pid))
}

func program(pid uint32) string {
	const queryLimitedInformation = 0x1000
	p, err := syscall.OpenProcess(queryLimitedInformation, false, pid)
	if err != nil {
		return fmt.Sprintf("process %d", pid)
	}
	defer func() { _ = syscall.CloseHandle(p) }()
	var path [1024]uint16
	n := uint32(len(path))
	_, _, _ = procQueryFullProcessImageNameW.Call(uintptr(p), 0, uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&n)))
	return fmt.Sprintf("process %d %s", pid, strings.TrimSuffix(filepath.Base(syscall.UTF16ToString(path[:])), "."))
}
