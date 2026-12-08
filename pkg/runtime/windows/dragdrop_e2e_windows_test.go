//go:build windows

package windows

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

var (
	e2eShell32                     = syscall.NewLazyDLL("shell32.dll")
	e2eSHCreateItemFromParsingName = e2eShell32.NewProc("SHCreateItemFromParsingName")
	e2eClientToScreen              = e2eUser32.NewProc("ClientToScreen")

	e2eIIDShellItem  = MustParseGUID("{43826D1E-E718-42EE-BC55-A1E261C37BFE}")
	e2eIIDDataObject = MustParseGUID("{0000010E-0000-0000-C000-000000000046}")
	e2eBHIDDataObj   = MustParseGUID("{B8C0BD9F-ED24-455C-83E6-D5390C4FE8C4}")
)

// The page records the tauri://drag-* events it receives in document.title.
const dragDropPage = `<!doctype html><html><head><title>none</title></head><body><script>
var log = [];
["drag-enter", "drag-over", "drag-drop", "drag-leave"].forEach(function (name) {
  window.addEventListener("gouri://tauri://" + name, function (e) {
    log.push({ name: name, detail: e.detail });
    document.title = "dd:" + JSON.stringify(log);
  });
});
</script></body></html>`

type e2eDragEvent struct {
	Name   string `json:"name"`
	Detail *struct {
		Paths    []string `json:"paths"`
		Position struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
		} `json:"position"`
	} `json:"detail"`
}

func fileDataObject(t *testing.T, path string) uintptr {
	t.Helper()
	var item uintptr
	hr, _, _ := e2eSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(utf16Ptr(path))), 0, uintptr(unsafe.Pointer(&e2eIIDShellItem)), uintptr(unsafe.Pointer(&item)))
	if !SucceededHRESULT(hr) || item == 0 {
		t.Fatalf("SHCreateItemFromParsingName: HRESULT 0x%08x", uint32(hr))
	}
	defer comRelease(ptrFromUintptr(item))
	var obj uintptr
	if hr := dropComCall(item, 3, 0, uintptr(unsafe.Pointer(&e2eBHIDDataObj)), uintptr(unsafe.Pointer(&e2eIIDDataObject)), uintptr(unsafe.Pointer(&obj))); !SucceededHRESULT(hr) || obj == 0 {
		t.Fatalf("IShellItem::BindToHandler(BHID_DataObject): HRESULT 0x%08x", uint32(hr))
	}
	t.Cleanup(func() { comRelease(ptrFromUintptr(obj)) })
	return obj
}

func dragEvents(t *testing.T, h *e2eApp, w *Window, n int) []e2eDragEvent {
	t.Helper()
	var title string
	var events []e2eDragEvent
	waitFor(t, 10e9, "drag events in the page", func() bool {
		title = documentTitleE2E(h, w)
		if !strings.HasPrefix(title, "dd:") {
			return false
		}
		events = nil
		return json.Unmarshal([]byte(strings.TrimPrefix(title, "dd:")), &events) == nil && len(events) >= n
	})
	return events
}

func documentTitleE2E(h *e2eApp, w *Window) string {
	var title string
	h.onMain(func() {
		w.mu.Lock()
		wv := w.webView
		w.mu.Unlock()
		if wv == nil {
			return
		}
		var raw *uint16
		if hr, _, _ := comSyscall(wv.Vtbl.GetDocumentTitle, uintptr(unsafe.Pointer(wv)), uintptr(unsafe.Pointer(&raw))); SucceededHRESULT(hr) {
			title = takeCOMString(raw)
		}
	})
	return title
}

