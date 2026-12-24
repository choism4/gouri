//go:build windows

// Copyright 2017-2022 allenbenz <allenbenz@users.noreply.github.com>
// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-winrt-notification 0.8.1, src/lib.rs, with what it takes from windows-core
// 0.62.2 (factory_cache.rs) and windows 0.62.2 (TypedEventHandler).

package winrtnotification

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

var (
	combase                    = syscall.NewLazyDLL("combase.dll")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procCoIncrementMTAUsage    = combase.NewProc("CoIncrementMTAUsage")
	procCreateString           = combase.NewProc("WindowsCreateString")
	procDeleteString           = combase.NewProc("WindowsDeleteString")
	procGetStringRawBuffer     = combase.NewProc("WindowsGetStringRawBuffer")

	procRtlGetVersion = syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetVersion")
)

// owned counts the strings and the references to objects that this package has not released yet,
// without the factories, which are kept for the life of the process.
var owned atomic.Int64

// OSError is Error::Os.
type OSError struct {
	Op   string
	Code uint32
}

func (e *OSError) message() string { return strings.TrimSpace(syscall.Errno(e.Code).Error()) }

func (e *OSError) Error() string {
	return fmt.Sprintf("Windows API error: %s: %s (0x%08X)", e.Op, e.message(), e.Code)
}

// Debug is the {:?} form of the error, which notify-rust puts into its message.
func (e *OSError) Debug() string {
	return fmt.Sprintf("Os(Error { code: HRESULT(0x%08X), message: %q })", e.Code, e.message())
}

func check(op string, result uintptr) error {
	if int32(result) < 0 {
		return &OSError{op, uint32(result)}
	}
	return nil
}

var isNewerThanWindows81 = sync.OnceValue(func() bool {
	info := struct {
		size, major, minor, build, platform uint32
		servicePack                         [128]uint16
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	_, _, _ = win32.ComSyscall(procRtlGetVersion.Addr(), uintptr(unsafe.Pointer(&info)))
	return info.major > 6
})

// hstring is an HSTRING. 0 is the empty string.
type hstring uintptr

func newString(s string) (hstring, error) {
	units := utf16.Encode([]rune(s))
	if len(units) == 0 {
		return 0, nil
	}
	var h hstring
	r, _, _ := win32.ComSyscall(procCreateString.Addr(),
		uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)), uintptr(unsafe.Pointer(&h)))
	if err := check("WindowsCreateString", r); err != nil {
		return 0, err
	}
	owned.Add(1)
	return h, nil
}

func (h hstring) free() {
	if h != 0 {
		_, _, _ = win32.ComSyscall(procDeleteString.Addr(), uintptr(h))
		owned.Add(-1)
	}
}

// take reads the string and frees it.
func (h hstring) take() string {
	if h == 0 {
		return ""
	}
	defer h.free()
	var length uint32
	p, _, _ := win32.ComSyscall(procGetStringRawBuffer.Addr(), uintptr(h), uintptr(unsafe.Pointer(&length)))
	return string(utf16.Decode(unsafe.Slice((*uint16)(win32.PtrFromUintptr(p)), length)))
}

// object is a reference to a WinRT object, as one of its interfaces.
type object struct{ p unsafe.Pointer }

// call passes its arguments as win32.ComSyscall does: they may point into the memory of Go, which must
// not move while a method calls back into Go.
//
//go:uintptrescapes
//go:noinline
func (o object) call(op string, slot uintptr, args ...uintptr) error {
	vtable := *(*unsafe.Pointer)(o.p)
	method := *(*uintptr)(unsafe.Add(vtable, slot*unsafe.Sizeof(uintptr(0))))
	r, _, _ := win32.ComSyscall(method, append([]uintptr{uintptr(o.p)}, args...)...)
	return check(op, r)
}

// get calls a method with at most one argument and a last parameter that receives an object.
//
//go:uintptrescapes
//go:noinline
func (o object) get(op string, slot uintptr, args ...uintptr) (object, error) {
	result := new(object)
	var err error
	if len(args) == 0 {
		err = o.call(op, slot, uintptr(unsafe.Pointer(result)))
	} else {
		err = o.call(op, slot, args[0], uintptr(unsafe.Pointer(result)))
	}
	return result.taken(op, err)
}

// taken counts the reference that a call returned. Success without an object is an error, as in windows-core.
func (o *object) taken(op string, err error) (object, error) {
	if err == nil && o.p == nil {
		err = &OSError{Op: op + " returned nothing"}
	}
	if err != nil {
		return object{}, err
	}
	owned.Add(1)
	return *o, nil
}

func (o object) release() {
	win32.ComRelease(o.p)
	owned.Add(-1)
}

func (o object) cast(iid win32.GUID) (object, error) {
	return o.get("QueryInterface", 0, uintptr(unsafe.Pointer(&iid)))
}

// withString lends s to f as an HSTRING.
func withString(s string, f func(h uintptr) error) error {
	h, err := newString(s)
	if err != nil {
		return err
	}
	defer h.free()
	return f(uintptr(h))
}

// factories is FactoryCache: agile factories are kept, and never released.
var factories sync.Map // of class names to object

