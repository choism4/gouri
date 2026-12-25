// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// CoreWebView2EnvironmentOptions of webview2-com 0.39.1 (src/options.rs) as a COM object.

//go:build windows

package webview2

import (
	"sync"
	"syscall"
	"unsafe"

	webview2sys "github.com/choism4/gouri/internal/port/sys/webview2"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

// The options, in the order of the interfaces and their slots.
const (
	optionAdditionalBrowserArguments = iota
	optionLanguage
	optionTargetCompatibleBrowserVersion
	optionAllowSingleSignOn
	optionExclusiveUserDataFolderAccess
	optionIsCustomCrashReportingEnabled
	optionCustomSchemeRegistrations
	optionEnableTrackingPrevention
	optionAreBrowserExtensionsEnabled
	optionChannelSearchKind
	optionReleaseChannels
	optionScrollBarStyle
	optionCount
)

// optionInterfaces has the interfaces and their options. Each option is two slots, a
// getter and a setter.
var optionInterfaces = [...]struct {
	iid     win32.GUID
	options []int
}{
	{win32.MustParseGUID("{2FDE08A8-1E9A-4766-8C05-95A9CEB9D1C5}"), []int{
		optionAdditionalBrowserArguments, optionLanguage, optionTargetCompatibleBrowserVersion, optionAllowSingleSignOn}},
	{win32.MustParseGUID("{FF85C98A-1BA7-4A6B-90C8-2B752C89E9E2}"), []int{optionExclusiveUserDataFolderAccess}},
	{win32.MustParseGUID("{4A5C436E-A9E3-4A2E-89C3-910D3513F5CC}"), []int{optionIsCustomCrashReportingEnabled}},
	{win32.MustParseGUID("{AC52D13F-0D38-475A-9DCA-876580D6793E}"), []int{optionCustomSchemeRegistrations}},
	{win32.MustParseGUID("{0AE35D64-C47F-4464-814E-259C345D1501}"), []int{optionEnableTrackingPrevention}},
	{win32.MustParseGUID("{57D29CC3-C84F-42A0-B0E2-EFFBD5E179DE}"), []int{optionAreBrowserExtensionsEnabled}},
	{win32.MustParseGUID("{C48D539F-E39F-441C-AE68-1F66E570BDC5}"), []int{optionChannelSearchKind, optionReleaseChannels}},
	{win32.MustParseGUID("{7C7ECF51-E918-5CAF-853C-E9A2BCC27775}"), []int{optionScrollBarStyle}},
}

// targetProductVersion is CORE_WEBVIEW_TARGET_PRODUCT_VERSION.
const targetProductVersion = "145.0.3800.47"

// optionsObject is the object. Native memory has, for each interface, the address of its
// vtable and the number of the object.
type optionsObject struct {
	memory  unsafe.Pointer
	refs    uint32
	schemes []string
	values  [optionCount]any // string or int32
}

type optionsHeader struct{ vtable, id uintptr }

var (
	optionsMu      sync.Mutex
	optionsLast    uintptr
	optionsObjects = map[uintptr]*optionsObject{}

	// The vtables are package variables, which do not move and are never freed.
	optionsVtables     [len(optionInterfaces)][3 + 2*4]uintptr
	optionsVtablesOnce sync.Once
)

func initOptionsVtables() {
	query, addRef, release := syscall.NewCallback(optionsQueryInterface), syscall.NewCallback(optionsAddRef), syscall.NewCallback(optionsRelease)
	for i, face := range optionInterfaces {
		vtable := &optionsVtables[i]
		vtable[0], vtable[1], vtable[2] = query, addRef, release
		for n, option := range face.options {
			get, set := &vtable[3+2*n], &vtable[4+2*n]
			if option == optionCustomSchemeRegistrations {
				*get = syscall.NewCallback(optionsGetSchemes)
				*set = syscall.NewCallback(func(this, count, schemes uintptr) uintptr { return hrNotImplemented })
				continue
			}
			*get = syscall.NewCallback(func(this, result uintptr) uintptr { return optionsGet(this, option, result) })
			*set = syscall.NewCallback(func(this, value uintptr) uintptr { return optionsSet(this, option, value) })
		}
	}
}

// hrNotImplemented answers SetCustomSchemeRegistrations. Neither wry nor WebView2 calls it.
const hrNotImplemented uintptr = 0x80004001 // E_NOTIMPL

// newEnvironmentOptions makes the object with one reference.
func newEnvironmentOptions(options EnvironmentOptions) unsafe.Pointer {
	optionsVtablesOnce.Do(initOptionsVtables)
	object := &optionsObject{refs: 1, schemes: options.Schemes, values: [optionCount]any{
		optionAdditionalBrowserArguments:     options.AdditionalBrowserArguments,
		optionLanguage:                       options.Language,
		optionTargetCompatibleBrowserVersion: targetProductVersion,
		optionAllowSingleSignOn:              int32(0),
		optionExclusiveUserDataFolderAccess:  int32(0),
		optionIsCustomCrashReportingEnabled:  int32(0),
		optionEnableTrackingPrevention:       int32(1),
		optionAreBrowserExtensionsEnabled:    int32(0),
		optionChannelSearchKind:              int32(0),  // MOST_STABLE
		optionReleaseChannels:                int32(15), // stable, beta, dev and canary
		optionScrollBarStyle:                 options.ScrollBarStyle,
	}}
	if options.AreBrowserExtensionsEnabled {
		object.values[optionAreBrowserExtensionsEnabled] = int32(1)
	}
	object.memory = win32.CoTaskMemAlloc(unsafe.Sizeof(optionsHeader{}) * uintptr(len(optionInterfaces)))
	optionsMu.Lock()
	defer optionsMu.Unlock()
	optionsLast++
	optionsObjects[optionsLast] = object
	for i := range optionInterfaces {
		*object.header(i) = optionsHeader{uintptr(unsafe.Pointer(&optionsVtables[i])), optionsLast}
	}
	return object.memory
}

func (o *optionsObject) header(i int) *optionsHeader {
	return (*optionsHeader)(unsafe.Add(o.memory, uintptr(i)*unsafe.Sizeof(optionsHeader{})))
}

func optionsID(this uintptr) uintptr { return (*optionsHeader)(win32.PtrFromUintptr(this)).id }

func optionsQueryInterface(this, riid, result uintptr) uintptr {
	if riid == 0 || result == 0 {
		return win32.HRESULT_E_POINTER
	}
	iid := *(*win32.GUID)(win32.PtrFromUintptr(riid))
	out := (*uintptr)(win32.PtrFromUintptr(result))
	*out = 0
	optionsMu.Lock()
	defer optionsMu.Unlock()
	object := optionsObjects[optionsID(this)]
	for i, face := range optionInterfaces {
		if object != nil && (iid == face.iid || iid == win32.IIDUnknown) {
			object.refs++
			*out = uintptr(unsafe.Pointer(object.header(i)))
			return win32.HRESULT_S_OK
		}
	}
	return win32.HRESULT_E_NOINTERFACE
}

func optionsAddRef(this uintptr) uintptr {
	optionsMu.Lock()
	defer optionsMu.Unlock()
	object := optionsObjects[optionsID(this)]
	if object == nil {
		return 0
	}
	object.refs++
	return uintptr(object.refs)
}

func optionsRelease(this uintptr) uintptr {
	optionsMu.Lock()
	defer optionsMu.Unlock()
	id := optionsID(this)
	object := optionsObjects[id]
	if object == nil {
		return 0
	}
	object.refs--
	if object.refs == 0 {
		delete(optionsObjects, id)
		win32.CoTaskMemFree(object.memory)
	}
	return uintptr(object.refs)
}

func optionsGet(this uintptr, option int, result uintptr) uintptr {
	if result == 0 {
		return win32.HRESULT_E_POINTER
	}
	optionsMu.Lock()
	defer optionsMu.Unlock()
	object := optionsObjects[optionsID(this)]
	if object == nil {
		return win32.HRESULT_E_FAIL
	}
	switch value := object.values[option].(type) {
	case string:
		var text *uint16 // pwstr_from_str: an empty string is a null pointer
		if value != "" {
			text = win32.CoTaskMemAllocUTF16(value)
		}
		*(*uintptr)(win32.PtrFromUintptr(result)) = uintptr(unsafe.Pointer(text))
	case int32:
		*(*int32)(win32.PtrFromUintptr(result)) = value
	}
	return win32.HRESULT_S_OK
}

func optionsSet(this uintptr, option int, value uintptr) uintptr {
	optionsMu.Lock()
	defer optionsMu.Unlock()
	object := optionsObjects[optionsID(this)]
	if object == nil {
		return win32.HRESULT_E_FAIL
	}
	if _, ok := object.values[option].(string); ok {
		object.values[option] = win32.UTF16PtrToString((*uint16)(win32.PtrFromUintptr(value)))
	} else {
		object.values[option] = int32(value)
	}
	return win32.HRESULT_S_OK
}

// optionsGetSchemes gives the schemes of wry.Extension, whose registrations then belong to WebView2. Upstream has none.
func optionsGetSchemes(this, count, schemes uintptr) uintptr {
	if count == 0 || schemes == 0 {
		return win32.HRESULT_E_POINTER
	}
	var names []string
	optionsMu.Lock()
	if object := optionsObjects[optionsID(this)]; object != nil {
		names = object.schemes
	}
	optionsMu.Unlock()
	*(*uint32)(win32.PtrFromUintptr(count)) = uint32(len(names))
	*(*uintptr)(win32.PtrFromUintptr(schemes)) = 0
	if len(names) == 0 {
		return win32.HRESULT_S_OK
	}
	memory := win32.CoTaskMemAlloc(uintptr(len(names)) * unsafe.Sizeof(uintptr(0)))
	registrations := unsafe.Slice((*uintptr)(memory), len(names))
	for i := range registrations {
		registrations[i] = webview2sys.NewCustomSchemeRegistrationCOM(names[i], names...)
	}
	*(*uintptr)(win32.PtrFromUintptr(schemes)) = uintptr(memory)
	return win32.HRESULT_S_OK
}
