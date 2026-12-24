//go:build windows

package windows

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// webView2Loader wraps either WebView2Loader.dll or Evergreen Runtime's EmbeddedBrowserWebView.dll.
type webView2Loader struct {
	handle     syscall.Handle
	dllPath    string
	createEnv  uintptr // CreateCoreWebView2EnvironmentWithOptions
	createInt  uintptr // CreateWebViewEnvironmentWithOptionsInternal (fallback)
	isInternal bool
}

var (
	loaderOnce sync.Once
	loaderInst *webView2Loader
	loaderErr  error
)

func loadWebView2Loader() (*webView2Loader, error) {
	loaderOnce.Do(func() {
		loaderInst, loaderErr = discoverAndLoadWebView2()
	})
	return loaderInst, loaderErr
}

func discoverAndLoadWebView2() (*webView2Loader, error) {
	exePath, _ := os.Executable()
	cwd, _ := os.Getwd()

	candidates := BuildWebView2LoaderCandidates(
		os.Getenv("GOURI_WEBVIEW2_LOADER"),
		exePath,
		cwd,
		os.Getenv,
	)

	var errs []string
	for _, cand := range candidates {
		h, err := win32LoadLibrary(cand)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", cand, err))
			continue
		}
		proc, err := win32GetProcAddress(h, "CreateCoreWebView2EnvironmentWithOptions")
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: missing CreateCoreWebView2EnvironmentWithOptions: %v", cand, err))
			continue
		}
		return &webView2Loader{
			handle:    h,
			dllPath:   cand,
			createEnv: proc,
		}, nil
	}

	// Fallback: load EmbeddedBrowserWebView.dll directly from the installed Evergreen WebView2 Runtime.
	for _, ebDLL := range discoverEmbeddedWebViewDLLs() {
		h, err := win32LoadLibrary(ebDLL)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", ebDLL, err))
			continue
		}
		proc, err := win32GetProcAddress(h, "CreateWebViewEnvironmentWithOptionsInternal")
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: missing CreateWebViewEnvironmentWithOptionsInternal: %v", ebDLL, err))
			continue
		}
		return &webView2Loader{
			handle:     h,
			dllPath:    ebDLL,
			createInt:  proc,
			isInternal: true,
		}, nil
	}

	return nil, fmt.Errorf("windows: failed to load WebView2Loader.dll or Microsoft Edge WebView2 Runtime (set GOURI_WEBVIEW2_LOADER or place WebView2Loader.dll next to exe): %s", strings.Join(errs, "; "))
}

