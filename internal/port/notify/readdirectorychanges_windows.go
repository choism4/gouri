// SPDX-License-Identifier: CC0-1.0
//
// Translated from notify 8.2.2, src/windows.rs. Each watch has a goroutine that waits for its reads, in place of one
// thread with completion routines.

package notify

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/rustpath"
)

var (
	kernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procCancelIoEx            = kernel32.NewProc("CancelIoEx")
	procCreateEventW          = kernel32.NewProc("CreateEventW")
	procGetOverlappedResult   = kernel32.NewProc("GetOverlappedResult")
	procReadDirectoryChangesW = kernel32.NewProc("ReadDirectoryChangesW")
)

const bufferSize = 16384

// reader is a watch: a folder, or a file by its folder.
type reader struct {
	dir, file string
	recursive bool
	handle    syscall.Handle
	event     uintptr
	// The system writes to these while the goroutine waits, so they are not on its stack.
	buffer     *[bufferSize / 4]uint32
	overlapped *syscall.Overlapped

	mu       sync.Mutex
	stopping bool
}

// Watcher is ReadDirectoryChangesWatcher.
type Watcher struct {
	emit Handler // one call at a time

	mu      sync.Mutex
	watches map[string]*reader
	closed  bool
}

// New starts a watcher. Close ends it.
func New(handler Handler) (*Watcher, error) {
	var mu sync.Mutex
	return &Watcher{watches: map[string]*reader{}, emit: func(e Event, err error) {
		mu.Lock()
		defer mu.Unlock()
		handler(e, err)
	}}, nil
}

// Close does not wait for the handler.
func (w *Watcher) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	for path, r := range w.watches {
		r.stop()
		delete(w.watches, path)
	}
}

func (w *Watcher) Watch(path string, recursive bool) error {
	path, err := absolute(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() && !info.Mode().IsRegular() {
		return &Error{Err: errors.New("Input watch path is neither a file nor a directory.")} //nolint:staticcheck // the text of notify
	}
	r := &reader{dir: path, recursive: recursive && info.IsDir(), buffer: new([bufferSize / 4]uint32), overlapped: new(syscall.Overlapped)}
	if !info.IsDir() {
		r.file = path
		r.dir, _ = rustpath.Windows.Parent(path)
	}
	name, err := syscall.UTF16PtrFromString(r.dir)
	if err == nil {
		r.handle, err = syscall.CreateFile(name, syscall.FILE_LIST_DIRECTORY, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil,
			syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OVERLAPPED, 0)
	}
	if err != nil {
		kind := "PathNotFound"
		if r.file != "" {
			kind = `Generic("You attempted to watch a single file, but parent directory could not be opened.")`
		}
		return &Error{Err: fmt.Errorf("Error in watcher: Error { kind: %s, paths: [%s] }", kind, strconv.Quote(path))} //nolint:staticcheck // the text of notify
	}
	if r.event, _, err = procCreateEventW.Call(0, 1, 0, 0); r.event == 0 {
		_ = syscall.CloseHandle(r.handle)
		return ioError(err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		r.close()
		return nil
	}
	if old := w.watches[path]; old != nil {
		old.stop()
	}
	w.watches[path] = r
	// The system notes changes from the first read on, so it comes before the caller goes on.
	started := r.start()
	go w.run(path, r, started)
	return nil
}

func (r *reader) close() {
	_ = syscall.CloseHandle(r.handle)
	_ = syscall.CloseHandle(syscall.Handle(r.event))
}

// stop makes run end, which closes the handles.
func (r *reader) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopping = true
	_, _, _ = procCancelIoEx.Call(uintptr(r.handle), 0)
}

// start asks for the next changes, unless the watch stops.
func (r *reader) start() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopping {
		return syscall.ERROR_OPERATION_ABORTED
	}
	const all = syscall.FILE_NOTIFY_CHANGE_FILE_NAME | syscall.FILE_NOTIFY_CHANGE_DIR_NAME | syscall.FILE_NOTIFY_CHANGE_ATTRIBUTES | syscall.FILE_NOTIFY_CHANGE_SIZE |
		syscall.FILE_NOTIFY_CHANGE_LAST_WRITE | syscall.FILE_NOTIFY_CHANGE_CREATION | 0x100 // FILE_NOTIFY_CHANGE_SECURITY
	below := uintptr(0)
	if r.recursive {
		below = 1
	}
	*r.overlapped = syscall.Overlapped{HEvent: syscall.Handle(r.event)}
	if ok, _, err := procReadDirectoryChangesW.Call(uintptr(r.handle), uintptr(unsafe.Pointer(r.buffer)), bufferSize, below, all, 0, uintptr(unsafe.Pointer(r.overlapped)), 0); ok == 0 {
		return err
	}
	return nil
}

func (w *Watcher) run(path string, r *reader, started error) {
	defer func() {
		w.mu.Lock()
		if w.watches[path] == r {
			delete(w.watches, path)
		}
		w.mu.Unlock()
		r.mu.Lock() // stop may use the handle
		defer r.mu.Unlock()
		r.stopping = true
		r.close()
		r.handle = syscall.InvalidHandle
	}()
	for ; started == nil; started = r.start() {
		var n uint32
		if ok, _, err := procGetOverlappedResult.Call(uintptr(r.handle), uintptr(unsafe.Pointer(r.overlapped)), uintptr(unsafe.Pointer(&n)), 1); ok == 0 {
			switch {
			case errors.Is(err, syscall.ERROR_OPERATION_ABORTED):
				// Either the watch stops, which start knows, or the thread of the last read has ended.
				continue
			case errors.Is(err, syscall.ERROR_ACCESS_DENIED):
				if _, err := os.Stat(r.dir); err != nil {
					return // the folder was removed
				}
				n = 0
			default:
				slog.Error("notify: unknown error in ReadDirectoryChangesW", "folder", r.dir, "error", err)
				return
			}
		}
		r.translate(unsafe.Slice((*byte)(unsafe.Pointer(r.buffer)), bufferSize)[:min(n, bufferSize)], w.emit)
	}
}

func (r *reader) translate(data []byte, emit Handler) {
	const header = 12 // of FILE_NOTIFY_INFORMATION
	for len(data) >= header {
		next, action, size := *(*uint32)(unsafe.Pointer(&data[0])), *(*uint32)(unsafe.Pointer(&data[4])), *(*uint32)(unsafe.Pointer(&data[8]))
		if int(size) > len(data)-header {
			return
		}
		name := ""
		if size >= 2 {
			name = syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&data[header])), size/2))
		}
		path := rustpath.Windows.Join(r.dir, name)
		if kind, ok := map[uint32]Kind{
			syscall.FILE_ACTION_ADDED: CreateAny, syscall.FILE_ACTION_REMOVED: RemoveAny, syscall.FILE_ACTION_MODIFIED: ModifyAny,
			syscall.FILE_ACTION_RENAMED_OLD_NAME: RenameFrom, syscall.FILE_ACTION_RENAMED_NEW_NAME: RenameTo,
		}[action]; ok && (r.file == "" || rustpath.Windows.Equal(r.file, path)) {
			emit(Event{Kind: kind, Paths: []string{path}}, nil)
		}
		if next == 0 || int(next) > len(data) {
			return
		}
		data = data[next:]
	}
}
