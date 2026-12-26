//go:build windows

package webview2

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

func TestEnvOptions4QueryInterfaceAndCustomSchemeRegistration(t *testing.T) {
	envOpts := NewEnvOptionsCOM([]string{"gouri"}, "--autoplay-policy=no-user-gesture-required", "158.0.4370.61")
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(envOpts))

	primaryVtbl := *(**ICoreWebView2EnvironmentOptionsVtbl)(syswin32.PtrFromUintptr(envOpts))

	// 1. QueryInterface for Options5 ({0AE35D64-...}) MUST return E_NOINTERFACE.
	iidOptions5 := syswin32.MustParseGUID("{0AE35D64-C47F-4464-814E-259C345D1501}")
	var opt5Ptr uintptr
	hr, _, _ := syswin32.ComSyscall(
		primaryVtbl.QueryInterface,
		envOpts,
		uintptr(unsafe.Pointer(&iidOptions5)),
		uintptr(unsafe.Pointer(&opt5Ptr)),
	)
	if hr != syswin32.HRESULT_E_NOINTERFACE || opt5Ptr != 0 {
		t.Fatalf("QI(Options5) = (0x%08x, 0x%x), want (E_NOINTERFACE, 0)", uint32(hr), opt5Ptr)
	}

	// 2. QueryInterface for Options4 ({AC52D13F-...}) MUST return a distinct sub-object pointer.
	iidOptions4 := IIDCoreWebView2EnvironmentOptions4
	var opt4Ptr uintptr
	hr, _, _ = syswin32.ComSyscall(
		primaryVtbl.QueryInterface,
		envOpts,
		uintptr(unsafe.Pointer(&iidOptions4)),
		uintptr(unsafe.Pointer(&opt4Ptr)),
	)
	if !syswin32.SucceededHRESULT(hr) || opt4Ptr == 0 {
		t.Fatalf("QI(Options4) failed: hr=0x%08x ptr=0x%x", uint32(hr), opt4Ptr)
	}
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(opt4Ptr))
	if opt4Ptr == envOpts {
		t.Fatalf("QI(Options4) returned primary pointer 0x%x; want distinct sub-object vtable pointer", opt4Ptr)
	}

	// 3. Slot 3 on Options4 sub-object invokes GetCustomSchemeRegistrations.
	opt4Vtbl := *(**ICoreWebView2EnvironmentOptions4Vtbl)(syswin32.PtrFromUintptr(opt4Ptr))
	var count uint32
	var regsArrPtr uintptr
	hr, _, _ = syswin32.ComSyscall(
		opt4Vtbl.GetCustomSchemeRegistrations,
		opt4Ptr,
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&regsArrPtr)),
	)
	if !syswin32.SucceededHRESULT(hr) || count != 1 || regsArrPtr == 0 {
		t.Fatalf("GetCustomSchemeRegistrations = (hr=0x%08x, count=%d, ptr=0x%x), want (S_OK, 1, non-nil)", uint32(hr), count, regsArrPtr)
	}
	defer syswin32.CoTaskMemFree(syswin32.PtrFromUintptr(regsArrPtr))

	regs := unsafe.Slice((*uintptr)(syswin32.PtrFromUintptr(regsArrPtr)), count)
	regPtr := regs[0]
	if regPtr == 0 {
		t.Fatal("registration pointer [0] is nil")
	}
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(regPtr))

	regVtbl := *(**ICoreWebView2CustomSchemeRegistrationVtbl)(syswin32.PtrFromUintptr(regPtr))

	// 4. Verify SchemeName == "gouri", TreatAsSecure == 1, HasAuthorityComponent == 1.
	var schemeNamePtr *uint16
	hr, _, _ = syswin32.ComSyscall(regVtbl.GetSchemeName, regPtr, uintptr(unsafe.Pointer(&schemeNamePtr)))
	if !syswin32.SucceededHRESULT(hr) || schemeNamePtr == nil {
		t.Fatalf("GetSchemeName failed: hr=0x%08x", uint32(hr))
	}
	if got := syswin32.TakeCOMString(schemeNamePtr); got != "gouri" {
		t.Fatalf("GetSchemeName = %q, want %q", got, "gouri")
	}

	var treatAsSecure int32
	hr, _, _ = syswin32.ComSyscall(regVtbl.GetTreatAsSecure, regPtr, uintptr(unsafe.Pointer(&treatAsSecure)))
	if !syswin32.SucceededHRESULT(hr) || treatAsSecure != 1 {
		t.Fatalf("GetTreatAsSecure = (hr=0x%08x, %d), want (S_OK, 1)", uint32(hr), treatAsSecure)
	}

	var hasAuthority int32
	hr, _, _ = syswin32.ComSyscall(regVtbl.GetHasAuthorityComponent, regPtr, uintptr(unsafe.Pointer(&hasAuthority)))
	if !syswin32.SucceededHRESULT(hr) || hasAuthority != 1 {
		t.Fatalf("GetHasAuthorityComponent = (hr=0x%08x, %d), want (S_OK, 1)", uint32(hr), hasAuthority)
	}

	// 5. Verify GetAllowedOrigins returns valid scheme://host patterns allocated via CoTaskMemAlloc.
	var originsCount uint32
	var originsArrPtr uintptr
	hr, _, _ = syswin32.ComSyscall(
		regVtbl.GetAllowedOrigins,
		regPtr,
		uintptr(unsafe.Pointer(&originsCount)),
		uintptr(unsafe.Pointer(&originsArrPtr)),
	)
	if !syswin32.SucceededHRESULT(hr) || originsCount == 0 || originsArrPtr == 0 {
		t.Fatalf("GetAllowedOrigins = (hr=0x%08x, count=%d, ptr=0x%x)", uint32(hr), originsCount, originsArrPtr)
	}
	origins := unsafe.Slice((**uint16)(syswin32.PtrFromUintptr(originsArrPtr)), originsCount)
	var decoded []string
	for _, p := range origins {
		decoded = append(decoded, syswin32.TakeCOMString(p))
	}
	syswin32.CoTaskMemFree(syswin32.PtrFromUintptr(originsArrPtr))
	if len(decoded) == 0 || decoded[0] != "gouri://*" {
		t.Fatalf("GetAllowedOrigins = %v, want first entry gouri://*", decoded)
	}

	// 6. Verify TargetCompatibleBrowserVersion returns 158.0.4370.61.
	var targetVerPtr *uint16
	hr, _, _ = syswin32.ComSyscall(primaryVtbl.GetTargetCompatibleBrowserVersion, envOpts, uintptr(unsafe.Pointer(&targetVerPtr)))
	if !syswin32.SucceededHRESULT(hr) || targetVerPtr == nil {
		t.Fatalf("GetTargetCompatibleBrowserVersion failed: hr=0x%08x", uint32(hr))
	}
	if got := syswin32.TakeCOMString(targetVerPtr); got != "158.0.4370.61" {
		t.Fatalf("GetTargetCompatibleBrowserVersion = %q, want %q", got, "158.0.4370.61")
	}
}