func discoverEmbeddedWebViewDLLs() []string {
	archSubdir := "x64"
	switch runtime.GOARCH {
	case "386":
		archSubdir = "x86"
	case "arm64":
		archSubdir = "arm64"
	}

	var out []string
	seen := make(map[string]struct{})
	addFile := func(p string) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		key := strings.ToLower(clean)
		if _, ok := seen[key]; ok {
			return
		}
		if info, err := os.Stat(clean); err == nil && !info.IsDir() {
			seen[key] = struct{}{}
			out = append(out, clean)
		}
	}

	// 1. Check EdgeUpdate ClientState / Clients registry keys for Evergreen WebView2 Runtime.
	const wv2GUID = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	regPaths := []struct {
		root uintptr
		key  string
	}{
		{hkeyLocalMachine, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{hkeyLocalMachine, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{hkeyCurrentUser, `Software\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
	}
	for _, rp := range regPaths {
		if ebDir, ok := regQueryStringValue(rp.root, rp.key, "ebwebview"); ok && ebDir != "" {
			addFile(filepath.Join(ebDir, "EBWebView", archSubdir, "EmbeddedBrowserWebView.dll"))
		}
		if loc, ok := regQueryStringValue(rp.root, rp.key, "location"); ok && loc != "" {
			if pv, okPV := regQueryStringValue(rp.root, rp.key, "pv"); okPV && pv != "" {
				addFile(filepath.Join(loc, pv, "EBWebView", archSubdir, "EmbeddedBrowserWebView.dll"))
			}
		}
	}

	// 2. Scan standard EdgeWebView Application directories in descending version order.
	for _, root := range BuildEmbeddedWebViewRoots(os.Getenv) {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		var versions []string
		for _, e := range entries {
			if e.IsDir() {
				versions = append(versions, e.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(versions)))
		for _, ver := range versions {
			addFile(filepath.Join(root, ver, "EBWebView", archSubdir, "EmbeddedBrowserWebView.dll"))
		}
	}

	return out
}

func (l *webView2Loader) targetCompatibleVersion() string {
	if l == nil {
		return DefaultTargetCompatibleBrowserVersion
	}
	return ExtractWebView2RuntimeVersion(l.dllPath)
}

func (l *webView2Loader) CreateEnvironmentWithOptions(
	browserExecutableFolder string,
	userDataFolder string,
	envOptions uintptr,
	completedHandler uintptr,
) error {
	if l == nil {
		return errors.New("windows: WebView2 loader is nil")
	}
	if l.isInternal {
		// CreateWebViewEnvironmentWithOptionsInternal(checkRunningInstance=1, runtimeType=0, userDataFolder, envOptions, handler)
		userDataPtr := utf16PtrOrNil(userDataFolder)
		r1, _, _ := comSyscall(
			l.createInt,
			WebView2InternalCheckRunningInstance,
			WebView2RuntimeTypeInstalled,
			uintptr(unsafe.Pointer(userDataPtr)),
			envOptions,
			completedHandler,
		)
		runtime.KeepAlive(userDataPtr)
		if !SucceededHRESULT(r1) {
			return fmt.Errorf("CreateWebViewEnvironmentWithOptionsInternal failed: HRESULT 0x%08x", uint32(r1))
		}
		return nil
	}

	browserPtr := utf16PtrOrNil(browserExecutableFolder)
	userDataPtr := utf16PtrOrNil(userDataFolder)
	r1, _, _ := comSyscall(
		l.createEnv,
		uintptr(unsafe.Pointer(browserPtr)),
		uintptr(unsafe.Pointer(userDataPtr)),
		envOptions,
		completedHandler,
	)
	runtime.KeepAlive(browserPtr)
	runtime.KeepAlive(userDataPtr)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("CreateCoreWebView2EnvironmentWithOptions failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

// --- COM Interface Method Wrappers ---

func comAddRef(obj unsafe.Pointer) uint32 {
	if obj == nil {
		return 0
	}
	vtbl := *(**IUnknownVtbl)(obj)
	r1, _, _ := comSyscall(vtbl.AddRef, uintptr(obj))
	return uint32(r1)
}

func comRelease(obj unsafe.Pointer) uint32 {
	if obj == nil {
		return 0
	}
	vtbl := *(**IUnknownVtbl)(obj)
	r1, _, _ := comSyscall(vtbl.Release, uintptr(obj))
	return uint32(r1)
}

func (e *ICoreWebView2Environment) AddRef() uint32  { return comAddRef(unsafe.Pointer(e)) }
func (e *ICoreWebView2Environment) Release() uint32 { return comRelease(unsafe.Pointer(e)) }

func (e *ICoreWebView2Environment) QueryInterface3() (*ICoreWebView2Environment3, error) {
	if e == nil {
		return nil, errors.New("nil ICoreWebView2Environment")
	}
	var out *ICoreWebView2Environment3
	iid := IIDCoreWebView2Environment3
	r1, _, _ := comSyscall(
		e.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(e)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !SucceededHRESULT(r1) || out == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2Environment3) failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (e3 *ICoreWebView2Environment3) Release() uint32 { return comRelease(unsafe.Pointer(e3)) }

func (e3 *ICoreWebView2Environment3) CreateCoreWebView2CompositionController(parentHWND uintptr, handler uintptr) error {
	r1, _, _ := comSyscall(
		e3.Vtbl.CreateCoreWebView2CompositionController,
		uintptr(unsafe.Pointer(e3)),
		parentHWND,
		handler,
	)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("CreateCoreWebView2CompositionController failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (e *ICoreWebView2Environment) CreateCoreWebView2Controller(parentHWND uintptr, handler uintptr) error {
	r1, _, _ := comSyscall(
		e.Vtbl.CreateCoreWebView2Controller,
		uintptr(unsafe.Pointer(e)),
		parentHWND,
		handler,
	)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("CreateCoreWebView2Controller failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (e *ICoreWebView2Environment) CreateWebResourceResponse(
	content *IStream,
	statusCode int,
	reasonPhrase string,
	headers string,
) (*ICoreWebView2WebResourceResponse, error) {
	var resp *ICoreWebView2WebResourceResponse
	reasonPtr := utf16Ptr(reasonPhrase)
	headersPtr := utf16Ptr(headers)
	r1, _, _ := comSyscall(
		e.Vtbl.CreateWebResourceResponse,
		uintptr(unsafe.Pointer(e)),
		uintptr(unsafe.Pointer(content)),
		uintptr(statusCode),
		uintptr(unsafe.Pointer(reasonPtr)),
		uintptr(unsafe.Pointer(headersPtr)),
		uintptr(unsafe.Pointer(&resp)),
	)
	runtime.KeepAlive(reasonPtr)
	runtime.KeepAlive(headersPtr)
	if !SucceededHRESULT(r1) {
		return nil, fmt.Errorf("CreateWebResourceResponse failed: HRESULT 0x%08x", uint32(r1))
	}
	return resp, nil
}

func (c *ICoreWebView2Controller) AddRef() uint32  { return comAddRef(unsafe.Pointer(c)) }
func (c *ICoreWebView2Controller) Release() uint32 { return comRelease(unsafe.Pointer(c)) }

func (c *ICoreWebView2Controller) QueryInterface2() (*ICoreWebView2Controller2, error) {
	if c == nil {
		return nil, errors.New("nil ICoreWebView2Controller")
	}
	var out *ICoreWebView2Controller2
	iid := IIDCoreWebView2Controller2
	r1, _, _ := comSyscall(
		c.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !SucceededHRESULT(r1) || out == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2Controller2) failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (c2 *ICoreWebView2Controller2) Release() uint32 { return comRelease(unsafe.Pointer(c2)) }

func (c2 *ICoreWebView2Controller2) GetDefaultBackgroundColor() (COREWEBVIEW2_COLOR, error) {
	var out COREWEBVIEW2_COLOR
	r1, _, _ := comSyscall(
		c2.Vtbl.GetDefaultBackgroundColor,
		uintptr(unsafe.Pointer(c2)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !SucceededHRESULT(r1) {
		return out, fmt.Errorf("GetDefaultBackgroundColor failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (c2 *ICoreWebView2Controller2) PutDefaultBackgroundColor(color COREWEBVIEW2_COLOR) error {
	r1, _, _ := comSyscall(
		c2.Vtbl.PutDefaultBackgroundColor,
		uintptr(unsafe.Pointer(c2)),
		color.Pack(),
	)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("PutDefaultBackgroundColor failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (cc *ICoreWebView2CompositionController) AddRef() uint32  { return comAddRef(unsafe.Pointer(cc)) }
func (cc *ICoreWebView2CompositionController) Release() uint32 { return comRelease(unsafe.Pointer(cc)) }

func (cc *ICoreWebView2CompositionController) QueryController() (*ICoreWebView2Controller, error) {
	if cc == nil {
		return nil, errors.New("nil ICoreWebView2CompositionController")
	}
	var out *ICoreWebView2Controller
	iid := IIDCoreWebView2Controller
	r1, _, _ := comSyscall(
		cc.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(cc)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !SucceededHRESULT(r1) || out == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2Controller) failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (cc *ICoreWebView2CompositionController) PutRootVisualTarget(visual uintptr) error {
	r1, _, _ := comSyscall(
		cc.Vtbl.PutRootVisualTarget,
		uintptr(unsafe.Pointer(cc)),
		visual,
	)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("PutRootVisualTarget failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (cc *ICoreWebView2CompositionController) SendMouseInput(eventKind, virtualKeys, mouseData uint32, point POINT) error {
	if cc == nil {
		return errors.New("nil ICoreWebView2CompositionController")
	}
	var r1 uintptr
	if unsafe.Sizeof(uintptr(0)) == 4 {
		// 32-bit x86 stdcall pushes 8-byte POINT as two 32-bit words (X, Y).
		r1, _, _ = comSyscall(
			cc.Vtbl.SendMouseInput,
			uintptr(unsafe.Pointer(cc)),
			uintptr(eventKind),
			uintptr(virtualKeys),
			uintptr(mouseData),
			uintptr(uint32(point.X)),
			uintptr(uint32(point.Y)),
		)
	} else {
		// 64-bit Windows (x64 and arm64) passes 8-byte POINT by value in one 64-bit slot.
		r1, _, _ = comSyscall(
			cc.Vtbl.SendMouseInput,
			uintptr(unsafe.Pointer(cc)),
			uintptr(eventKind),
			uintptr(virtualKeys),
			uintptr(mouseData),
			uintptr(point.Pack64()),
		)
	}
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("SendMouseInput failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (cc *ICoreWebView2CompositionController) SendPointerInput(eventKind uint32, pointerInfo uintptr) error {
	if cc == nil {
		return errors.New("nil ICoreWebView2CompositionController")
	}
	r1, _, _ := comSyscall(
		cc.Vtbl.SendPointerInput,
		uintptr(unsafe.Pointer(cc)),
		uintptr(eventKind),
		pointerInfo,
	)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("SendPointerInput failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (cc *ICoreWebView2CompositionController) GetCursor() (uintptr, error) {
	if cc == nil {
		return 0, errors.New("nil ICoreWebView2CompositionController")
	}
	var hCursor uintptr
	r1, _, _ := comSyscall(
		cc.Vtbl.GetCursor,
		uintptr(unsafe.Pointer(cc)),
		uintptr(unsafe.Pointer(&hCursor)),
	)
	if !SucceededHRESULT(r1) {
		return 0, fmt.Errorf("GetCursor failed: HRESULT 0x%08x", uint32(r1))
	}
	return hCursor, nil
}

func (cc *ICoreWebView2CompositionController) GetSystemCursorId() (uint32, error) {
	if cc == nil {
		return 0, errors.New("nil ICoreWebView2CompositionController")
	}
	var id uint32
	r1, _, _ := comSyscall(
		cc.Vtbl.GetSystemCursorId,
		uintptr(unsafe.Pointer(cc)),
		uintptr(unsafe.Pointer(&id)),
	)
	if !SucceededHRESULT(r1) {
		return 0, fmt.Errorf("GetSystemCursorId failed: HRESULT 0x%08x", uint32(r1))
	}
	return id, nil
}

func (cc *ICoreWebView2CompositionController) AddCursorChanged(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	if cc == nil {
		return token, errors.New("nil ICoreWebView2CompositionController")
	}
	r1, _, _ := comSyscall(
		cc.Vtbl.AddCursorChanged,
		uintptr(unsafe.Pointer(cc)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddCursorChanged failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (cc *ICoreWebView2CompositionController) RemoveCursorChanged(token EventRegistrationToken) {
	if cc == nil {
		return
	}
	_, _, _ = comSyscall(
		cc.Vtbl.RemoveCursorChanged,
		uintptr(unsafe.Pointer(cc)),
		uintptr(token.Value),
	)
}

func newCompositionControllerCompletedHandler(fn func(hr uintptr, ctrl *ICoreWebView2CompositionController)) uintptr {
	return newCOMHandler(IIDCoreWebView2CreateCoreWebView2CompositionControllerCompletedHandler, func(arg1, arg2 uintptr) uintptr {
		if fn != nil {
			var ctrl *ICoreWebView2CompositionController
			if arg2 != 0 {
				ctrl = (*ICoreWebView2CompositionController)(ptrFromUintptr(arg2))
			}
			fn(arg1, ctrl)
		}
		return HRESULT_S_OK
	})
}

func (d *IDCompositionDevice) AddRef() uint32  { return comAddRef(unsafe.Pointer(d)) }
func (d *IDCompositionDevice) Release() uint32 { return comRelease(unsafe.Pointer(d)) }

func (d *IDCompositionDevice) Commit() error {
	r1, _, _ := comSyscall(d.Vtbl.Commit, uintptr(unsafe.Pointer(d)))
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionDevice.Commit failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (d *IDCompositionDevice) CreateTargetForHwnd(hwnd uintptr, topMost bool) (*IDCompositionTarget, error) {
	var tm uintptr
	if topMost {
		tm = 1
	}
	var target *IDCompositionTarget
	r1, _, _ := comSyscall(
		d.Vtbl.CreateTargetForHwnd,
		uintptr(unsafe.Pointer(d)),
		hwnd,
		tm,
		uintptr(unsafe.Pointer(&target)),
	)
	if !SucceededHRESULT(r1) || target == nil {
		return nil, fmt.Errorf("IDCompositionDevice.CreateTargetForHwnd failed: HRESULT 0x%08x", uint32(r1))
	}
	return target, nil
}

func (d *IDCompositionDevice) CreateVisual() (*IDCompositionVisual, error) {
	var visual *IDCompositionVisual
	r1, _, _ := comSyscall(
		d.Vtbl.CreateVisual,
		uintptr(unsafe.Pointer(d)),
		uintptr(unsafe.Pointer(&visual)),
	)
	if !SucceededHRESULT(r1) || visual == nil {
		return nil, fmt.Errorf("IDCompositionDevice.CreateVisual failed: HRESULT 0x%08x", uint32(r1))
	}
	return visual, nil
}

func (t *IDCompositionTarget) AddRef() uint32  { return comAddRef(unsafe.Pointer(t)) }
func (t *IDCompositionTarget) Release() uint32 { return comRelease(unsafe.Pointer(t)) }

func (t *IDCompositionTarget) SetRoot(visual *IDCompositionVisual) error {
	r1, _, _ := comSyscall(
		t.Vtbl.SetRoot,
		uintptr(unsafe.Pointer(t)),
		uintptr(unsafe.Pointer(visual)),
	)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionTarget.SetRoot failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (v *IDCompositionVisual) AddRef() uint32  { return comAddRef(unsafe.Pointer(v)) }
func (v *IDCompositionVisual) Release() uint32 { return comRelease(unsafe.Pointer(v)) }

func (v *IDCompositionVisual) SetContent(content uintptr) error {
	r1, _, _ := comSyscall(v.Vtbl.SetContent, uintptr(unsafe.Pointer(v)), content)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionVisual.SetContent failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (v *IDCompositionVisual) AddVisual(child uintptr, insertAbove bool, refVisual uintptr) error {
	var above uintptr
	if insertAbove {
		above = 1
	}
	r1, _, _ := comSyscall(
		v.Vtbl.AddVisual,
		uintptr(unsafe.Pointer(v)),
		child,
		above,
		refVisual,
	)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionVisual.AddVisual failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (v *IDCompositionVisual) RemoveVisual(child uintptr) error {
	r1, _, _ := comSyscall(v.Vtbl.RemoveVisual, uintptr(unsafe.Pointer(v)), child)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionVisual.RemoveVisual failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (v *IDCompositionVisual) RemoveAllVisuals() error {
	r1, _, _ := comSyscall(v.Vtbl.RemoveAllVisuals, uintptr(unsafe.Pointer(v)))
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionVisual.RemoveAllVisuals failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (c *ICoreWebView2Controller) PutIsVisible(visible bool) error {
	var v uintptr
	if visible {
		v = 1
	}
	r1, _, _ := comSyscall(c.Vtbl.PutIsVisible, uintptr(unsafe.Pointer(c)), v)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("PutIsVisible failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (c *ICoreWebView2Controller) PutBounds(rect RECT) error {
	var r1 uintptr
	if runtime.GOARCH == "arm64" {
		// Windows ARM64 AAPCS64 passes 16-byte RECT by value in two 64-bit registers (x1, x2).
		w1 := uintptr(uint64(uint32(rect.Left)) | (uint64(uint32(rect.Top)) << 32))
		w2 := uintptr(uint64(uint32(rect.Right)) | (uint64(uint32(rect.Bottom)) << 32))
		r1, _, _ = comSyscall(
			c.Vtbl.PutBounds,
			uintptr(unsafe.Pointer(c)),
			w1,
			w2,
		)
	} else {
		// Windows x64 ABI passes 16-byte RECT by implicit pointer.
		r1, _, _ = comSyscall(
			c.Vtbl.PutBounds,
			uintptr(unsafe.Pointer(c)),
			uintptr(unsafe.Pointer(&rect)),
		)
	}
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("PutBounds failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

// COREWEBVIEW2_MOVE_FOCUS_REASON values.
const (
	COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC = 0
)

// MoveFocus moves keyboard focus into the WebView2 content.
func (c *ICoreWebView2Controller) MoveFocus(reason uint32) error {
	r1, _, _ := comSyscall(c.Vtbl.MoveFocus, uintptr(unsafe.Pointer(c)), uintptr(reason))
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("MoveFocus failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (c *ICoreWebView2Controller) NotifyParentWindowPositionChanged() {
	_, _, _ = comSyscall(c.Vtbl.NotifyParentWindowPositionChanged, uintptr(unsafe.Pointer(c)))
}

func (c *ICoreWebView2Controller) Close() error {
	r1, _, _ := comSyscall(c.Vtbl.Close, uintptr(unsafe.Pointer(c)))
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("ICoreWebView2Controller.Close failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (c *ICoreWebView2Controller) GetCoreWebView2() (*ICoreWebView2, error) {
	var wv *ICoreWebView2
	r1, _, _ := comSyscall(
		c.Vtbl.GetCoreWebView2,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(&wv)),
	)
	if !SucceededHRESULT(r1) || wv == nil {
		return nil, fmt.Errorf("GetCoreWebView2 failed: HRESULT 0x%08x", uint32(r1))
	}
	return wv, nil
}

func (w *ICoreWebView2) AddRef() uint32  { return comAddRef(unsafe.Pointer(w)) }
func (w *ICoreWebView2) Release() uint32 { return comRelease(unsafe.Pointer(w)) }

func (w *ICoreWebView2) QueryInterface4() (*ICoreWebView2_4, error) {
	if w == nil {
		return nil, fmt.Errorf("nil ICoreWebView2")
	}
	var out *ICoreWebView2_4
	iid := IIDCoreWebView2_4
	r1, _, _ := comSyscall(
		w.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !SucceededHRESULT(r1) || out == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2_4) failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (w *ICoreWebView2) GetSource() string {
	if w == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := comSyscall(w.Vtbl.GetSource, uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return takeCOMString(raw)
}

func (w *ICoreWebView2) AddNavigationStarting(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(
		w.Vtbl.AddNavigationStarting,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddNavigationStarting failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) AddContentLoading(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(
		w.Vtbl.AddContentLoading,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddContentLoading failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveContentLoading(token EventRegistrationToken) {
	_, _, _ = comSyscall(
		w.Vtbl.RemoveContentLoading,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) RemoveNavigationStarting(token EventRegistrationToken) {
	_, _, _ = comSyscall(
		w.Vtbl.RemoveNavigationStarting,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddNewWindowRequested(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(
		w.Vtbl.AddNewWindowRequested,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddNewWindowRequested failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveNewWindowRequested(token EventRegistrationToken) {
	_, _, _ = comSyscall(
		w.Vtbl.RemoveNewWindowRequested,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w4 *ICoreWebView2_4) Release() uint32 { return comRelease(unsafe.Pointer(w4)) }

func (w4 *ICoreWebView2_4) AddDownloadStarting(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(
		w4.Vtbl.AddDownloadStarting,
		uintptr(unsafe.Pointer(w4)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddDownloadStarting failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w4 *ICoreWebView2_4) RemoveDownloadStarting(token EventRegistrationToken) {
	_, _, _ = comSyscall(
		w4.Vtbl.RemoveDownloadStarting,
		uintptr(unsafe.Pointer(w4)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) GetSettings() (*ICoreWebView2Settings, error) {
	var settings *ICoreWebView2Settings
	r1, _, _ := comSyscall(
		w.Vtbl.GetSettings,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(&settings)),
	)
	if !SucceededHRESULT(r1) || settings == nil {
		return nil, fmt.Errorf("GetSettings failed: HRESULT 0x%08x", uint32(r1))
	}
	return settings, nil
}

func (w *ICoreWebView2) Navigate(rawURL string) error {
	urlPtr := utf16Ptr(rawURL)
	r1, _, _ := comSyscall(
		w.Vtbl.Navigate,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(urlPtr)),
	)
	runtime.KeepAlive(urlPtr)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("Navigate(%q) failed: HRESULT 0x%08x", rawURL, uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) Reload() error {
	r1, _, _ := comSyscall(w.Vtbl.Reload, uintptr(unsafe.Pointer(w)))
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("Reload failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) NavigateToString(html string) error {
	htmlPtr := utf16Ptr(html)
	r1, _, _ := comSyscall(
		w.Vtbl.NavigateToString,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(htmlPtr)),
	)
	runtime.KeepAlive(htmlPtr)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("NavigateToString failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) AddNavigationCompleted(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(
		w.Vtbl.AddNavigationCompleted,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddNavigationCompleted failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveNavigationCompleted(token EventRegistrationToken) {
	_, _, _ = comSyscall(
		w.Vtbl.RemoveNavigationCompleted,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddProcessFailed(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(
		w.Vtbl.AddProcessFailed,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddProcessFailed failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveProcessFailed(token EventRegistrationToken) {
	_, _, _ = comSyscall(
		w.Vtbl.RemoveProcessFailed,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddWindowCloseRequested(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(w.Vtbl.AddWindowCloseRequested, uintptr(unsafe.Pointer(w)), handler, uintptr(unsafe.Pointer(&token)))
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddWindowCloseRequested failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveWindowCloseRequested(token EventRegistrationToken) {
	_, _, _ = comSyscall(w.Vtbl.RemoveWindowCloseRequested, uintptr(unsafe.Pointer(w)), uintptr(token.Value))
}

func newWindowCloseRequestedHandler(fn func()) uintptr {
	return newCOMHandler(IIDCoreWebView2WindowCloseRequestedEventHandler, func(_, _ uintptr) uintptr {
		fn()
		return HRESULT_S_OK
	})
}

func (w *ICoreWebView2) AddContainsFullScreenElementChanged(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(w.Vtbl.AddContainsFullScreenElementChanged, uintptr(unsafe.Pointer(w)), handler, uintptr(unsafe.Pointer(&token)))
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddContainsFullScreenElementChanged failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveContainsFullScreenElementChanged(token EventRegistrationToken) {
	_, _, _ = comSyscall(w.Vtbl.RemoveContainsFullScreenElementChanged, uintptr(unsafe.Pointer(w)), uintptr(token.Value))
}

func (w *ICoreWebView2) GetContainsFullScreenElement() (bool, error) {
	var val int32
	r1, _, _ := comSyscall(w.Vtbl.GetContainsFullScreenElement, uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(&val)))
	if !SucceededHRESULT(r1) {
		return false, fmt.Errorf("GetContainsFullScreenElement failed: HRESULT 0x%08x", uint32(r1))
	}
	return val != 0, nil
}

func newContainsFullScreenElementChangedHandler(fn func(sender *ICoreWebView2)) uintptr {
	return newCOMHandler(IIDCoreWebView2ContainsFullScreenElementChangedEventHandler, func(sender, _ uintptr) uintptr {
		if fn != nil {
			var wv *ICoreWebView2
			if sender != 0 {
				wv = (*ICoreWebView2)(ptrFromUintptr(sender))
			}
			fn(wv)
		}
		return HRESULT_S_OK
	})
}

func (t *ITaskbarList2) Release() {
	if t == nil || t.Vtbl == nil {
		return
	}
	_, _, _ = comSyscall(t.Vtbl.Release, uintptr(unsafe.Pointer(t)))
}

func (t *ITaskbarList2) HrInit() uintptr {
	if t == nil || t.Vtbl == nil {
		return HRESULT_E_POINTER
	}
	r1, _, _ := comSyscall(t.Vtbl.HrInit, uintptr(unsafe.Pointer(t)))
	return r1
}

func (t *ITaskbarList2) MarkFullscreenWindow(hwnd uintptr, fullscreen bool) uintptr {
	if t == nil || t.Vtbl == nil {
		return HRESULT_E_POINTER
	}
	var flag uintptr
	if fullscreen {
		flag = 1
	}
	r1, _, _ := comSyscall(t.Vtbl.MarkFullscreenWindow, uintptr(unsafe.Pointer(t)), hwnd, flag)
	return r1
}

// AddScriptToExecuteOnDocumentCreated registers js and calls done with the result
// when WebView2 has finished. A document that starts to load before that may run
// without js. done is not called when an error is returned.
func (w *ICoreWebView2) AddScriptToExecuteOnDocumentCreated(js string, done func(error)) error {
	handler := newCOMHandler(IIDCoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler, func(hr, _ uintptr) uintptr {
		var err error
		if !SucceededHRESULT(hr) {
			err = fmt.Errorf("AddScriptToExecuteOnDocumentCreated failed: HRESULT 0x%08x", uint32(hr))
		}
		done(err)
		return HRESULT_S_OK
	})
	defer comRelease(ptrFromUintptr(handler))
	jsPtr := utf16Ptr(js)
	r1, _, _ := comSyscall(
		w.Vtbl.AddScriptToExecuteOnDocumentCreated,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(jsPtr)),
		handler,
	)
	runtime.KeepAlive(jsPtr)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("AddScriptToExecuteOnDocumentCreated failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) ExecuteScript(js string) error {
	jsPtr := utf16Ptr(js)
	r1, _, _ := comSyscall(
		w.Vtbl.ExecuteScript,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(jsPtr)),
		0,
	)
	runtime.KeepAlive(jsPtr)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("ExecuteScript failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) AddWebMessageReceived(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(
		w.Vtbl.AddWebMessageReceived,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddWebMessageReceived failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveWebMessageReceived(token EventRegistrationToken) {
	_, _, _ = comSyscall(
		w.Vtbl.RemoveWebMessageReceived,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddWebResourceRequested(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(
		w.Vtbl.AddWebResourceRequested,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddWebResourceRequested failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveWebResourceRequested(token EventRegistrationToken) {
	_, _, _ = comSyscall(
		w.Vtbl.RemoveWebResourceRequested,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddWebResourceRequestedFilter(uriPattern string, resourceContext uintptr) error {
	patPtr := utf16Ptr(uriPattern)
	r1, _, _ := comSyscall(
		w.Vtbl.AddWebResourceRequestedFilter,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(patPtr)),
		resourceContext,
	)
	runtime.KeepAlive(patPtr)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("AddWebResourceRequestedFilter(%q) failed: HRESULT 0x%08x", uriPattern, uint32(r1))
	}
	return nil
}

func (s *ICoreWebView2Settings) Release() uint32 { return comRelease(unsafe.Pointer(s)) }

func (s *ICoreWebView2Settings) PutIsScriptEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = comSyscall(s.Vtbl.PutIsScriptEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) PutIsWebMessageEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = comSyscall(s.Vtbl.PutIsWebMessageEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) PutAreDefaultScriptDialogsEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = comSyscall(s.Vtbl.PutAreDefaultScriptDialogsEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) PutIsStatusBarEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = comSyscall(s.Vtbl.PutIsStatusBarEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) GetIsStatusBarEnabled() (bool, error) {
	var v int32
	r1, _, _ := comSyscall(s.Vtbl.GetIsStatusBarEnabled, uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(&v)))
	if !SucceededHRESULT(r1) {
		return false, fmt.Errorf("get_IsStatusBarEnabled failed: HRESULT 0x%08x", uint32(r1))
	}
	return v != 0, nil
}

func (s *ICoreWebView2Settings) PutAreDevToolsEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = comSyscall(s.Vtbl.PutAreDevToolsEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) QuerySettings2() (*ICoreWebView2Settings2, error) {
	if s == nil {
		return nil, fmt.Errorf("nil ICoreWebView2Settings")
	}
	var s2 *ICoreWebView2Settings2
	iid := IIDCoreWebView2Settings2
	r1, _, _ := comSyscall(
		s.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(s)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&s2)),
	)
	if !SucceededHRESULT(r1) || s2 == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2Settings2) failed: HRESULT 0x%08x", uint32(r1))
	}
	return s2, nil
}

func (s2 *ICoreWebView2Settings2) Release() uint32 { return comRelease(unsafe.Pointer(s2)) }

func (s2 *ICoreWebView2Settings2) PutUserAgent(userAgent string) error {
	uaPtr := utf16Ptr(userAgent)
	r1, _, _ := comSyscall(
		s2.Vtbl.PutUserAgent,
		uintptr(unsafe.Pointer(s2)),
		uintptr(unsafe.Pointer(uaPtr)),
	)
	runtime.KeepAlive(uaPtr)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("PutUserAgent failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (a *ICoreWebView2WebMessageReceivedEventArgs) GetSource() string {
	if a == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := comSyscall(
		a.Vtbl.GetSource,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&raw)),
	)
	if !SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return takeCOMString(raw)
}

func (a *ICoreWebView2WebMessageReceivedEventArgs) TryGetWebMessageAsString() (string, bool) {
	var raw *uint16
	r1, _, _ := comSyscall(
		a.Vtbl.TryGetWebMessageAsString,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&raw)),
	)
	if !SucceededHRESULT(r1) || raw == nil {
		return "", false
	}
	return takeCOMString(raw), true
}

func (a *ICoreWebView2WebMessageReceivedEventArgs) GetWebMessageAsJson() (string, bool) {
	var raw *uint16
	r1, _, _ := comSyscall(
		a.Vtbl.GetWebMessageAsJson,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&raw)),
	)
	if !SucceededHRESULT(r1) || raw == nil {
		return "", false
	}
	return takeCOMString(raw), true
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) AddRef() uint32 {
	return comAddRef(unsafe.Pointer(a))
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) Release() uint32 {
	return comRelease(unsafe.Pointer(a))
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) GetRequest() (*ICoreWebView2WebResourceRequest, error) {
	var req *ICoreWebView2WebResourceRequest
	r1, _, _ := comSyscall(
		a.Vtbl.GetRequest,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&req)),
	)
	if !SucceededHRESULT(r1) || req == nil {
		return nil, fmt.Errorf("GetRequest failed: HRESULT 0x%08x", uint32(r1))
	}
	return req, nil
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) PutResponse(resp *ICoreWebView2WebResourceResponse) error {
	r1, _, _ := comSyscall(
		a.Vtbl.PutResponse,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(resp)),
	)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("PutResponse failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) GetDeferral() (*ICoreWebView2Deferral, error) {
	var def *ICoreWebView2Deferral
	r1, _, _ := comSyscall(
		a.Vtbl.GetDeferral,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&def)),
	)
	if !SucceededHRESULT(r1) || def == nil {
		return nil, fmt.Errorf("GetDeferral failed: HRESULT 0x%08x", uint32(r1))
	}
	return def, nil
}

func (r *ICoreWebView2WebResourceRequest) Release() uint32 { return comRelease(unsafe.Pointer(r)) }

func (r *ICoreWebView2WebResourceRequest) GetUri() string {
	var raw *uint16
	r1, _, _ := comSyscall(r.Vtbl.GetUri, uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return takeCOMString(raw)
}

func (r *ICoreWebView2WebResourceRequest) GetMethod() string {
	var raw *uint16
	r1, _, _ := comSyscall(r.Vtbl.GetMethod, uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(r1) || raw == nil {
		return "GET"
	}
	return takeCOMString(raw)
}

func (r *ICoreWebView2WebResourceRequest) GetContent() *IStream {
	var s *IStream
	r1, _, _ := comSyscall(r.Vtbl.GetContent, uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&s)))
	if !SucceededHRESULT(r1) {
		return nil
	}
	return s
}

func (r *ICoreWebView2WebResourceRequest) GetHeaders() *ICoreWebView2HttpRequestHeaders {
	var h *ICoreWebView2HttpRequestHeaders
	r1, _, _ := comSyscall(r.Vtbl.GetHeaders, uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&h)))
	if !SucceededHRESULT(r1) {
		return nil
	}
	return h
}

func (r *ICoreWebView2WebResourceResponse) Release() uint32 { return comRelease(unsafe.Pointer(r)) }

func (h *ICoreWebView2HttpRequestHeaders) Release() uint32 { return comRelease(unsafe.Pointer(h)) }

func (h *ICoreWebView2HttpRequestHeaders) ToMap() map[string]string {
	var iter *ICoreWebView2HttpHeadersCollectionIterator
	r1, _, _ := comSyscall(h.Vtbl.GetIterator, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&iter)))
	if !SucceededHRESULT(r1) || iter == nil {
		return nil
	}
	defer iter.Release()

	out := make(map[string]string)
	for {
		var hasCurrent int32
		r1, _, _ = comSyscall(iter.Vtbl.GetHasCurrentHeader, uintptr(unsafe.Pointer(iter)), uintptr(unsafe.Pointer(&hasCurrent)))
		if !SucceededHRESULT(r1) || hasCurrent == 0 {
			break
		}
		var namePtr, valPtr *uint16
		r1, _, _ = comSyscall(
			iter.Vtbl.GetCurrentHeader,
			uintptr(unsafe.Pointer(iter)),
			uintptr(unsafe.Pointer(&namePtr)),
			uintptr(unsafe.Pointer(&valPtr)),
		)
		if SucceededHRESULT(r1) {
			name := takeCOMString(namePtr)
			val := takeCOMString(valPtr)
			if name != "" {
				out[name] = val
			}
		}
		var hasNext int32
		r1, _, _ = comSyscall(iter.Vtbl.MoveNext, uintptr(unsafe.Pointer(iter)), uintptr(unsafe.Pointer(&hasNext)))
		if !SucceededHRESULT(r1) || hasNext == 0 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (it *ICoreWebView2HttpHeadersCollectionIterator) Release() uint32 {
	return comRelease(unsafe.Pointer(it))
}

func (a *ICoreWebView2NavigationCompletedEventArgs) GetIsSuccess() bool {
	if a == nil {
		return false
	}
	var ok int32
	r1, _, _ := comSyscall(a.Vtbl.GetIsSuccess, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&ok)))
	return SucceededHRESULT(r1) && ok != 0
}

func (a *ICoreWebView2NavigationCompletedEventArgs) GetWebErrorStatus() uint32 {
	if a == nil {
		return 0
	}
	var status uint32
	r1, _, _ := comSyscall(a.Vtbl.GetWebErrorStatus, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&status)))
	if !SucceededHRESULT(r1) {
		return 0
	}
	return status
}

func (a *ICoreWebView2NavigationCompletedEventArgs) GetNavigationId() uint64 {
	if a == nil {
		return 0
	}
	var id uint64
	r1, _, _ := comSyscall(a.Vtbl.GetNavigationId, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&id)))
	if !SucceededHRESULT(r1) {
		return 0
	}
	return id
}

func (a *ICoreWebView2NavigationStartingEventArgs) GetNavigationId() uint64 {
	if a == nil {
		return 0
	}
	var id uint64
	r1, _, _ := comSyscall(a.Vtbl.GetNavigationId, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&id)))
	if !SucceededHRESULT(r1) {
		return 0
	}
	return id
}

func (a *ICoreWebView2ContentLoadingEventArgs) GetNavigationId() uint64 {
	if a == nil {
		return 0
	}
	var id uint64
	r1, _, _ := comSyscall(a.Vtbl.GetNavigationId, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&id)))
	if !SucceededHRESULT(r1) {
		return 0
	}
	return id
}

func (a *ICoreWebView2NavigationStartingEventArgs) GetUri() string {
	if a == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := comSyscall(a.Vtbl.GetUri, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return takeCOMString(raw)
}

func (a *ICoreWebView2NavigationStartingEventArgs) GetIsRedirected() bool {
	if a == nil {
		return false
	}
	var ok int32
	r1, _, _ := comSyscall(a.Vtbl.GetIsRedirected, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&ok)))
	return SucceededHRESULT(r1) && ok != 0
}

func (a *ICoreWebView2NavigationStartingEventArgs) PutCancel(cancel bool) {
	if a == nil {
		return
	}
	var v uintptr
	if cancel {
		v = 1
	}
	_, _, _ = comSyscall(a.Vtbl.PutCancel, uintptr(unsafe.Pointer(a)), v)
}

func (a *ICoreWebView2NewWindowRequestedEventArgs) GetUri() string {
	if a == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := comSyscall(a.Vtbl.GetUri, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return takeCOMString(raw)
}

func (a *ICoreWebView2NewWindowRequestedEventArgs) PutHandled(handled bool) {
	if a == nil {
		return
	}
	var v uintptr
	if handled {
		v = 1
	}
	_, _, _ = comSyscall(a.Vtbl.PutHandled, uintptr(unsafe.Pointer(a)), v)
}

func (a *ICoreWebView2DownloadStartingEventArgs) GetDownloadOperation() (*ICoreWebView2DownloadOperation, error) {
	if a == nil {
		return nil, fmt.Errorf("nil DownloadStartingEventArgs")
	}
	var op *ICoreWebView2DownloadOperation
	r1, _, _ := comSyscall(a.Vtbl.GetDownloadOperation, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&op)))
	if !SucceededHRESULT(r1) || op == nil {
		return nil, fmt.Errorf("GetDownloadOperation failed: HRESULT 0x%08x", uint32(r1))
	}
	return op, nil
}

func (a *ICoreWebView2DownloadStartingEventArgs) PutCancel(cancel bool) {
	if a == nil {
		return
	}
	var v uintptr
	if cancel {
		v = 1
	}
	_, _, _ = comSyscall(a.Vtbl.PutCancel, uintptr(unsafe.Pointer(a)), v)
}

func (a *ICoreWebView2DownloadStartingEventArgs) GetResultFilePath() string {
	if a == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := comSyscall(a.Vtbl.GetResultFilePath, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return takeCOMString(raw)
}

func (a *ICoreWebView2DownloadStartingEventArgs) PutResultFilePath(path string) error {
	if a == nil {
		return fmt.Errorf("nil DownloadStartingEventArgs")
	}
	pPtr := utf16Ptr(path)
	r1, _, _ := comSyscall(a.Vtbl.PutResultFilePath, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(pPtr)))
	runtime.KeepAlive(pPtr)
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("PutResultFilePath failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (a *ICoreWebView2DownloadStartingEventArgs) PutHandled(handled bool) {
	if a == nil {
		return
	}
	var v uintptr
	if handled {
		v = 1
	}
	_, _, _ = comSyscall(a.Vtbl.PutHandled, uintptr(unsafe.Pointer(a)), v)
}

func (d *ICoreWebView2DownloadOperation) AddRef() uint32  { return comAddRef(unsafe.Pointer(d)) }
func (d *ICoreWebView2DownloadOperation) Release() uint32 { return comRelease(unsafe.Pointer(d)) }

func (d *ICoreWebView2DownloadOperation) AddStateChanged(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := comSyscall(
		d.Vtbl.AddStateChanged,
		uintptr(unsafe.Pointer(d)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddStateChanged failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (d *ICoreWebView2DownloadOperation) RemoveStateChanged(token EventRegistrationToken) {
	_, _, _ = comSyscall(d.Vtbl.RemoveStateChanged, uintptr(unsafe.Pointer(d)), uintptr(token.Value))
}

func (d *ICoreWebView2DownloadOperation) GetUri() string {
	if d == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := comSyscall(d.Vtbl.GetUri, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return takeCOMString(raw)
}

func (d *ICoreWebView2DownloadOperation) GetResultFilePath() string {
	if d == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := comSyscall(d.Vtbl.GetResultFilePath, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return takeCOMString(raw)
}

func (d *ICoreWebView2DownloadOperation) GetState() uint32 {
	if d == nil {
		return COREWEBVIEW2_DOWNLOAD_STATE_INTERRUPTED
	}
	var state uint32
	r1, _, _ := comSyscall(d.Vtbl.GetState, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&state)))
	if !SucceededHRESULT(r1) {
		return COREWEBVIEW2_DOWNLOAD_STATE_INTERRUPTED
	}
	return state
}

func (d *ICoreWebView2DownloadOperation) GetInterruptReason() uint32 {
	if d == nil {
		return 0
	}
	var reason uint32
	r1, _, _ := comSyscall(d.Vtbl.GetInterruptReason, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&reason)))
	if !SucceededHRESULT(r1) {
		return 0
	}
	return reason
}

func (d *ICoreWebView2Deferral) Release() uint32 { return comRelease(unsafe.Pointer(d)) }

func (d *ICoreWebView2Deferral) Complete() error {
	r1, _, _ := comSyscall(d.Vtbl.Complete, uintptr(unsafe.Pointer(d)))
	if !SucceededHRESULT(r1) {
		return fmt.Errorf("ICoreWebView2Deferral.Complete failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (s *IStream) Release() uint32 { return comRelease(unsafe.Pointer(s)) }

// ErrStreamTooLarge is returned by IStream.ReadAll when the stream holds more than maxBytes.
var ErrStreamTooLarge = errors.New("stream exceeds the maximum readable size")

// DefaultMaxRequestBodyBytes caps custom-scheme request bodies read into memory.
const DefaultMaxRequestBodyBytes = 64 * 1024 * 1024

// ReadAll reads the stream to its end. It fails instead of truncating when the stream
// is larger than maxBytes, and reports read errors instead of returning a short body.
func (s *IStream) ReadAll(maxBytes int) ([]byte, error) {
	if s == nil {
		return nil, nil
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxRequestBodyBytes
	}
	var out []byte
	buf := make([]byte, 16*1024)
	for {
		var readCount uint32
		r1, _, _ := comSyscall(
			s.Vtbl.Read,
			uintptr(unsafe.Pointer(s)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			uintptr(unsafe.Pointer(&readCount)),
		)
		if !SucceededHRESULT(r1) {
			return nil, fmt.Errorf("IStream.Read failed after %d bytes: HRESULT 0x%08x", len(out), uint32(r1))
		}
		if readCount > 0 {
			if len(out)+int(readCount) > maxBytes {
				return nil, fmt.Errorf("%w (%d bytes)", ErrStreamTooLarge, maxBytes)
			}
			out = append(out, buf[:readCount]...)
		}
		if readCount == 0 || r1 == HRESULT_S_FALSE {
			return out, nil
		}
	}
}

// --- Unmanaged COM Callback & Environment Options Objects ---
//
// Each Go-backed COM object is allocated in unmanaged memory via CoTaskMemAlloc
// containing only C-layout pointers (vtable pointer + numeric handle ID), so Go's
// garbage collector never moves or scans the COM pointers held by WebView2.

type unmanagedCOMStub struct {
	vtbl uintptr
	id   uintptr
}

type unmanagedDualCOMStub struct {
	vtblPrimary   uintptr // ICoreWebView2EnvironmentOptions
	vtblSecondary uintptr // ICoreWebView2EnvironmentOptions4
	id            uintptr
}

type comHandlerEntry struct {
	iid      GUID
	refCount atomic.Int32
	stubPtr  unsafe.Pointer
	invoke   func(arg1, arg2 uintptr) uintptr
}

type customSchemeEntry struct {
	refCount           atomic.Int32
	stubPtr            unsafe.Pointer
	schemeName         string
	treatAsSecure      bool
	hasAuthority       bool
	allowedOrigins     []string
	schemeNameCalls    atomic.Int32
	hasAuthorityCalls  atomic.Int32
	treatAsSecureCalls atomic.Int32
	allowedOriginCalls atomic.Int32
}

type envOptionsEntry struct {
	refCount            atomic.Int32
	stubPtr             unsafe.Pointer
	additionalArgs      string
	language            string
	targetVersion       string
	allowSSO            bool
	schemeRegistrations []uintptr // unmanaged customSchemeEntry pointers (owned)
	customSchemeQueries atomic.Int32
}

var (
	comObjMu      sync.RWMutex
	comNextID     atomic.Uintptr
	comHandlers   = make(map[uintptr]*comHandlerEntry)
	comSchemes    = make(map[uintptr]*customSchemeEntry)
	comEnvOptions = make(map[uintptr]*envOptionsEntry)

	comVtablesOnce     sync.Once
	comHandlerVtblAddr uintptr
	comSchemeVtblAddr  uintptr
	comEnvOptVtblAddr  uintptr
	comEnvOpt4VtblAddr uintptr
)

func initCOMVtables() {
	comVtablesOnce.Do(func() {
		// 1. Generic 4-slot WebView2 event/completion handler vtable
		hVtbl := (*COMHandlerVtbl)(coTaskMemAlloc(unsafe.Sizeof(COMHandlerVtbl{})))
		hVtbl.QueryInterface = syscall.NewCallback(comHandlerQueryInterface)
		hVtbl.AddRef = syscall.NewCallback(comHandlerAddRef)
		hVtbl.Release = syscall.NewCallback(comHandlerRelease)
		hVtbl.Invoke = syscall.NewCallback(comHandlerInvoke)
		comHandlerVtblAddr = uintptr(unsafe.Pointer(hVtbl))

		// 2. ICoreWebView2CustomSchemeRegistration vtable
		sVtbl := (*ICoreWebView2CustomSchemeRegistrationVtbl)(coTaskMemAlloc(unsafe.Sizeof(ICoreWebView2CustomSchemeRegistrationVtbl{})))
		sVtbl.QueryInterface = syscall.NewCallback(comSchemeQueryInterface)
		sVtbl.AddRef = syscall.NewCallback(comSchemeAddRef)
		sVtbl.Release = syscall.NewCallback(comSchemeRelease)
		sVtbl.GetSchemeName = syscall.NewCallback(comSchemeGetSchemeName)
		sVtbl.GetTreatAsSecure = syscall.NewCallback(comSchemeGetTreatAsSecure)
		sVtbl.PutTreatAsSecure = syscall.NewCallback(comSchemePutTreatAsSecure)
		sVtbl.GetAllowedOrigins = syscall.NewCallback(comSchemeGetAllowedOrigins)
		sVtbl.SetAllowedOrigins = syscall.NewCallback(comSchemeSetAllowedOrigins)
		sVtbl.GetHasAuthorityComponent = syscall.NewCallback(comSchemeGetHasAuthorityComponent)
		sVtbl.PutHasAuthorityComponent = syscall.NewCallback(comSchemePutHasAuthorityComponent)
		comSchemeVtblAddr = uintptr(unsafe.Pointer(sVtbl))

		// 3. ICoreWebView2EnvironmentOptions primary vtable
		eVtbl := (*ICoreWebView2EnvironmentOptionsVtbl)(coTaskMemAlloc(unsafe.Sizeof(ICoreWebView2EnvironmentOptionsVtbl{})))
		eVtbl.QueryInterface = syscall.NewCallback(comEnvOptQueryInterface)
		eVtbl.AddRef = syscall.NewCallback(comEnvOptAddRef)
		eVtbl.Release = syscall.NewCallback(comEnvOptRelease)
		eVtbl.GetAdditionalBrowserArguments = syscall.NewCallback(comEnvOptGetAdditionalArgs)
		eVtbl.PutAdditionalBrowserArguments = syscall.NewCallback(comEnvOptPutAdditionalArgs)
		eVtbl.GetLanguage = syscall.NewCallback(comEnvOptGetLanguage)
		eVtbl.PutLanguage = syscall.NewCallback(comEnvOptPutLanguage)
		eVtbl.GetTargetCompatibleBrowserVersion = syscall.NewCallback(comEnvOptGetTargetVersion)
		eVtbl.PutTargetCompatibleBrowserVersion = syscall.NewCallback(comEnvOptPutTargetVersion)
		eVtbl.GetAllowSingleSignOnUsingOSPrimaryAccount = syscall.NewCallback(comEnvOptGetAllowSSO)
		eVtbl.PutAllowSingleSignOnUsingOSPrimaryAccount = syscall.NewCallback(comEnvOptPutAllowSSO)
		comEnvOptVtblAddr = uintptr(unsafe.Pointer(eVtbl))

		// 4. ICoreWebView2EnvironmentOptions4 secondary vtable
		e4Vtbl := (*ICoreWebView2EnvironmentOptions4Vtbl)(coTaskMemAlloc(unsafe.Sizeof(ICoreWebView2EnvironmentOptions4Vtbl{})))
		e4Vtbl.QueryInterface = syscall.NewCallback(comEnvOpt4QueryInterface)
		e4Vtbl.AddRef = syscall.NewCallback(comEnvOpt4AddRef)
		e4Vtbl.Release = syscall.NewCallback(comEnvOpt4Release)
		e4Vtbl.GetCustomSchemeRegistrations = syscall.NewCallback(comEnvOpt4GetCustomSchemes)
		e4Vtbl.SetCustomSchemeRegistrations = syscall.NewCallback(comEnvOpt4SetCustomSchemes)
		comEnvOpt4VtblAddr = uintptr(unsafe.Pointer(e4Vtbl))
	})
}

func newCOMHandler(iid GUID, invoke func(arg1, arg2 uintptr) uintptr) uintptr {
	initCOMVtables()
	id := comNextID.Add(1)
	raw := coTaskMemAlloc(unsafe.Sizeof(unmanagedCOMStub{}))
	stub := (*unmanagedCOMStub)(raw)
	stub.vtbl = comHandlerVtblAddr
	stub.id = id

	entry := &comHandlerEntry{
		iid:     iid,
		stubPtr: raw,
		invoke:  invoke,
	}
	entry.refCount.Store(1)

	comObjMu.Lock()
	comHandlers[id] = entry
	comObjMu.Unlock()
	return uintptr(raw)
}

func lookupCOMHandler(this uintptr) *comHandlerEntry {
	if this == 0 {
		return nil
	}
	stub := (*unmanagedCOMStub)(ptrFromUintptr(this))
	comObjMu.RLock()
	entry := comHandlers[stub.id]
	comObjMu.RUnlock()
	return entry
}

func comHandlerQueryInterface(this, riid, ppvObject uintptr) uintptr {
	if ppvObject == 0 {
		return HRESULT_E_POINTER
	}
	ppv := (*uintptr)(ptrFromUintptr(ppvObject))
	*ppv = 0
	entry := lookupCOMHandler(this)
	if entry == nil || riid == 0 {
		return HRESULT_E_NOINTERFACE
	}
	iid := *(*GUID)(ptrFromUintptr(riid))
	if iid.Equal(IIDUnknown) || iid.Equal(entry.iid) {
		*ppv = this
		entry.refCount.Add(1)
		return HRESULT_S_OK
	}
	return HRESULT_E_NOINTERFACE
}

func comHandlerAddRef(this uintptr) uintptr {
	entry := lookupCOMHandler(this)
	if entry == nil {
		return 0
	}
	return uintptr(entry.refCount.Add(1))
}

func comHandlerRelease(this uintptr) uintptr {
	if this == 0 {
		return 0
	}
	stub := (*unmanagedCOMStub)(ptrFromUintptr(this))
	id := stub.id
	comObjMu.RLock()
	entry := comHandlers[id]
	comObjMu.RUnlock()
	if entry == nil {
		return 0
	}
	rem := entry.refCount.Add(-1)
	if rem <= 0 {
		comObjMu.Lock()
		delete(comHandlers, id)
		comObjMu.Unlock()
		coTaskMemFree(entry.stubPtr)
		return 0
	}
	return uintptr(rem)
}

func comHandlerInvoke(this, arg1, arg2 uintptr) uintptr {
	entry := lookupCOMHandler(this)
	if entry == nil || entry.invoke == nil {
		return HRESULT_S_OK
	}
	return entry.invoke(arg1, arg2)
}

func newEnvCompletedHandler(fn func(hr uintptr, env *ICoreWebView2Environment)) uintptr {
	return newCOMHandler(IIDCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler, func(arg1, arg2 uintptr) uintptr {
		var env *ICoreWebView2Environment
		if arg2 != 0 {
			env = (*ICoreWebView2Environment)(ptrFromUintptr(arg2))
		}
		fn(arg1, env)
		return HRESULT_S_OK
	})
}

func newControllerCompletedHandler(fn func(hr uintptr, ctrl *ICoreWebView2Controller)) uintptr {
	return newCOMHandler(IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler, func(arg1, arg2 uintptr) uintptr {
		var ctrl *ICoreWebView2Controller
		if arg2 != 0 {
			ctrl = (*ICoreWebView2Controller)(ptrFromUintptr(arg2))
		}
		fn(arg1, ctrl)
		return HRESULT_S_OK
	})
}

func newWebMessageReceivedHandler(fn func(sender *ICoreWebView2, args *ICoreWebView2WebMessageReceivedEventArgs)) uintptr {
	return newCOMHandler(IIDCoreWebView2WebMessageReceivedEventHandler, func(arg1, arg2 uintptr) uintptr {
		var sender *ICoreWebView2
		var args *ICoreWebView2WebMessageReceivedEventArgs
		if arg1 != 0 {
			sender = (*ICoreWebView2)(ptrFromUintptr(arg1))
		}
		if arg2 != 0 {
			args = (*ICoreWebView2WebMessageReceivedEventArgs)(ptrFromUintptr(arg2))
		}
		fn(sender, args)
		return HRESULT_S_OK
	})
}

func newWebResourceRequestedHandler(fn func(sender *ICoreWebView2, args *ICoreWebView2WebResourceRequestedEventArgs)) uintptr {
	return newCOMHandler(IIDCoreWebView2WebResourceRequestedEventHandler, func(arg1, arg2 uintptr) uintptr {
		var sender *ICoreWebView2
		var args *ICoreWebView2WebResourceRequestedEventArgs
		if arg1 != 0 {
			sender = (*ICoreWebView2)(ptrFromUintptr(arg1))
		}
		if arg2 != 0 {
			args = (*ICoreWebView2WebResourceRequestedEventArgs)(ptrFromUintptr(arg2))
		}
		fn(sender, args)
		return HRESULT_S_OK
	})
}

func newNavigationCompletedHandler(fn func(sender *ICoreWebView2, args *ICoreWebView2NavigationCompletedEventArgs)) uintptr {
	return newCOMHandler(IIDCoreWebView2NavigationCompletedEventHandler, func(arg1, arg2 uintptr) uintptr {
		var sender *ICoreWebView2
		var args *ICoreWebView2NavigationCompletedEventArgs
		if arg1 != 0 {
			sender = (*ICoreWebView2)(ptrFromUintptr(arg1))
		}
		if arg2 != 0 {
			args = (*ICoreWebView2NavigationCompletedEventArgs)(ptrFromUintptr(arg2))
		}
		fn(sender, args)
		return HRESULT_S_OK
	})
}

func newProcessFailedHandler(fn func(sender *ICoreWebView2)) uintptr {
	return newCOMHandler(IIDCoreWebView2ProcessFailedEventHandler, func(arg1, _ uintptr) uintptr {
		var sender *ICoreWebView2
		if arg1 != 0 {
			sender = (*ICoreWebView2)(ptrFromUintptr(arg1))
		}
		fn(sender)
		return HRESULT_S_OK
	})
}

// --- ICoreWebView2CustomSchemeRegistration COM Implementation ---

func newCustomSchemeRegistrationCOM(scheme string, allSchemes ...string) uintptr {
	initCOMVtables()
	id := comNextID.Add(1)
	raw := coTaskMemAlloc(unsafe.Sizeof(unmanagedCOMStub{}))
	stub := (*unmanagedCOMStub)(raw)
	stub.vtbl = comSchemeVtblAddr
	stub.id = id

	entry := &customSchemeEntry{
		stubPtr:        raw,
		schemeName:     scheme,
		treatAsSecure:  true,
		hasAuthority:   true,
		allowedOrigins: DefaultAllowedOriginsForScheme(scheme, allSchemes...),
	}
	entry.refCount.Store(1)

	comObjMu.Lock()
	comSchemes[id] = entry
	comObjMu.Unlock()
	return uintptr(raw)
}

func lookupCustomScheme(this uintptr) *customSchemeEntry {
	if this == 0 {
		return nil
	}
	stub := (*unmanagedCOMStub)(ptrFromUintptr(this))
	comObjMu.RLock()
	entry := comSchemes[stub.id]
	comObjMu.RUnlock()
	return entry
}

func comSchemeQueryInterface(this, riid, ppvObject uintptr) uintptr {
	if ppvObject == 0 {
		return HRESULT_E_POINTER
	}
	ppv := (*uintptr)(ptrFromUintptr(ppvObject))
	*ppv = 0
	entry := lookupCustomScheme(this)
	if entry == nil || riid == 0 {
		return HRESULT_E_NOINTERFACE
	}
	iid := *(*GUID)(ptrFromUintptr(riid))
	if iid.Equal(IIDUnknown) || iid.Equal(IIDCoreWebView2CustomSchemeRegistration) {
		*ppv = this
		entry.refCount.Add(1)
		return HRESULT_S_OK
	}
	return HRESULT_E_NOINTERFACE
}

func comSchemeAddRef(this uintptr) uintptr {
	entry := lookupCustomScheme(this)
	if entry == nil {
		return 0
	}
	return uintptr(entry.refCount.Add(1))
}

func comSchemeRelease(this uintptr) uintptr {
	if this == 0 {
		return 0
	}
	stub := (*unmanagedCOMStub)(ptrFromUintptr(this))
	id := stub.id
	comObjMu.RLock()
	entry := comSchemes[id]
	comObjMu.RUnlock()
	if entry == nil {
		return 0
	}
	rem := entry.refCount.Add(-1)
	if rem <= 0 {
		comObjMu.Lock()
		delete(comSchemes, id)
		comObjMu.Unlock()
		coTaskMemFree(entry.stubPtr)
		return 0
	}
	return uintptr(rem)
}

func comSchemeGetSchemeName(this, outName uintptr) uintptr {
	if outName == 0 {
		return HRESULT_E_POINTER
	}
	entry := lookupCustomScheme(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	entry.schemeNameCalls.Add(1)
	*(**uint16)(ptrFromUintptr(outName)) = coTaskMemAllocUTF16(entry.schemeName)
	return HRESULT_S_OK
}

func comSchemeGetTreatAsSecure(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return HRESULT_E_POINTER
	}
	entry := lookupCustomScheme(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	entry.treatAsSecureCalls.Add(1)
	var v int32
	if entry.treatAsSecure {
		v = 1
	}
	*(*int32)(ptrFromUintptr(outVal)) = v
	return HRESULT_S_OK
}

func comSchemePutTreatAsSecure(this, val uintptr) uintptr {
	entry := lookupCustomScheme(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	entry.treatAsSecure = val != 0
	return HRESULT_S_OK
}

func comSchemeGetAllowedOrigins(this, outCount, outOrigins uintptr) uintptr {
	if outCount == 0 || outOrigins == 0 {
		return HRESULT_E_POINTER
	}
	entry := lookupCustomScheme(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	entry.allowedOriginCalls.Add(1)
	n := len(entry.allowedOrigins)
	*(*uint32)(ptrFromUintptr(outCount)) = uint32(n)
	if n == 0 {
		*(*uintptr)(ptrFromUintptr(outOrigins)) = 0
		return HRESULT_S_OK
	}
	arrRaw := coTaskMemAlloc(uintptr(n) * unsafe.Sizeof(uintptr(0)))
	arr := unsafe.Slice((**uint16)(arrRaw), n)
	for i, origin := range entry.allowedOrigins {
		arr[i] = coTaskMemAllocUTF16(origin)
	}
	*(*uintptr)(ptrFromUintptr(outOrigins)) = uintptr(arrRaw)
	return HRESULT_S_OK
}

func comSchemeSetAllowedOrigins(this, count, origins uintptr) uintptr {
	entry := lookupCustomScheme(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	n := int(uint32(count))
	if n == 0 || origins == 0 {
		entry.allowedOrigins = nil
		return HRESULT_S_OK
	}
	src := unsafe.Slice((**uint16)(ptrFromUintptr(origins)), n)
	out := make([]string, 0, n)
	for _, p := range src {
		if s := utf16PtrToString(p); s != "" {
			out = append(out, s)
		}
	}
	entry.allowedOrigins = out
	return HRESULT_S_OK
}

func comSchemeGetHasAuthorityComponent(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return HRESULT_E_POINTER
	}
	entry := lookupCustomScheme(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	entry.hasAuthorityCalls.Add(1)
	var v int32
	if entry.hasAuthority {
		v = 1
	}
	*(*int32)(ptrFromUintptr(outVal)) = v
	return HRESULT_S_OK
}

func comSchemePutHasAuthorityComponent(this, val uintptr) uintptr {
	entry := lookupCustomScheme(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	entry.hasAuthority = val != 0
	return HRESULT_S_OK
}

// --- ICoreWebView2EnvironmentOptions + ICoreWebView2EnvironmentOptions4 Dual COM Object ---

func newEnvOptionsCOM(schemes []string, additionalArgs, targetVersion string) uintptr {
	initCOMVtables()
	id := comNextID.Add(1)
	raw := coTaskMemAlloc(unsafe.Sizeof(unmanagedDualCOMStub{}))
	stub := (*unmanagedDualCOMStub)(raw)
	stub.vtblPrimary = comEnvOptVtblAddr
	stub.vtblSecondary = comEnvOpt4VtblAddr
	stub.id = id

	seen := make(map[string]struct{})
	normalized := make([]string, 0, len(schemes)+1)
	extras := make([]string, 0, len(schemes))
	addName := func(s string, isPrimary bool) {
		lower := strings.ToLower(strings.TrimSpace(s))
		if lower == "" {
			return
		}
		if _, dup := seen[lower]; dup {
			return
		}
		seen[lower] = struct{}{}
		if isPrimary {
			normalized = append(normalized, lower)
		} else {
			extras = append(extras, lower)
		}
	}
	addName("gouri", true)
	for _, s := range schemes {
		addName(s, false)
	}
	sort.Strings(extras)
	normalized = append(normalized, extras...)

	regs := make([]uintptr, 0, len(normalized))
	for _, s := range normalized {
		regs = append(regs, newCustomSchemeRegistrationCOM(s, normalized...))
	}

	resolvedTargetVersion := strings.TrimSpace(targetVersion)
	if !isFourPartVersion(resolvedTargetVersion) {
		resolvedTargetVersion = DefaultTargetCompatibleBrowserVersion
	}

	entry := &envOptionsEntry{
		stubPtr:             raw,
		additionalArgs:      additionalArgs,
		targetVersion:       resolvedTargetVersion,
		schemeRegistrations: regs,
	}
	entry.refCount.Store(1)

	comObjMu.Lock()
	comEnvOptions[id] = entry
	comObjMu.Unlock()
	return uintptr(raw)
}

func lookupEnvOptionsPrimary(this uintptr) *envOptionsEntry {
	if this == 0 {
		return nil
	}
	stub := (*unmanagedDualCOMStub)(ptrFromUintptr(this))
	comObjMu.RLock()
	entry := comEnvOptions[stub.id]
	comObjMu.RUnlock()
	return entry
}

func primaryAddrFromSecondary(thisSecondary uintptr) uintptr {
	return thisSecondary - unsafe.Offsetof(unmanagedDualCOMStub{}.vtblSecondary)
}

func secondaryAddrFromPrimary(thisPrimary uintptr) uintptr {
	return thisPrimary + unsafe.Offsetof(unmanagedDualCOMStub{}.vtblSecondary)
}

func comEnvOptQueryInterface(this, riid, ppvObject uintptr) uintptr {
	if ppvObject == 0 {
		return HRESULT_E_POINTER
	}
	ppv := (*uintptr)(ptrFromUintptr(ppvObject))
	*ppv = 0
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil || riid == 0 {
		return HRESULT_E_NOINTERFACE
	}
	iid := *(*GUID)(ptrFromUintptr(riid))
	switch {
	case iid.Equal(IIDUnknown), iid.Equal(IIDCoreWebView2EnvironmentOptions):
		*ppv = this
		entry.refCount.Add(1)
		return HRESULT_S_OK
	case iid.Equal(IIDCoreWebView2EnvironmentOptions4):
		*ppv = secondaryAddrFromPrimary(this)
		entry.refCount.Add(1)
		return HRESULT_S_OK
	default:
		return HRESULT_E_NOINTERFACE
	}
}

func comEnvOptAddRef(this uintptr) uintptr {
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil {
		return 0
	}
	return uintptr(entry.refCount.Add(1))
}

func comEnvOptRelease(this uintptr) uintptr {
	if this == 0 {
		return 0
	}
	stub := (*unmanagedDualCOMStub)(ptrFromUintptr(this))
	id := stub.id
	comObjMu.RLock()
	entry := comEnvOptions[id]
	comObjMu.RUnlock()
	if entry == nil {
		return 0
	}
	rem := entry.refCount.Add(-1)
	if rem <= 0 {
		comObjMu.Lock()
		delete(comEnvOptions, id)
		comObjMu.Unlock()
		for _, regPtr := range entry.schemeRegistrations {
			comRelease(ptrFromUintptr(regPtr))
		}
		coTaskMemFree(entry.stubPtr)
		return 0
	}
	return uintptr(rem)
}

func comEnvOpt4QueryInterface(thisSecondary, riid, ppvObject uintptr) uintptr {
	return comEnvOptQueryInterface(primaryAddrFromSecondary(thisSecondary), riid, ppvObject)
}

func comEnvOpt4AddRef(thisSecondary uintptr) uintptr {
	return comEnvOptAddRef(primaryAddrFromSecondary(thisSecondary))
}

func comEnvOpt4Release(thisSecondary uintptr) uintptr {
	return comEnvOptRelease(primaryAddrFromSecondary(thisSecondary))
}

func comEnvOptGetAdditionalArgs(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return HRESULT_E_POINTER
	}
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	if entry.additionalArgs == "" {
		*(**uint16)(ptrFromUintptr(outVal)) = nil
		return HRESULT_S_OK
	}
	*(**uint16)(ptrFromUintptr(outVal)) = coTaskMemAllocUTF16(entry.additionalArgs)
	return HRESULT_S_OK
}

func comEnvOptPutAdditionalArgs(this, val uintptr) uintptr {
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	if val != 0 {
		entry.additionalArgs = utf16PtrToString((*uint16)(ptrFromUintptr(val)))
	} else {
		entry.additionalArgs = ""
	}
	return HRESULT_S_OK
}

func comEnvOptGetLanguage(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return HRESULT_E_POINTER
	}
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	if entry.language == "" {
		*(**uint16)(ptrFromUintptr(outVal)) = nil
		return HRESULT_S_OK
	}
	*(**uint16)(ptrFromUintptr(outVal)) = coTaskMemAllocUTF16(entry.language)
	return HRESULT_S_OK
}

func comEnvOptPutLanguage(this, val uintptr) uintptr {
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	if val != 0 {
		entry.language = utf16PtrToString((*uint16)(ptrFromUintptr(val)))
	} else {
		entry.language = ""
	}
	return HRESULT_S_OK
}

func comEnvOptGetTargetVersion(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return HRESULT_E_POINTER
	}
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	ver := entry.targetVersion
	if !isFourPartVersion(ver) {
		ver = DefaultTargetCompatibleBrowserVersion
	}
	*(**uint16)(ptrFromUintptr(outVal)) = coTaskMemAllocUTF16(ver)
	return HRESULT_S_OK
}

func comEnvOptPutTargetVersion(this, val uintptr) uintptr {
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	if val != 0 {
		entry.targetVersion = utf16PtrToString((*uint16)(ptrFromUintptr(val)))
	} else {
		entry.targetVersion = ""
	}
	return HRESULT_S_OK
}

func comEnvOptGetAllowSSO(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return HRESULT_E_POINTER
	}
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	var v int32
	if entry.allowSSO {
		v = 1
	}
	*(*int32)(ptrFromUintptr(outVal)) = v
	return HRESULT_S_OK
}

func comEnvOptPutAllowSSO(this, val uintptr) uintptr {
	entry := lookupEnvOptionsPrimary(this)
	if entry == nil {
		return HRESULT_E_FAIL
	}
	entry.allowSSO = val != 0
	return HRESULT_S_OK
}

func comEnvOpt4GetCustomSchemes(thisSecondary, outCount, outRegs uintptr) uintptr {
	if outCount == 0 || outRegs == 0 {
		return HRESULT_E_POINTER
	}
	entry := lookupEnvOptionsPrimary(primaryAddrFromSecondary(thisSecondary))
	if entry == nil {
		return HRESULT_E_FAIL
	}
	entry.customSchemeQueries.Add(1)
	n := len(entry.schemeRegistrations)
	*(*uint32)(ptrFromUintptr(outCount)) = uint32(n)
	if n == 0 {
		*(*uintptr)(ptrFromUintptr(outRegs)) = 0
		return HRESULT_S_OK
	}
	arrRaw := coTaskMemAlloc(uintptr(n) * unsafe.Sizeof(uintptr(0)))
	arr := unsafe.Slice((*uintptr)(arrRaw), n)
	for i, regPtr := range entry.schemeRegistrations {
		comAddRef(ptrFromUintptr(regPtr))
		arr[i] = regPtr
	}
	*(*uintptr)(ptrFromUintptr(outRegs)) = uintptr(arrRaw)
	return HRESULT_S_OK
}

func comEnvOpt4SetCustomSchemes(thisSecondary, count, regs uintptr) uintptr {
	entry := lookupEnvOptionsPrimary(primaryAddrFromSecondary(thisSecondary))
	if entry == nil {
		return HRESULT_E_FAIL
	}
	for _, old := range entry.schemeRegistrations {
		comRelease(ptrFromUintptr(old))
	}
	entry.schemeRegistrations = nil

	n := int(uint32(count))
	if n == 0 || regs == 0 {
		return HRESULT_S_OK
	}
	src := unsafe.Slice((*uintptr)(ptrFromUintptr(regs)), n)
	entry.schemeRegistrations = make([]uintptr, 0, n)
	for _, p := range src {
		if p != 0 {
			comAddRef(ptrFromUintptr(p))
			entry.schemeRegistrations = append(entry.schemeRegistrations, p)
		}
	}
	return HRESULT_S_OK
}