// withFactory is FactoryCache::call with load_factory. The search for a DLL next to the application,
// for classes that Windows does not have, is left out: Windows has these since version 8.
func withFactory(class string, iid win32.GUID, f func(object) error) error {
	if cached, ok := factories.Load(class); ok {
		return f(cached.(object))
	}
	var factory object
	err := withString(class, func(name uintptr) error {
		result := new(object)
		activate := func() uintptr {
			r, _, _ := win32.ComSyscall(procRoGetActivationFactory.Addr(), name,
				uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(result)))
			return r
		}
		r := activate()
		const notInitialized = 0x800401F0 // CO_E_NOTINITIALIZED
		if uint32(r) == notInitialized {
			// No thread has to be initialized, and none stays so afterwards: Go runs other code on
			// this thread later, which may need an apartment of its own.
			cookie := new(uintptr)
			_, _, _ = win32.ComSyscall(procCoIncrementMTAUsage.Addr(), uintptr(unsafe.Pointer(cookie)))
			r = activate()
		}
		var err error
		factory, err = result.taken(class, check(class, r))
		return err
	})
	if err != nil {
		return err
	}
	if agile, err := factory.cast(iidAgileObject); err == nil {
		agile.release()
		if _, raced := factories.LoadOrStore(class, factory); !raced {
			owned.Add(-1)
			return f(factory)
		}
	}
	defer factory.release()
	return f(factory)
}

// The handlers are COM objects in memory of COM, which hold the number of their Go half.
type handlerObject struct {
	vtable uintptr
	id     uintptr
}

type liveHandler struct {
	*handler
	refs uint32
}

var (
	handlersMu   sync.Mutex
	handlersLast uintptr
	handlers     = map[uintptr]*liveHandler{}

	// A package variable does not move.
	handlerVtable     [4]uintptr
	handlerVtableOnce sync.Once
)

// newObject is TypedEventHandler::new.
func (h *handler) newObject() object {
	handlerVtableOnce.Do(func() {
		handlerVtable = [4]uintptr{
			syscall.NewCallback(handlerQueryInterface),
			syscall.NewCallback(func(this uintptr) uintptr { return handlerCount(this, 1) }),
			syscall.NewCallback(func(this uintptr) uintptr { return handlerCount(this, ^uint32(0)) }),
			syscall.NewCallback(handlerInvoke),
		}
	})
	p := win32.CoTaskMemAlloc(unsafe.Sizeof(handlerObject{}))
	handlersMu.Lock()
	handlersLast++
	*(*handlerObject)(p) = handlerObject{uintptr(unsafe.Pointer(&handlerVtable)), handlersLast}
	handlers[handlersLast] = &liveHandler{h, 1}
	handlersMu.Unlock()
	owned.Add(1)
	return object{p}
}

// handlerOf may only be asked for an object that still has a reference, as COM guarantees.
func handlerOf(this uintptr) *liveHandler {
	return handlers[(*handlerObject)(win32.PtrFromUintptr(this)).id]
}

func handlerQueryInterface(this, riid, result uintptr) uintptr {
	if riid == 0 || result == 0 {
		return win32.HRESULT_E_POINTER
	}
	iid := *(*win32.GUID)(win32.PtrFromUintptr(riid))
	out := (*uintptr)(win32.PtrFromUintptr(result))
	handlersMu.Lock()
	own := handlerOf(this).iid
	handlersMu.Unlock()
	// Windows calls an agile object on any thread without marshalling. windows-core also has a free
	// threaded marshaler, which only somebody who does not ask for IAgileObject needs.
	if iid != own && iid != win32.IIDUnknown && iid != iidAgileObject {
		*out = 0
		return win32.HRESULT_E_NOINTERFACE
	}
	handlerCount(this, 1)
	*out = this
	return win32.HRESULT_S_OK
}

// handlerCount is AddRef and Release.
func handlerCount(this uintptr, change uint32) uintptr {
	handlersMu.Lock()
	h := handlerOf(this)
	h.refs += change
	refs := h.refs
	if refs == 0 {
		delete(handlers, (*handlerObject)(win32.PtrFromUintptr(this)).id)
	}
	handlersMu.Unlock()
	if refs == 0 {
		win32.CoTaskMemFree(win32.PtrFromUintptr(this))
		if h.dropped != nil {
			h.dropped()
		}
	}
	return uintptr(refs)
}

func handlerInvoke(this, _, args uintptr) uintptr {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("notification: panic in a handler of a toast: %v", r)
		}
	}()
	handlersMu.Lock()
	h := handlerOf(this)
	handlersMu.Unlock()
	borrowed := object{win32.PtrFromUintptr(args)}
	if h.activated != nil {
		h.activated(activatedAction(borrowed))
	} else {
		h.dismissed(dismissedReason(borrowed))
	}
	return win32.HRESULT_S_OK
}