func TestEnvOptions4MultiSchemeCrossOriginAllowedOrigins(t *testing.T) {
	envOpts := NewEnvOptionsCOM([]string{"gouri", "asset", "custom"}, "", "158.0.4370.61")
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(envOpts))

	primaryVtbl := *(**ICoreWebView2EnvironmentOptionsVtbl)(syswin32.PtrFromUintptr(envOpts))
	iidOptions4 := IIDCoreWebView2EnvironmentOptions4
	var opt4Ptr uintptr
	hr, _, _ := syswin32.ComSyscall(
		primaryVtbl.QueryInterface,
		envOpts,
		uintptr(unsafe.Pointer(&iidOptions4)),
		uintptr(unsafe.Pointer(&opt4Ptr)),
	)
	if !syswin32.SucceededHRESULT(hr) || opt4Ptr == 0 {
		t.Fatalf("QI(Options4) failed: hr=0x%08x", uint32(hr))
	}
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(opt4Ptr))

	opt4Vtbl := *(**ICoreWebView2EnvironmentOptions4Vtbl)(syswin32.PtrFromUintptr(opt4Ptr))
	var count uint32
	var regsArrPtr uintptr
	hr, _, _ = syswin32.ComSyscall(
		opt4Vtbl.GetCustomSchemeRegistrations,
		opt4Ptr,
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&regsArrPtr)),
	)
	if !syswin32.SucceededHRESULT(hr) || count != 3 || regsArrPtr == 0 {
		t.Fatalf("GetCustomSchemeRegistrations = (hr=0x%08x, count=%d, ptr=0x%x), want count=3", uint32(hr), count, regsArrPtr)
	}
	defer syswin32.CoTaskMemFree(syswin32.PtrFromUintptr(regsArrPtr))

	regs := unsafe.Slice((*uintptr)(syswin32.PtrFromUintptr(regsArrPtr)), count)
	gotByScheme := make(map[string][]string, count)
	for _, regPtr := range regs {
		defer syswin32.ComRelease(syswin32.PtrFromUintptr(regPtr))
		regVtbl := *(**ICoreWebView2CustomSchemeRegistrationVtbl)(syswin32.PtrFromUintptr(regPtr))
		var namePtr *uint16
		hr, _, _ = syswin32.ComSyscall(regVtbl.GetSchemeName, regPtr, uintptr(unsafe.Pointer(&namePtr)))
		if !syswin32.SucceededHRESULT(hr) || namePtr == nil {
			t.Fatalf("GetSchemeName failed: hr=0x%08x", uint32(hr))
		}
		name := syswin32.TakeCOMString(namePtr)

		var oCount uint32
		var oArrPtr uintptr
		hr, _, _ = syswin32.ComSyscall(regVtbl.GetAllowedOrigins, regPtr, uintptr(unsafe.Pointer(&oCount)), uintptr(unsafe.Pointer(&oArrPtr)))
		if !syswin32.SucceededHRESULT(hr) || oCount == 0 || oArrPtr == 0 {
			t.Fatalf("GetAllowedOrigins(%s) failed: hr=0x%08x count=%d", name, uint32(hr), oCount)
		}
		origins := unsafe.Slice((**uint16)(syswin32.PtrFromUintptr(oArrPtr)), oCount)
		var decoded []string
		for _, p := range origins {
			decoded = append(decoded, syswin32.TakeCOMString(p))
		}
		syswin32.CoTaskMemFree(syswin32.PtrFromUintptr(oArrPtr))
		gotByScheme[name] = decoded
	}

	requiredOrigins := []string{"gouri://*", "asset://*", "custom://*", "http://*", "https://*"}
	for _, scheme := range []string{"gouri", "asset", "custom"} {
		origins, ok := gotByScheme[scheme]
		if !ok {
			t.Fatalf("missing registration for scheme %q", scheme)
		}
		for _, req := range requiredOrigins {
			found := false
			for _, got := range origins {
				if got == req {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("scheme %q allowedOrigins = %v, missing %q", scheme, origins, req)
			}
		}
	}
}