// Regression: only the parent HWND called DragAcceptFiles, but WebView2's child
// windows own the OLE drop target, so WM_DROPFILES never arrived and no
// tauri://drag-* event was ever emitted for OS file drops.
func TestE2EFileDropEmitsDragEvents(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "drop", dragDropPage, core.WindowOptions{})
	hwnd := w.HWND()

	// The WebView2 child windows' drop targets are wrapped by the runtime.
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("window tree under %#x:\n%s", hwnd, describeWindowTree(hwnd))
		}

	})
	var target uintptr
	waitFor(t, 10e9, "Gouri drop target registered on a WebView2 child window", func() bool {
		h.onMain(func() {
			dropMu.Lock()
			defer dropMu.Unlock()
			if regs := dropByHWND[hwnd]; len(regs) > 0 {
				target = regs[0].target
			}
		})
		return target != 0
	})

	// WebView2 must not accept external drops itself (it would navigate to the file
	// and hide the drag from the registered target).
	h.onMain(func() {
		w.mu.Lock()
		ctrl := w.controller
		w.mu.Unlock()
		var c4 uintptr
		hr, _, _ := comSyscall(ctrl.Vtbl.QueryInterface, uintptr(unsafe.Pointer(ctrl)), uintptr(unsafe.Pointer(&iidController4)), uintptr(unsafe.Pointer(&c4)))
		if !SucceededHRESULT(hr) || c4 == 0 {
			t.Errorf("QueryInterface(Controller4): HRESULT 0x%08x", uint32(hr))
			return
		}
		defer comRelease(ptrFromUintptr(c4))
		var allow int32 = 1
		dropComCall(c4, slotController4GetAllowExternalDrop, uintptr(unsafe.Pointer(&allow)))
		if allow != 0 {
			t.Errorf("AllowExternalDrop = %d, want 0", allow)
		}
	})

	file := filepath.Join(t.TempDir(), "dropped.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	obj := fileDataObject(t, file)

	pt := POINT{X: 30, Y: 40}
	e2eClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	packed := uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32

	var effects [3]uint32
	h.onMain(func() {
		effects[0] = 7
		dropComCall(target, slotIDropTargetDragEnter, obj, 0, packed, uintptr(unsafe.Pointer(&effects[0])))
		effects[1] = 7
		dropComCall(target, slotIDropTargetDragOver, 0, packed, uintptr(unsafe.Pointer(&effects[1])))
		effects[2] = 7
		dropComCall(target, slotIDropTargetDrop, obj, 0, packed, uintptr(unsafe.Pointer(&effects[2])))
	})
	for i, e := range effects {
		if e != dropEffectCopy {
			t.Errorf("drop effect[%d] = %d, want DROPEFFECT_COPY", i, e)
		}
	}

	events := dragEvents(t, h, w, 3)
	names := make([]string, len(events))
	for i, e := range events {
		names[i] = e.Name
	}
	if strings.Join(names, ",") != "drag-enter,drag-over,drag-drop" {
		t.Fatalf("events = %v, want drag-enter,drag-over,drag-drop", names)
	}
	for _, e := range []e2eDragEvent{events[0], events[2]} {
		if e.Detail == nil || len(e.Detail.Paths) != 1 || !strings.EqualFold(filepath.Base(e.Detail.Paths[0]), "dropped.txt") {
			t.Fatalf("%s paths = %+v, want [%s]", e.Name, e.Detail, file)
		}
	}
	for _, e := range events {
		if e.Detail == nil || e.Detail.Position.X != 30 || e.Detail.Position.Y != 40 {
			t.Fatalf("%s position = %+v, want physical client (30, 40)", e.Name, e.Detail)
		}
	}

	// A cancelled file drag ends with drag-leave.
	h.onMain(func() {
		var eff uint32
		dropComCall(target, slotIDropTargetDragEnter, obj, 0, packed, uintptr(unsafe.Pointer(&eff)))
		dropComCall(target, slotIDropTargetDragLeave)
	})
	events = dragEvents(t, h, w, 5)
	if events[3].Name != "drag-enter" || events[4].Name != "drag-leave" || events[4].Detail != nil {
		t.Fatalf("cancelled drag events = %+v, want drag-enter then drag-leave(null)", events[3:])
	}
}

var (
	e2eEnumChildWindows = e2eUser32.NewProc("EnumChildWindows")
	e2eGetClassNameW    = e2eUser32.NewProc("GetClassNameW")
	e2eGetParent        = e2eUser32.NewProc("GetParent")
	e2eWindowPID        = e2eUser32.NewProc("GetWindowThreadProcessId")
	describeTreeOnce    sync.Once
	describeTreeCB      uintptr
	describeTreeOut     *strings.Builder
)

// describeWindowTree lists every descendant of root (any process) with its class,
// owning process and OLE drop target property, for failure diagnostics.
func describeWindowTree(root uintptr) string {
	describeTreeOnce.Do(func() {
		self := uint32(os.Getpid())
		describeTreeCB = syscall.NewCallback(func(child, _ uintptr) uintptr {
			buf := make([]uint16, 256)
			n, _, _ := e2eGetClassNameW.Call(child, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			var pid uint32
			e2eWindowPID.Call(child, uintptr(unsafe.Pointer(&pid)))
			parent, _, _ := e2eGetParent.Call(child)
			fmt.Fprintf(describeTreeOut, "  hwnd=%#x parent=%#x class=%q ownProcess=%v\n",
				child, parent, syscall.UTF16ToString(buf[:n]), pid == self)
			return 1
		})
	})
	var b strings.Builder
	describeTreeOut = &b
	e2eEnumChildWindows.Call(root, describeTreeCB, 0)
	return b.String()
}
