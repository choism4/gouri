//go:build darwin || windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

const abiVersion = 1

// hostTable and guestTable mirror HostTable and GuestTable in runtime/src/host.rs.
type hostTable struct {
	abiVersion uintptr
	runLoop    uintptr
	wake       uintptr
	call       uintptr
	respond    uintptr
}

type guestTable struct {
	drain      uintptr
	event      uintptr
	navigation uintptr
	request    uintptr
	message    uintptr
}

type schemeTask interface {
	URL() string
	Method() string
	Headers() map[string]string
	Body() []byte
	WindowLabel() string
	Respond(statusCode int, headers map[string]string, body []byte) error
}

type host struct {
	app     nativeApp
	table   hostTable
	guest   guestTable
	mainTID uint64
	schemes map[string]bool // main thread only

	nextTask atomic.Uintptr
	taskMu   sync.Mutex
	tasks    map[uintptr]schemeTask

	reports  chan report // nil unless verifying
	loopTID  atomic.Uint64
	stopping atomic.Bool
}

func callC(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(fn, args...)
	return r
}

func bytesAt(ptr, n uintptr) []byte {
	if n == 0 {
		return nil
	}
	return append([]byte(nil), unsafe.Slice((*byte)(foreign(ptr)), n)...)
}

// foreign converts an address handed over by Rust; it never points into the Go heap.
func foreign(ptr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&ptr))
}

// withBytes passes b as (pointer, length) for the duration of fn.
func withBytes(b []byte, fn func(ptr, n uintptr)) {
	if len(b) == 0 {
		fn(0, 0)
		return
	}
	pinned(&b[0], func(ptr uintptr) { fn(ptr, uintptr(len(b))) })
}

func (h *host) attach(attach uintptr) error {
	h.table = hostTable{
		abiVersion: abiVersion,
		runLoop: purego.NewCallback(func() uintptr {
			h.loopTID.Store(currentThreadID())
			if err := h.app.Run(); err != nil {
				fmt.Fprintln(os.Stderr, "host: event loop:", err)
				return 1
			}
			return 0
		}),
		wake: purego.NewCallback(func() uintptr {
			// From another goroutine, so it is queued even when called on the main thread.
			go h.app.DispatchMainAsync(func() { callC(h.guest.drain) })
			return 0
		}),
		call: purego.NewCallback(func(op, n, sink, ctx uintptr) uintptr {
			out, err := h.perform(bytesAt(op, n))
			status := uintptr(0)
			if err != nil {
				out, status = []byte(err.Error()), 1
			}
			withBytes(out, func(ptr, n uintptr) { callC(sink, ctx, ptr, n) })
			return status
		}),
		respond: purego.NewCallback(func(id, status, headers, headersLen, body, bodyLen uintptr) uintptr {
			h.respond(id, int(status), bytesAt(headers, headersLen), bytesAt(body, bodyLen))
			return 0
		}),
	}
	pinned(&h.table, func(table uintptr) {
		pinned(&h.guest, func(guest uintptr) {
			if status := callC(attach, table, guest); status != 0 {
				panic(fmt.Sprintf("gouri_runtime_attach refused the host: %d", status))
			}
		})
	})
	return nil
}

func (h *host) emit(event map[string]any) {
	raw, err := json.Marshal(event)
	if err != nil {
		panic(err)
	}
	withBytes(raw, func(ptr, n uintptr) { callC(h.guest.event, ptr, n) })
}

func (h *host) navigationAllowed(label, url string) bool {
	raw, _ := json.Marshal(map[string]string{"label": label, "url": url})
	allowed := false
	withBytes(raw, func(ptr, n uintptr) { allowed = callC(h.guest.navigation, ptr, n) == 1 })
	return allowed
}

// startScheme forwards a webview's custom-protocol request to the Rust handler
// registered for that webview. Rust answers later through respond.
func (h *host) startScheme(scheme string, task schemeTask) {
	if h.interceptReport(task) {
		return
	}
	id := h.nextTask.Add(1)
	h.taskMu.Lock()
	h.tasks[id] = task
	h.taskMu.Unlock()
	meta, _ := json.Marshal(map[string]any{
		"label": task.WindowLabel(), "scheme": scheme, "method": task.Method(),
		"url": task.URL(), "headers": task.Headers(),
	})
	withBytes(meta, func(metaPtr, metaLen uintptr) {
		withBytes(task.Body(), func(bodyPtr, bodyLen uintptr) {
			callC(h.guest.request, id, metaPtr, metaLen, bodyPtr, bodyLen)
		})
	})
}

func (h *host) respond(id uintptr, status int, rawHeaders, body []byte) {
	h.taskMu.Lock()
	task := h.tasks[id]
	delete(h.tasks, id)
	h.taskMu.Unlock()
	if task == nil {
		return
	}
	var pairs [][2]string
	if err := json.Unmarshal(rawHeaders, &pairs); err != nil {
		fmt.Fprintln(os.Stderr, "host: response headers:", err)
	}
	headers := make(map[string]string, len(pairs))
	for _, p := range pairs {
		headers[p[0]] = p[1]
	}
	if err := task.Respond(status, headers, body); err != nil {
		fmt.Fprintln(os.Stderr, "host: respond:", err)
	}
}
