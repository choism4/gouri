//go:build !ios

// SPDX-License-Identifier: CC0-1.0
//
// Translated from notify 8.2.2, src/fsevent.rs.

package notify

import (
	"errors"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tauri/scope"
)

type streamContext struct{ version, info, retain, release, copyDescription uintptr }

// services has the functions of CoreServices and CoreFoundation, and the callback of all streams.
var services = sync.OnceValues(func() (s struct {
	create             func(allocator, callback uintptr, context *streamContext, paths uintptr, since uint64, latency float64, flags uint32) uintptr
	schedule           func(stream, loop, mode uintptr)
	start              func(stream uintptr) bool
	stop               func(stream uintptr)
	invalidate         func(stream uintptr)
	release            func(stream uintptr)
	device             func(stream uintptr) int32
	currentEvent       func() uint64
	purge              func(device int32, event uint64) bool
	currentLoop        func() uintptr
	runLoop            func()
	stopLoop           func(loop uintptr)
	loopIsWaiting      func(loop uintptr) bool
	mode, callbackFunc uintptr
}, err error) {
	for path, functions := range map[string]map[string]any{
		"/System/Library/Frameworks/CoreServices.framework/CoreServices": {
			"FSEventStreamCreate": &s.create, "FSEventStreamScheduleWithRunLoop": &s.schedule, "FSEventStreamStart": &s.start, "FSEventStreamStop": &s.stop,
			"FSEventStreamInvalidate": &s.invalidate, "FSEventStreamRelease": &s.release, "FSEventStreamGetDeviceBeingWatched": &s.device,
			"FSEventsGetCurrentEventId": &s.currentEvent, "FSEventsPurgeEventsForDeviceUpToEventId": &s.purge,
		},
		"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation": {
			"CFRunLoopGetCurrent": &s.currentLoop, "CFRunLoopRun": &s.runLoop, "CFRunLoopStop": &s.stopLoop, "CFRunLoopIsWaiting": &s.loopIsWaiting,
			"kCFRunLoopDefaultMode": &s.mode,
		},
	} {
		lib, err := purego.Dlopen(path, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return s, err
		}
		for name, f := range functions {
			symbol, err := purego.Dlsym(lib, name)
			if err != nil {
				return s, err
			}
			if v, ok := f.(*uintptr); ok {
				*v = **(**uintptr)(unsafe.Pointer(&symbol)) //nolint:govet // is the address of a variable of the system
			} else {
				purego.RegisterFunc(f, symbol)
			}
		}
	}
	s.callbackFunc = purego.NewCallback(onEvents)
	return s, nil
})

// The bits of FSEventStreamEventFlags.
const (
	mustScanSubDirs = 1 << 0
	userDropped     = 1 << 1
	kernelDropped   = 1 << 2
	historyDone     = 1 << 4
	rootChanged     = 1 << 5
	mount           = 1 << 6
	unmount         = 1 << 7
	itemCreated     = 1 << 8
	itemRemoved     = 1 << 9
	inodeMetaMod    = 1 << 10
	itemRenamed     = 1 << 11
	itemModified    = 1 << 12
	finderInfoMod   = 1 << 13
	itemChangeOwner = 1 << 14
	itemXattrMod    = 1 << 15
	isFile          = 1 << 16
	isDir           = 1 << 17
	isSymlink       = 1 << 18
	isHardlink      = 1 << 20
	itemCloned      = 1 << 22
)

func translateFlags(flags uint32) (out []Event) {
	has := func(bit uint32) bool { return flags&bit != 0 }
	emit := func(k Kind, info string) { out = append(out, Event{Kind: k, Info: info}) }
	if has(historyDone) {
		return nil
	}
	if has(mustScanSubDirs) {
		e := Event{Kind: Other, Rescan: true}
		if has(userDropped) {
			e.Info = "rescan: user dropped"
		} else if has(kernelDropped) {
			e.Info = "rescan: kernel dropped"
		}
		out = append(out, e)
	}
	if has(rootChanged) {
		emit(RenameFrom, "root changed")
	}
	if has(mount) {
		emit(CreateOther, "mount")
	}
	if has(unmount) {
		emit(RemoveOther, "mount")
	}
	item := func(folder, file, other, anything Kind) {
		switch {
		case has(isDir):
			emit(folder, "")
		case has(isFile):
			emit(file, "")
		case has(isSymlink):
			emit(other, "is: symlink")
		case has(isHardlink):
			emit(other, "is: hardlink")
		case has(itemCloned):
			emit(other, "is: clone")
		default:
			emit(anything, "")
		}
	}
	if has(itemCreated) {
		item(CreateFolder, CreateFile, CreateOther, CreateAny)
	}
	if has(itemRemoved) {
		item(RemoveFolder, RemoveFile, RemoveOther, RemoveAny)
	}
	if has(itemRenamed) {
		emit(RenameAny, "")
	}
	if has(inodeMetaMod) {
		emit(MetadataAny, "")
	}
	if has(finderInfoMod) {
		emit(MetadataOther, "meta: finder info")
	}
	if has(itemChangeOwner) {
		emit(MetadataOwner, "")
	}
	if has(itemXattrMod) {
		emit(MetadataXattrs, "")
	}
	if has(itemModified) {
		emit(DataContent, "")
	}
	return out
}

