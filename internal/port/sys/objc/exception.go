//go:build darwin && !ios

package objc

import (
	"sync"
	"unsafe"

	pureobjc "github.com/ebitengine/purego/objc"
)

// Exception is an Objective-C exception that Try has caught.
type Exception struct{ Name, Reason string }

func (e *Exception) Error() string { return e.Name + ": " + e.Reason }

// Try sends a message whose arguments are objects and whose result nobody needs, and returns the
// exception that it raises, as an *Exception, or nil.
//
// An exception must never reach a Go frame: it cannot be unwound, and recover does not see it. Go without cgo has
// no @try either, so NSInvocationOperation runs the message. It is documented to catch what the
// invocation raises and to keep it for its result method. start runs the operation at once and on the calling
// thread, so the message is as synchronous as a plain one. The result method would raise the exception again;
// the instance variable, which is in the public header, does not.
//
// Try is only for an exception raised below the message in native code. If the message calls back into
// Go, that callback must not let one through either. Call it in an autorelease pool.
func Try(target pureobjc.ID, sel string, args ...pureobjc.ID) error {
	signature := pureobjc.Send[pureobjc.ID](target, Sel("methodSignatureForSelector:"), Sel(sel))
	if signature == 0 {
		return &Exception{"NSInvalidArgumentException", "unrecognized selector " + sel}
	}
	invocation := pureobjc.Send[pureobjc.ID](pureobjc.ID(Class("NSInvocation")), Sel("invocationWithMethodSignature:"), signature)
	invocation.Send(Sel("setTarget:"), target)
	invocation.Send(Sel("setSelector:"), Sel(sel))
	for i := range args { // 0 and 1 are self and _cmd
		invocation.Send(Sel("setArgument:atIndex:"), unsafe.Pointer(&args[i]), i+2)
	}
	operation := pureobjc.ID(Class("NSInvocationOperation")).Send(Sel("alloc")).Send(Sel("initWithInvocation:"), invocation)
	defer Release(operation)
	operation.Send(Sel("start"))
	exception := operation.GetIvar(operationException())
	if exception == 0 {
		return nil
	}
	return &Exception{GoString(exception.Send(Sel("name"))), GoString(exception.Send(Sel("reason")))}
}

var operationException = sync.OnceValue(func() pureobjc.Ivar {
	ivar := Class("NSInvocationOperation").InstanceVariable("_exception")
	if ivar == 0 {
		panic("objc: NSInvocationOperation has no _exception")
	}
	return ivar
})
