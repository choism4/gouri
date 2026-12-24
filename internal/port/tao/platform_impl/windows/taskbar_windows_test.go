// SPDX-License-Identifier: Apache-2.0 OR MIT
//go:build windows

package windows

import (
	"errors"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	syswin "github.com/choism4/gouri/internal/port/sys/win32"
)

func TestCoCreateTaskbarListEdgeCases(t *testing.T) {
	wantIID := syswin.MustParseGUID("{56FDF342-FD6D-11D0-958A-006097C9A090}")
	if iidTaskbarList != wantIID {
		t.Fatalf("iidTaskbarList = %v, want %v", iidTaskbarList, wantIID)
	}

	var dummy byte
	nonNil := unsafe.Pointer(&dummy)

	// hr < 0 with non-nil pointer must release the leaked object and return the HRESULT.
	var released unsafe.Pointer
	const eFail uintptr = 0x80004005
	list, err := coCreateTaskbarList(iidTaskbarList, func(_, _ *syswin.GUID, out *unsafe.Pointer) uintptr {
		*out = nonNil
		return eFail
	}, func(p unsafe.Pointer) { released = p })
	if list != nil || !errors.Is(err, syscall.Errno(uint32(eFail))) || released != nonNil {
		t.Fatalf("hr<0 non-nil: list=%v err=%v released=%v", list, err, released)
	}

	// hr >= 0 with nil pointer must return a clear error (not Errno(0)).
	released = nil
	list, err = coCreateTaskbarList(iidTaskbarList, func(_, _ *syswin.GUID, out *unsafe.Pointer) uintptr {
		*out = nil
		return 0
	}, func(p unsafe.Pointer) { released = p })
	if list != nil || err == nil || !strings.Contains(err.Error(), "nil ITaskbarList") || released != nil {
		t.Fatalf("hr>=0 nil: list=%v err=%v released=%v", list, err, released)
	}

	// hr >= 0 with non-nil pointer succeeds and wraps the pointer.
	var gotIID syswin.GUID
	list, err = coCreateTaskbarList(iidTaskbarList, func(_, iid *syswin.GUID, out *unsafe.Pointer) uintptr {
		gotIID = *iid
		*out = nonNil
		return 0
	}, nil)
	if err != nil || gotIID != wantIID {
		t.Fatalf("success: err=%v gotIID=%v", err, gotIID)
	}
	if sl, ok := list.(shellList); !ok || sl.ptr != nonNil {
		t.Fatalf("unexpected list %T %v", list, list)
	}
}
