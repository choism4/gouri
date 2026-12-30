package webview2

import (
	"testing"
	"unsafe"
)

type nativeControllerRef struct {
	Controller
	releases int
}

func (c *nativeControllerRef) Pointer() unsafe.Pointer { return unsafe.Pointer(c) }
func (c *nativeControllerRef) Release()                { c.releases++ }

type nativeEnvironmentRef struct {
	Environment
	releases int
}

func (e *nativeEnvironmentRef) Pointer() unsafe.Pointer { return unsafe.Pointer(e) }
func (e *nativeEnvironmentRef) Release()                { e.releases++ }

func TestOwnedBorrowedPointer(t *testing.T) {
	c, e := new(nativeControllerRef), new(nativeEnvironmentRef)
	controller, environment := Own[Controller](c), Own[Environment](e)
	if controller.BorrowedPointer() != uintptr(c.Pointer()) || environment.BorrowedPointer() != uintptr(e.Pointer()) || c.releases != 0 || e.releases != 0 {
		t.Fatal("borrow changed the reference or ownership")
	}
	environment.Release()
	controller.Release()
	if controller.BorrowedPointer() != 0 || environment.BorrowedPointer() != 0 || c.releases != 1 || e.releases != 1 {
		t.Fatal("released a reference twice or returned a stale pointer")
	}
	var empty Owned[Controller]
	if empty.BorrowedPointer() != 0 {
		t.Fatal("empty controller has a pointer")
	}
}
