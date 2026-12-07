//go:build windows

package windows

import (
	"syscall"
	"testing"
	"unsafe"
)

func TestEnvOptions4QueryInterfaceAndCustomSchemeRegistration(t *testing.T) {
	envOpts := newEnvOptionsCOM([]string{"gouri"}, "--autoplay-policy=no-user-gesture-required", "158.0.4370.61")
	defer comRelease(ptrFromUintptr(envOpts))

	primaryVtbl := *(**ICoreWebView2EnvironmentOptionsVtbl)(ptrFromUintptr(envOpts))

	// 1. QueryInterface for Options5 ({0AE35D64-...}) MUST return E_NOINTERFACE.
	iidOptions5 := MustParseGUID("{0AE35D64-C47F-4464-814E-259C345D1501}")
	var opt5Ptr uintptr
	hr, _, _ := syscall.SyscallN(
		primaryVtbl.QueryInterface,
		envOpts,
		uintptr(unsafe.Pointer(&iidOptions5)),
		uintptr(unsafe.Pointer(&opt5Ptr)),
	)
	if hr != HRESULT_E_NOINTERFACE || opt5Ptr != 0 {
		t.Fatalf("QI(Options5) = (0x%08x, 0x%x), want (E_NOINTERFACE, 0)", uint32(hr), opt5Ptr)
	}

	// 2. QueryInterface for Options4 ({AC52D13F-...}) MUST return a distinct sub-object pointer.
	iidOptions4 := IIDCoreWebView2EnvironmentOptions4
	var opt4Ptr uintptr
	hr, _, _ = syscall.SyscallN(
		primaryVtbl.QueryInterface,
		envOpts,
		uintptr(unsafe.Pointer(&iidOptions4)),
		uintptr(unsafe.Pointer(&opt4Ptr)),
	)
	if !SucceededHRESULT(hr) || opt4Ptr == 0 {
		t.Fatalf("QI(Options4) failed: hr=0x%08x ptr=0x%x", uint32(hr), opt4Ptr)
	}
	defer comRelease(ptrFromUintptr(opt4Ptr))
	if opt4Ptr == envOpts {
		t.Fatalf("QI(Options4) returned primary pointer 0x%x; want distinct sub-object vtable pointer", opt4Ptr)
	}

	// 3. Slot 3 on Options4 sub-object invokes GetCustomSchemeRegistrations.
	opt4Vtbl := *(**ICoreWebView2EnvironmentOptions4Vtbl)(ptrFromUintptr(opt4Ptr))
	var count uint32
	var regsArrPtr uintptr
	hr, _, _ = syscall.SyscallN(
		opt4Vtbl.GetCustomSchemeRegistrations,
		opt4Ptr,
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&regsArrPtr)),
	)
	if !SucceededHRESULT(hr) || count != 1 || regsArrPtr == 0 {
		t.Fatalf("GetCustomSchemeRegistrations = (hr=0x%08x, count=%d, ptr=0x%x), want (S_OK, 1, non-nil)", uint32(hr), count, regsArrPtr)
	}
	defer coTaskMemFree(ptrFromUintptr(regsArrPtr))

	regs := unsafe.Slice((*uintptr)(ptrFromUintptr(regsArrPtr)), count)
	regPtr := regs[0]
	if regPtr == 0 {
		t.Fatal("registration pointer [0] is nil")
	}
	defer comRelease(ptrFromUintptr(regPtr))

	regVtbl := *(**ICoreWebView2CustomSchemeRegistrationVtbl)(ptrFromUintptr(regPtr))

	// 4. Verify SchemeName == "gouri", TreatAsSecure == 1, HasAuthorityComponent == 1.
	var schemeNamePtr *uint16
	hr, _, _ = syscall.SyscallN(regVtbl.GetSchemeName, regPtr, uintptr(unsafe.Pointer(&schemeNamePtr)))
	if !SucceededHRESULT(hr) || schemeNamePtr == nil {
		t.Fatalf("GetSchemeName failed: hr=0x%08x", uint32(hr))
	}
	if got := takeCOMString(schemeNamePtr); got != "gouri" {
		t.Fatalf("GetSchemeName = %q, want %q", got, "gouri")
	}

	var treatAsSecure int32
	hr, _, _ = syscall.SyscallN(regVtbl.GetTreatAsSecure, regPtr, uintptr(unsafe.Pointer(&treatAsSecure)))
	if !SucceededHRESULT(hr) || treatAsSecure != 1 {
		t.Fatalf("GetTreatAsSecure = (hr=0x%08x, %d), want (S_OK, 1)", uint32(hr), treatAsSecure)
	}

	var hasAuthority int32
	hr, _, _ = syscall.SyscallN(regVtbl.GetHasAuthorityComponent, regPtr, uintptr(unsafe.Pointer(&hasAuthority)))
	if !SucceededHRESULT(hr) || hasAuthority != 1 {
		t.Fatalf("GetHasAuthorityComponent = (hr=0x%08x, %d), want (S_OK, 1)", uint32(hr), hasAuthority)
	}

	// 5. Verify GetAllowedOrigins returns valid scheme://host patterns allocated via CoTaskMemAlloc.
	var originsCount uint32
	var originsArrPtr uintptr
	hr, _, _ = syscall.SyscallN(
		regVtbl.GetAllowedOrigins,
		regPtr,
		uintptr(unsafe.Pointer(&originsCount)),
		uintptr(unsafe.Pointer(&originsArrPtr)),
	)
	if !SucceededHRESULT(hr) || originsCount == 0 || originsArrPtr == 0 {
		t.Fatalf("GetAllowedOrigins = (hr=0x%08x, count=%d, ptr=0x%x)", uint32(hr), originsCount, originsArrPtr)
	}
	origins := unsafe.Slice((**uint16)(ptrFromUintptr(originsArrPtr)), originsCount)
	var decoded []string
	for _, p := range origins {
		decoded = append(decoded, takeCOMString(p))
	}
	coTaskMemFree(ptrFromUintptr(originsArrPtr))
	if len(decoded) == 0 || decoded[0] != "gouri://*" {
		t.Fatalf("GetAllowedOrigins = %v, want first entry gouri://*", decoded)
	}

	// 6. Verify TargetCompatibleBrowserVersion returns 158.0.4370.61.
	var targetVerPtr *uint16
	hr, _, _ = syscall.SyscallN(primaryVtbl.GetTargetCompatibleBrowserVersion, envOpts, uintptr(unsafe.Pointer(&targetVerPtr)))
	if !SucceededHRESULT(hr) || targetVerPtr == nil {
		t.Fatalf("GetTargetCompatibleBrowserVersion failed: hr=0x%08x", uint32(hr))
	}
	if got := takeCOMString(targetVerPtr); got != "158.0.4370.61" {
		t.Fatalf("GetTargetCompatibleBrowserVersion = %q, want %q", got, "158.0.4370.61")
	}
}