func TestCompositionControllerSendMouseInputAndCursorABI(t *testing.T) {
	var (
		gotKind      uint32
		gotVKeys     uint32
		gotMouseData uint32
		gotPoint     syswin32.POINT
		gotPtrKind   uint32
		gotPtrInfo   uintptr
		gotAddedH    uintptr
		gotRemoved   int64
	)

	const (
		fakeCursor     uintptr = 0x12345
		fakeCursorID   uint32  = 32649
		fakeTokenValue int64   = 77
	)

	vtbl := &ICoreWebView2CompositionControllerVtbl{
		SendMouseInput: syscall.NewCallback(func(_, kind, vkeys, mouseData, ptPacked uintptr) uintptr {
			gotKind = uint32(kind)
			gotVKeys = uint32(vkeys)
			gotMouseData = uint32(mouseData)
			gotPoint = syswin32.POINT{
				X: int32(uint32(ptPacked)),
				Y: int32(uint32(uint64(ptPacked) >> 32)),
			}
			return syswin32.HRESULT_S_OK
		}),
		SendPointerInput: syscall.NewCallback(func(_, kind, ptrInfo uintptr) uintptr {
			gotPtrKind = uint32(kind)
			gotPtrInfo = ptrInfo
			return syswin32.HRESULT_S_OK
		}),
		GetCursor: syscall.NewCallback(func(_, outCursor uintptr) uintptr {
			*(*uintptr)(syswin32.PtrFromUintptr(outCursor)) = fakeCursor
			return syswin32.HRESULT_S_OK
		}),
		GetSystemCursorId: syscall.NewCallback(func(_, outID uintptr) uintptr {
			*(*uint32)(syswin32.PtrFromUintptr(outID)) = fakeCursorID
			return syswin32.HRESULT_S_OK
		}),
		AddCursorChanged: syscall.NewCallback(func(_, handler, outToken uintptr) uintptr {
			gotAddedH = handler
			*(*EventRegistrationToken)(syswin32.PtrFromUintptr(outToken)) = EventRegistrationToken{Value: fakeTokenValue}
			return syswin32.HRESULT_S_OK
		}),
		RemoveCursorChanged: syscall.NewCallback(func(_, token uintptr) uintptr {
			gotRemoved = int64(token)
			return syswin32.HRESULT_S_OK
		}),
	}
	cc := &ICoreWebView2CompositionController{Vtbl: vtbl}

	negDelta := int32(-120)
	wantDelta := uint32(negDelta)
	wantPt := syswin32.POINT{X: -15, Y: 420}
	if err := cc.SendMouseInput(
		COREWEBVIEW2_MOUSE_EVENT_KIND_WHEEL,
		COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_CONTROL,
		wantDelta,
		wantPt,
	); err != nil {
		t.Fatalf("SendMouseInput error: %v", err)
	}
	if gotKind != COREWEBVIEW2_MOUSE_EVENT_KIND_WHEEL ||
		gotVKeys != COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_CONTROL ||
		gotMouseData != wantDelta ||
		gotPoint != wantPt {
		t.Fatalf("SendMouseInput received (kind=0x%x vkeys=0x%x data=0x%x pt=%+v), want (0x%x, 0x%x, 0x%x, %+v)",
			gotKind, gotVKeys, gotMouseData, gotPoint,
			COREWEBVIEW2_MOUSE_EVENT_KIND_WHEEL, COREWEBVIEW2_MOUSE_EVENT_VIRTUAL_KEYS_CONTROL, wantDelta, wantPt)
	}

	if err := cc.SendPointerInput(COREWEBVIEW2_POINTER_EVENT_KIND_DOWN, 0xCAFE); err != nil {
		t.Fatalf("SendPointerInput error: %v", err)
	}
	if gotPtrKind != COREWEBVIEW2_POINTER_EVENT_KIND_DOWN || gotPtrInfo != 0xCAFE {
		t.Fatalf("SendPointerInput received (0x%x, 0x%x)", gotPtrKind, gotPtrInfo)
	}

	if hCur, err := cc.GetCursor(); err != nil || hCur != fakeCursor {
		t.Fatalf("GetCursor() = (0x%x, %v), want (0x%x, nil)", hCur, err, fakeCursor)
	}
	if cid, err := cc.GetSystemCursorId(); err != nil || cid != fakeCursorID {
		t.Fatalf("GetSystemCursorId() = (%d, %v), want (%d, nil)", cid, err, fakeCursorID)
	}
	tok, err := cc.AddCursorChanged(0xBEEF)
	if err != nil || tok.Value != fakeTokenValue || gotAddedH != 0xBEEF {
		t.Fatalf("AddCursorChanged = (%+v, %v, handler=0x%x)", tok, err, gotAddedH)
	}
	cc.RemoveCursorChanged(tok)
	if gotRemoved != fakeTokenValue {
		t.Fatalf("RemoveCursorChanged token = %d, want %d", gotRemoved, fakeTokenValue)
	}
}

func TestFixedRuntimeDiscovery(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", dir)
	arch := map[string]string{"386": "x86", "amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	path := filepath.Join(dir, "EBWebView", arch, "EmbeddedBrowserWebView.dll")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if got := discoverEmbeddedWebViewDLLs(os.Getenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER")); len(got) != 1 || got[0] != path {
		t.Fatalf("got %v, want %s", got, path)
	}
}