// stream is StreamContextInfo. The system gets its number, not its address.
type stream struct {
	handler   Handler
	recursive map[string]bool
}

var streams struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]*stream
}

func onEvents(_, info, count, paths, flags, _ uintptr) {
	streams.Lock()
	s := streams.all[info]
	streams.Unlock()
	if s == nil || count == 0 {
		return
	}
	names := unsafe.Slice(*(***byte)(unsafe.Pointer(&paths)), count) //nolint:govet // are arrays of the system
	bits := unsafe.Slice(*(**uint32)(unsafe.Pointer(&flags)), count) //nolint:govet // are arrays of the system
	for i, name := range names {
		if path := cString(name); s.wants(path) {
			for _, e := range translateFlags(bits[i]) {
				e.Paths = []string{path}
				s.handler(e, nil)
			}
		}
	}
}

func cString(p *byte) string {
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

// wants reports whether a path is watched. The system tells about all that is below a folder.
func (s *stream) wants(path string) bool {
	sys := rustpath.Unix
	for root, recursive := range s.recursive {
		if parent, _ := sys.Parent(path); sys.StartsWith(path, root) && (recursive || sys.Equal(path, root) || sys.Equal(parent, root)) {
			return true
		}
	}
	return false
}

// Watcher is FsEventWatcher.
type Watcher struct {
	handler Handler

	mu        sync.Mutex
	paths     []string
	recursive map[string]bool
	loop      uintptr // of the thread that has the stream
	done      chan struct{}
}

// New starts a watcher. Close ends it.
func New(handler Handler) (*Watcher, error) {
	if _, err := services(); err != nil {
		return nil, &Error{Err: err}
	}
	return &Watcher{handler: handler, recursive: map[string]bool{}}, nil
}

// Close returns after the last event.
func (w *Watcher) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stop()
}

func (w *Watcher) Watch(path string, recursive bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stop()
	_, err := os.Stat(path)
	if err != nil {
		err = &Error{ErrPathNotFound, []string{path}}
	} else if real, e := scope.Canonicalize(path); e != nil {
		err = ioError(e)
	} else {
		w.paths = append(w.paths, path)
		w.recursive[real] = recursive
	}
	if e := w.run(); e != nil {
		return e
	}
	return err
}

func (w *Watcher) stop() {
	if w.loop == 0 {
		return
	}
	s, _ := services()
	for !s.loopIsWaiting(w.loop) {
		time.Sleep(100 * time.Microsecond)
	}
	s.stopLoop(w.loop)
	<-w.done
	w.loop = 0
}

func (w *Watcher) run() error {
	if len(w.paths) == 0 {
		return nil
	}
	s, _ := services()
	context := &stream{w.handler, map[string]bool{}}
	for p, r := range w.recursive {
		context.recursive[p] = r
	}
	streams.Lock()
	if streams.all == nil {
		streams.all = map[uintptr]*stream{}
	}
	streams.last++
	number := streams.last
	streams.all[number] = context
	streams.Unlock()

	var ref uintptr
	objc.AutoreleasePool(func() {
		list := pureobjc.ID(objc.Class("NSMutableArray")).Send(objc.Sel("array"))
		for _, p := range w.paths {
			list.Send(objc.Sel("addObject:"), objc.NSString(p))
		}
		const sinceNow, noDefer, fileEvents = 1<<64 - 1, 0x2, 0x10
		ref = s.create(0, s.callbackFunc, &streamContext{info: number}, uintptr(list), sinceNow, 0, fileEvents|noDefer)
	})
	loop := make(chan uintptr)
	w.done = make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(w.done)
		defer func() {
			streams.Lock()
			delete(streams.all, number)
			streams.Unlock()
		}()
		if ref == 0 {
			loop <- 0
			return
		}
		defer func() { s.invalidate(ref); s.release(ref) }()
		here := s.currentLoop()
		s.schedule(ref, here, s.mode)
		if !s.start(ref) {
			loop <- 0
			return
		}
		loop <- here
		s.runLoop()
		s.stop(ref)
		s.purge(s.device(ref), s.currentEvent()) // or the callback may still come
	}()
	if w.loop = <-loop; w.loop == 0 {
		return &Error{Err: errors.New("unable to start FSEvent stream")}
	}
	return nil
}