// activatedAction is get_activated_action.
func activatedAction(insp object) *string {
	if insp.p == nil {
		return nil
	}
	args, err := insp.cast(iidToastActivatedEventArgs)
	if err != nil {
		return nil
	}
	defer args.release()
	var arguments hstring
	if args.call("Arguments", slotArguments, uintptr(unsafe.Pointer(&arguments))) != nil || arguments == 0 {
		return nil
	}
	owned.Add(1)
	s := arguments.take()
	return &s
}

// dismissedReason is get_dismissed_reason.
func dismissedReason(args object) *ToastDismissalReason {
	if args.p == nil {
		return nil
	}
	reason := new(ToastDismissalReason)
	if args.call("Reason", slotReason, uintptr(unsafe.Pointer(reason))) != nil {
		return nil
	}
	return reason
}

// document builds the elements on an XmlDocument.
type document struct{ object }

func newDocument() (document, error) {
	var d document
	err := withFactory("Windows.Data.Xml.Dom.XmlDocument", iidActivationFactory, func(factory object) error {
		instance, err := factory.get("ActivateInstance", slotActivateInstance)
		if err != nil {
			return err
		}
		defer instance.release()
		d.object, err = instance.cast(iidXmlDocument)
		return err
	})
	return d, err
}

// appendTo creates e with everything in it and appends it to parent, an element or the document.
func (d document) appendTo(parent object, e *element) error {
	var created object
	err := withString(e.name, func(name uintptr) (err error) {
		created, err = d.get("CreateElement", slotCreateElement, name)
		return err
	})
	if err != nil {
		return err
	}
	defer created.release()
	for _, a := range e.attributes {
		err := withString(a[0], func(name uintptr) error {
			return withString(a[1], func(value uintptr) error {
				return created.call("SetAttribute", slotSetAttribute, name, value)
			})
		})
		if err != nil {
			return err
		}
	}
	if e.text != nil {
		serializer, err := created.cast(iidXmlNodeSerializer)
		if err != nil {
			return err
		}
		defer serializer.release()
		err = withString(*e.text, func(text uintptr) error {
			return serializer.call("SetInnerText", slotSetInnerText, text)
		})
		if err != nil {
			return err
		}
	}
	for _, child := range e.children {
		if err := d.appendTo(created, child); err != nil {
			return err
		}
	}
	parentNode, err := parent.cast(iidXmlNode)
	if err != nil {
		return err
	}
	defer parentNode.release()
	node, err := created.cast(iidXmlNode)
	if err != nil {
		return err
	}
	defer node.release()
	appended, err := parentNode.get("AppendChild", slotAppendChild, uintptr(node.p))
	if err != nil {
		return err
	}
	appended.release()
	return nil
}

// createTemplate is create_template. The caller releases the ToastNotification.
func (t *Toast) createTemplate() (toast object, err error) {
	doc, err := newDocument()
	if err != nil {
		return toast, err
	}
	defer doc.release()
	if err = doc.appendTo(doc.object, t.template(isNewerThanWindows81())); err != nil {
		return toast, err
	}
	err = withFactory("Windows.UI.Notifications.ToastNotification", iidToastNotificationFactory, func(factory object) (err error) {
		toast, err = factory.get("CreateToastNotification", slotCreateToastNotification, uintptr(doc.p))
		return err
	})
	return toast, err
}

func (t *Toast) notifier() (notifier object, err error) {
	err = withFactory("Windows.UI.Notifications.ToastNotificationManager", iidToastNotificationManagerStatics, func(manager object) error {
		return withString(t.appID, func(id uintptr) (err error) {
			notifier, err = manager.get("CreateToastNotifierWithId", slotCreateToastNotifierWithID, id)
			return err
		})
	})
	return notifier, err
}

// Show is Toast::show. The toast is shown once: its handlers go with it.
func (t *Toast) Show() error {
	toast, notifier, err := t.show()
	if err != nil {
		return err
	}
	toast.release()
	notifier.release()
	return nil
}

func (t *Toast) show() (toast, notifier object, err error) {
	// One thread for all the calls: another one may belong to a different apartment.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// The toast holds its handlers from the call that adds them. Without a toast they end here.
	var activated, dismissed object
	if t.onActivated != nil {
		activated = t.onActivated.newObject()
		defer activated.release()
	}
	if t.onDismissed != nil {
		dismissed = t.onDismissed.newObject()
		defer dismissed.release()
	}
	if toast, err = t.createTemplate(); err != nil {
		return object{}, object{}, err
	}
	defer func() {
		if err != nil {
			toast.release()
			toast, notifier = object{}, object{}
		}
	}()
	token := new(int64)
	if activated.p != nil {
		if err = toast.call("Activated", slotActivated, uintptr(activated.p), uintptr(unsafe.Pointer(token))); err != nil {
			return toast, notifier, err
		}
	}
	if dismissed.p != nil {
		if err = toast.call("Dismissed", slotDismissed, uintptr(dismissed.p), uintptr(unsafe.Pointer(token))); err != nil {
			return toast, notifier, err
		}
	}
	if notifier, err = t.notifier(); err != nil {
		return toast, notifier, err
	}
	err = notifier.call("Show", slotShow, uintptr(toast.p))
	time.Sleep(10 * time.Millisecond)
	if err != nil {
		notifier.release()
	}
	return toast, notifier, err
}
