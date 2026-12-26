package desktopowner

import "sync/atomic"

// Process gives plugins (process, updater) lifecycle hooks on the port application
// that owns the process.
type Process interface {
	Exit(code int) error
	Restart() error
	Cleanup()
}

// Dialog lets Linux and Windows dialogs run on the port owner thread and borrow
// the invoking window's top-level native handle. Parent must only be called inside Call.
type Dialog interface {
	Call(fn func()) error
	Parent(label string) uintptr
	OnOwnerThread() bool
}

var (
	processSvc atomic.Pointer[Process]
	dialogSvc  atomic.Pointer[Dialog]
)

// SetProcess stores the Process accessor of the owning application.
func SetProcess(p Process) {
	if p == nil {
		processSvc.Store(nil)
		return
	}
	processSvc.Store(&p)
}

// ProcessService returns the registered Process accessor, or nil without an application.
func ProcessService() Process {
	if p := processSvc.Load(); p != nil {
		return *p
	}
	return nil
}

// SetDialog stores the Dialog accessor of the owning application.
func SetDialog(d Dialog) {
	if d == nil {
		dialogSvc.Store(nil)
		return
	}
	dialogSvc.Store(&d)
}

// DialogService returns the registered Dialog accessor, or nil without an application.
func DialogService() Dialog {
	if d := dialogSvc.Load(); d != nil {
		return *d
	}
	return nil
}
