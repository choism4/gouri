package webview2

import (
	"bytes"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

var scriptWebView **[slotWebViewExecuteScript + 1]uintptr // on the heap

// Every answer to a page goes through ExecuteScript. The text is only an address by then,
// so a collection inside the call must not take it.
func TestAScriptSurvivesACollection(t *testing.T) {
	script := strings.Repeat("answer(1);", 20)
	size := 2 * (len(script) + 1)
	var got string
	var vtable [slotWebViewExecuteScript + 1]uintptr
	vtable[slotWebViewExecuteScript] = syscall.NewCallback(func(_, text, _ uintptr) uintptr {
		runtime.GC()
		runtime.GC()
		var others [][]byte // in the place of what was freed
		for range 5000 {
			others = append(others, bytes.Repeat([]byte("x"), size))
		}
		got = win32.UTF16PtrToString((*uint16)(win32.PtrFromUintptr(text)))
		runtime.KeepAlive(others)
		return 0
	})
	table := &vtable
	scriptWebView = &table
	view := webView2{comObject{unsafe.Pointer(scriptWebView)}}
	for range 20 {
		if err := view.ExecuteScript(script, func(HRESULT, string) HRESULT { return 0 }); err != nil {
			t.Fatal(err)
		}
		if got != script {
			t.Fatalf("the web view got %.60q, want %.60q", got, script)
		}
	}
}
