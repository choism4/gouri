// SPDX-License-Identifier: CC0-1.0
//
// Translated from notify 8.2.2, src/inotify.rs. A goroutine is the event loop, and a lock is the channel of its messages.

package notify

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/rustpath"
)

type watched struct {
	wd               int32
	mask             uint32
	recursive, isDir bool
}

// Watcher is INotifyWatcher.
type Watcher struct {
	handler Handler
	file    *os.File
	conn    syscall.RawConn

	mu      sync.Mutex
	watches map[string]watched
	paths   map[int32]string
	rename  *Event
}

// New starts a watcher. Close ends it.
func New(handler Handler) (*Watcher, error) {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return nil, ioError(err)
	}
	w := &Watcher{handler: handler, file: os.NewFile(uintptr(fd), "inotify"), watches: map[string]watched{}, paths: map[int32]string{}} //nolint:gosec // is a descriptor
	if w.conn, err = w.file.SyscallConn(); err != nil {
		w.file.Close()
		return nil, ioError(err)
	}
	go w.run()
	return w, nil
}

// Close does not wait for the handler.
func (w *Watcher) Close() { _ = w.file.Close() }

func (w *Watcher) Watch(path string, recursive bool) error {
	path, err := absolute(path)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.add(path, recursive, true)
}

func (w *Watcher) run() {
	var buffer [4096]byte
	for {
		var n int
		var err error
		if e := w.conn.Read(func(fd uintptr) bool {
			n, err = syscall.Read(int(fd), buffer[:]) //nolint:gosec // is a descriptor
			return !errors.Is(err, syscall.EAGAIN)
		}); e != nil {
			return // closed
		}
		w.batch(buffer[:], n, err)
	}
}

type result struct {
	event Event
	err   error
}

// batch handles all that can be read now. The handler runs without the lock.
func (w *Watcher) batch(buffer []byte, n int, err error) {
	var out []result
	var add, remove []string
	w.mu.Lock()
	for {
		if errors.Is(err, syscall.EAGAIN) || err == nil && n <= 0 {
			break
		}
		if err != nil && !errors.Is(err, syscall.EINTR) {
			out = append(out, result{err: ioError(err)})
			break
		}
		for rest := buffer[:max(n, 0)]; len(rest) >= syscall.SizeofInotifyEvent; {
			raw := (*syscall.InotifyEvent)(unsafe.Pointer(&rest[0]))
			end := min(syscall.SizeofInotifyEvent+int(raw.Len), len(rest))
			name, _, _ := strings.Cut(string(rest[syscall.SizeofInotifyEvent:end]), "\x00")
			out = append(out, w.translate(raw, name, &add, &remove)...)
			rest = rest[end:]
		}
		if e := w.conn.Control(func(fd uintptr) { n, err = syscall.Read(int(fd), buffer) }); e != nil { //nolint:gosec // is a descriptor
			break
		}
	}
	for _, p := range remove {
		w.remove(p)
	}
	for _, p := range add {
		if err := w.add(p, true, false); errors.Is(err, ErrMaxFilesWatch) {
			out = append(out, result{err: err})
			break
		}
	}
	w.mu.Unlock()
	for _, r := range out {
		w.handler(r.event, r.err)
	}
}

