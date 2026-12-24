package rustpath

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestScratchToasts(t *testing.T) {
	run := func(dir string, env []string, name string, args ...string) {
		c := exec.Command(name, args...)
		c.Dir, c.Env = dir, append(os.Environ(), env...)
		out, err := c.CombinedOutput()
		fmt.Printf("== %s %v: %v\n%s\n", name, args, err, out)
	}
	base := "../notifyrust/winrtnotification"
	run(base+"/testdata/handlers-oracle", nil, "cargo", "run", "--release", "--locked")
	run(base, []string{"GOURI_GUI_TESTS=1"}, "go", "test", "-count=1", "-v", "-run", "TestScratchHandlers", ".")
}

// Which numbers have the buttons of a message box?
func TestScratchMessageBox(t *testing.T) {
	user32 := syscall.NewLazyDLL("user32.dll")
	call := func(name string, args ...uintptr) uintptr {
		r, _, _ := user32.NewProc(name).Call(args...)
		return r
	}
	for _, style := range []uintptr{0, 1, 3, 4} {
		title, _ := syscall.UTF16PtrFromString(fmt.Sprintf("scratch box %d", style))
		done := make(chan uintptr, 1)
		go func() { done <- call("MessageBoxW", 0, uintptr(unsafe.Pointer(title)), uintptr(unsafe.Pointer(title)), style) }()
		var box uintptr
		for range 200 {
			if box = call("FindWindowW", 0, uintptr(unsafe.Pointer(title))); box != 0 && call("IsWindowVisible", box) != 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		class, _ := syscall.UTF16PtrFromString("Button")
		var ids []uintptr
		for b := uintptr(0); ; {
			if b = call("FindWindowExW", box, b, uintptr(unsafe.Pointer(class)), 0); b == 0 {
				break
			}
			ids = append(ids, call("GetDlgCtrlID", b))
		}
		fmt.Printf("style %d: buttons %v\n", style, ids)
		for _, id := range append([]uintptr{1}, ids...) {
			call("PostMessageW", box, 0x0111, id, 0)
			select {
			case r := <-done:
				fmt.Printf("style %d: command %d ends it with %d\n", style, id, r)
			case <-time.After(2 * time.Second):
				fmt.Printf("style %d: command %d does nothing\n", style, id)
				continue
			}
			break
		}
	}
}
