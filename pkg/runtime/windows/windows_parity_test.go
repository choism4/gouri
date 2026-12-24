package windows_test

import (
	"testing"
	"unsafe"

	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

func TestCOMLayout(t *testing.T) {
	ptrSize := unsafe.Sizeof(uintptr(0))
	if got := unsafe.Offsetof(winrt.ICoreWebView2Settings2Vtbl{}.PutUserAgent); got != 22*ptrSize {
		t.Fatalf("PutUserAgent offset = %d, want %d", got, 22*ptrSize)
	}
	if got := unsafe.Offsetof(winrt.ICoreWebView2_4Vtbl{}.AddDownloadStarting); got != 75*ptrSize {
		t.Fatalf("AddDownloadStarting offset = %d, want %d", got, 75*ptrSize)
	}
	if got := unsafe.Offsetof(winrt.ICoreWebView2NavigationStartingEventArgsVtbl{}.PutCancel); got != 8*ptrSize {
		t.Fatalf("NavigationStarting.PutCancel offset = %d, want %d", got, 8*ptrSize)
	}
	if got := unsafe.Offsetof(winrt.ICoreWebView2DownloadStartingEventArgsVtbl{}.PutResultFilePath); got != 7*ptrSize {
		t.Fatalf("DownloadStarting.PutResultFilePath offset = %d, want %d", got, 7*ptrSize)
	}
	if got := unsafe.Offsetof(winrt.ICoreWebView2DownloadOperationVtbl{}.GetState); got != 16*ptrSize {
		t.Fatalf("DownloadOperation.GetState offset = %d, want %d", got, 16*ptrSize)
	}
	if winrt.IIDCoreWebView2_4.String() != "{20D02D59-6DF2-42DC-BD06-F98A694B1302}" {
		t.Fatalf("unexpected IIDCoreWebView2_4: %s", winrt.IIDCoreWebView2_4.String())
	}
	if winrt.IIDCoreWebView2Settings2.String() != "{EE9A0F68-F46C-4E32-AC23-EF8CAC224D2A}" {
		t.Fatalf("unexpected IIDCoreWebView2Settings2: %s", winrt.IIDCoreWebView2Settings2.String())
	}
}