func (w *Watcher) translate(raw *syscall.InotifyEvent, name string, add, remove *[]string) (out []result) {
	has := func(bit uint32) bool { return raw.Mask&bit != 0 }
	if has(syscall.IN_Q_OVERFLOW) {
		out = append(out, result{event: Event{Kind: Other, Rescan: true}})
	}
	path, ok := w.paths[raw.Wd]
	if !ok {
		return out
	}
	if name != "" {
		path = rustpath.Unix.Join(path, name)
	}
	emit := func(k Kind, tracker *uint32, paths ...string) {
		out = append(out, result{event: Event{Kind: k, Paths: paths, Tracker: tracker}})
	}
	isDir := has(syscall.IN_ISDIR)
	added := func() {
		if isDir && w.watches[filepath.Dir(path)].recursive {
			*add = append(*add, path)
		}
	}
	removed := func() {
		if _, ok := w.watches[path]; ok {
			*remove = append(*remove, path)
		}
	}
	either := func(a, b Kind) Kind {
		if isDir {
			return a
		}
		return b
	}
	cookie := raw.Cookie
	if has(syscall.IN_MOVED_FROM) {
		removed()
		emit(RenameFrom, &cookie, path)
		from := out[len(out)-1].event
		w.rename = &from
	} else if has(syscall.IN_MOVED_TO) {
		emit(RenameTo, &cookie, path)
		if from := w.rename; from != nil && *from.Tracker == cookie {
			w.rename = nil
			emit(RenameBoth, &cookie, from.Paths[0], path)
		}
		added()
	}
	if has(syscall.IN_MOVE_SELF) {
		emit(RenameFrom, nil, path)
	}
	if has(syscall.IN_CREATE) {
		emit(either(CreateFolder, CreateFile), nil, path)
		added()
	}
	if has(syscall.IN_DELETE) {
		emit(either(RemoveFolder, RemoveFile), nil, path)
		removed()
	}
	if has(syscall.IN_DELETE_SELF) {
		kind := RemoveOther
		if known, ok := w.watches[path]; ok && known.isDir {
			kind = RemoveFolder
		} else if ok {
			kind = RemoveFile
		}
		emit(kind, nil, path)
		removed()
	}
	for _, x := range []struct {
		bit  uint32
		kind Kind
	}{
		{syscall.IN_MODIFY, DataAny}, {syscall.IN_CLOSE_WRITE, CloseWrite}, {syscall.IN_CLOSE_NOWRITE, CloseRead}, {syscall.IN_ATTRIB, MetadataAny}, {syscall.IN_OPEN, Open},
	} {
		if has(x.bit) {
			emit(x.kind, nil, path)
		}
	}
	return out
}

func (w *Watcher) add(path string, recursive, self bool) error {
	if recursive {
		info, err := os.Stat(path)
		if err != nil {
			return watchError(err)
		}
		recursive = info.IsDir()
	}
	if !recursive {
		return w.addOne(path, false, true)
	}
	return Walk(path, -1, func(path string, info os.FileInfo) error {
		if !info.IsDir() {
			return nil
		}
		err := w.addOne(path, true, self)
		self = false
		return err
	})
}

func (w *Watcher) addOne(path string, recursive, self bool) error {
	mask := uint32(syscall.IN_ATTRIB | syscall.IN_CREATE | syscall.IN_OPEN | syscall.IN_DELETE | syscall.IN_CLOSE_WRITE | syscall.IN_MODIFY | syscall.IN_MOVED_FROM | syscall.IN_MOVED_TO)
	if self {
		mask |= syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF
	}
	extra := uint32(0)
	if old, ok := w.watches[path]; ok {
		mask |= old.mask
		extra = syscall.IN_MASK_ADD
	}
	var wd int
	var err error
	if e := w.conn.Control(func(fd uintptr) { wd, err = syscall.InotifyAddWatch(int(fd), path, mask|extra) }); e != nil { //nolint:gosec // is a descriptor
		return ioError(e, path)
	}
	if errors.Is(err, syscall.ENOSPC) {
		return &Error{ErrMaxFilesWatch, []string{path}} // the disk is not full
	} else if err != nil {
		return watchError(err, path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return ioError(err)
	}
	w.watches[path] = watched{int32(wd), mask, recursive, info.IsDir()} //nolint:gosec // is a descriptor
	w.paths[int32(wd)] = path                                           //nolint:gosec // is a descriptor
	return nil
}

// remove also removes what is below.
func (w *Watcher) remove(path string) {
	known, ok := w.watches[path]
	if !ok {
		return
	}
	forget := func(wd int32) {
		_ = w.conn.Control(func(fd uintptr) {
			if _, err := syscall.InotifyRmWatch(int(fd), uint32(wd)); err != nil { //nolint:gosec // are descriptors
				slog.Debug("notify: a watch was already gone", "error", err)
			}
		})
		delete(w.paths, wd)
	}
	delete(w.watches, path)
	forget(known.wd)
	for wd, p := range w.paths {
		if rustpath.Unix.StartsWith(p, path) {
			delete(w.watches, p)
			forget(wd)
		}
	}
}
