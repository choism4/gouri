//go:build windows

package webview2

import (
	"errors"
	"fmt"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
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

// WebView2Loader wraps WebView2Loader.dll or EmbeddedBrowserWebView.dll from the selected runtime.
type WebView2Loader struct {
	handle     syscall.Handle
	DLLPath    string
	createEnv  uintptr // CreateCoreWebView2EnvironmentWithOptions
	createInt  uintptr // CreateWebViewEnvironmentWithOptionsInternal (fallback)
	IsInternal bool
	kind       uintptr
}

var (
	loaderOnce sync.Once
	loaderInst *WebView2Loader
	loaderErr  error
)

func LoadWebView2Loader() (*WebView2Loader, error) {
	loaderOnce.Do(func() {
		loaderInst, loaderErr = discoverAndLoadWebView2()
	})
	return loaderInst, loaderErr
}

func discoverAndLoadWebView2() (*WebView2Loader, error) {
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
		h, err := syswin32.Win32LoadLibrary(cand)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", cand, err))
			continue
		}
		proc, err := syswin32.Win32GetProcAddress(h, "CreateCoreWebView2EnvironmentWithOptions")
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: missing CreateCoreWebView2EnvironmentWithOptions: %v", cand, err))
			continue
		}
		return &WebView2Loader{
			handle:    h,
			DLLPath:   cand,
			createEnv: proc,
		}, nil
	}

	// The direct loader has to select the same runtime for the probe and creation.
	folder := os.Getenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER")
	kind := WebView2RuntimeTypeInstalled
	if folder != "" {
		kind = WebView2RuntimeTypeEmbedded
	}
	for _, ebDLL := range discoverEmbeddedWebViewDLLs(folder) {
		h, err := syswin32.Win32LoadLibrary(ebDLL)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", ebDLL, err))
			continue
		}
		proc, err := syswin32.Win32GetProcAddress(h, "CreateWebViewEnvironmentWithOptionsInternal")
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: missing CreateWebViewEnvironmentWithOptionsInternal: %v", ebDLL, err))
			continue
		}
		return &WebView2Loader{
			handle:     h,
			DLLPath:    ebDLL,
			createInt:  proc,
			IsInternal: true,
			kind:       kind,
		}, nil
	}

	return nil, fmt.Errorf("windows: failed to load WebView2Loader.dll or Microsoft Edge WebView2 Runtime (set GOURI_WEBVIEW2_LOADER or place WebView2Loader.dll next to exe): %s", strings.Join(errs, "; "))
}

func discoverEmbeddedWebViewDLLs(folder string) []string {
	archSubdir := "x64"
	switch runtime.GOARCH {
	case "386":
		archSubdir = "x86"
	case "arm64":
		archSubdir = "arm64"
	}

	if folder != "" {
		return []string{filepath.Join(folder, "EBWebView", archSubdir, "EmbeddedBrowserWebView.dll")}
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
		{syswin32.HkeyLocalMachine, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{syswin32.HkeyLocalMachine, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{syswin32.HkeyCurrentUser, `Software\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
	}
	for _, rp := range regPaths {
		if ebDir, ok := syswin32.RegQueryStringValue(rp.root, rp.key, "ebwebview"); ok && ebDir != "" {
			addFile(filepath.Join(ebDir, "EBWebView", archSubdir, "EmbeddedBrowserWebView.dll"))
		}
		if loc, ok := syswin32.RegQueryStringValue(rp.root, rp.key, "location"); ok && loc != "" {
			if pv, okPV := syswin32.RegQueryStringValue(rp.root, rp.key, "pv"); okPV && pv != "" {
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

func (l *WebView2Loader) TargetCompatibleVersion() string {
	if l == nil {
		return DefaultTargetCompatibleBrowserVersion
	}
	if l.kind == WebView2RuntimeTypeEmbedded {
		return fileVersion(l.DLLPath)
	}
	if l.IsInternal {
		for dir := l.DLLPath; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			if version := filepath.Base(dir); IsFourPartVersion(version) {
				return version
			}
		}
		return ""
	}
	return ExtractWebView2RuntimeVersion(l.DLLPath)
}

// A fixed runtime can be unpacked into a folder with any name.
func fileVersion(path string) string {
	dll := syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "version.dll"))
	name := syswin32.UTF16Ptr(path)
	size, _, _ := dll.NewProc("GetFileVersionInfoSizeW").Call(uintptr(unsafe.Pointer(name)), 0)
	if size == 0 {
		return ""
	}
	buf := make([]byte, size)
	if ok, _, _ := dll.NewProc("GetFileVersionInfoW").Call(uintptr(unsafe.Pointer(name)), 0, size, uintptr(unsafe.Pointer(&buf[0]))); ok == 0 {
		return ""
	}
	var info *struct{ signature, version, ms, ls uint32 } // start of VS_FIXEDFILEINFO
	var n uint32
	root := syswin32.UTF16Ptr("\\")
	ok, _, _ := dll.NewProc("VerQueryValueW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&n)))
	if ok == 0 || info == nil || uintptr(n) < unsafe.Sizeof(*info) || info.signature != 0xfeef04bd {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.%d", info.ms>>16, info.ms&0xffff, info.ls>>16, info.ls&0xffff)
}

// FindProc returns another function of the DLL, which stays loaded.
func (l *WebView2Loader) FindProc(name string) (uintptr, error) {
	return syswin32.Win32GetProcAddress(l.handle, name)
}

// HRESULTError is a native call that failed, for callers that need the code.
type HRESULTError struct {
	Op   string
	Code uint32
}

func (e *HRESULTError) Error() string { return fmt.Sprintf("%s failed: HRESULT 0x%08x", e.Op, e.Code) }

func (l *WebView2Loader) CreateEnvironmentWithOptions(
	browserExecutableFolder string,
	userDataFolder string,
	envOptions uintptr,
	completedHandler uintptr,
) error {
	if l == nil {
		return errors.New("windows: WebView2 loader is nil")
	}
	if l.IsInternal {
		// CreateWebViewEnvironmentWithOptionsInternal(checkRunningInstance=1, runtimeType, userDataFolder, envOptions, handler)
		userDataPtr := syswin32.UTF16PtrOrNil(userDataFolder)
		r1, _, _ := syswin32.ComSyscall(
			l.createInt,
			WebView2InternalCheckRunningInstance,
			l.kind,
			uintptr(unsafe.Pointer(userDataPtr)),
			envOptions,
			completedHandler,
		)
		runtime.KeepAlive(userDataPtr)
		if !syswin32.SucceededHRESULT(r1) {
			return &HRESULTError{Op: "CreateWebViewEnvironmentWithOptionsInternal", Code: uint32(r1)}
		}
		return nil
	}

	browserPtr := syswin32.UTF16PtrOrNil(browserExecutableFolder)
	userDataPtr := syswin32.UTF16PtrOrNil(userDataFolder)
	r1, _, _ := syswin32.ComSyscall(
		l.createEnv,
		uintptr(unsafe.Pointer(browserPtr)),
		uintptr(unsafe.Pointer(userDataPtr)),
		envOptions,
		completedHandler,
	)
	runtime.KeepAlive(browserPtr)
	runtime.KeepAlive(userDataPtr)
	if !syswin32.SucceededHRESULT(r1) {
		return &HRESULTError{Op: "CreateCoreWebView2EnvironmentWithOptions", Code: uint32(r1)}
	}
	return nil
}

func (e *ICoreWebView2Environment) AddRef() uint32  { return syswin32.ComAddRef(unsafe.Pointer(e)) }
func (e *ICoreWebView2Environment) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(e)) }

func (e *ICoreWebView2Environment) QueryInterface3() (*ICoreWebView2Environment3, error) {
	if e == nil {
		return nil, errors.New("nil ICoreWebView2Environment")
	}
	var out *ICoreWebView2Environment3
	iid := IIDCoreWebView2Environment3
	r1, _, _ := syswin32.ComSyscall(
		e.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(e)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !syswin32.SucceededHRESULT(r1) || out == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2Environment3) failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (e3 *ICoreWebView2Environment3) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(e3)) }

func (e3 *ICoreWebView2Environment3) CreateCoreWebView2CompositionController(parentHWND uintptr, handler uintptr) error {
	r1, _, _ := syswin32.ComSyscall(
		e3.Vtbl.CreateCoreWebView2CompositionController,
		uintptr(unsafe.Pointer(e3)),
		parentHWND,
		handler,
	)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("CreateCoreWebView2CompositionController failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (e *ICoreWebView2Environment) CreateCoreWebView2Controller(parentHWND uintptr, handler uintptr) error {
	r1, _, _ := syswin32.ComSyscall(
		e.Vtbl.CreateCoreWebView2Controller,
		uintptr(unsafe.Pointer(e)),
		parentHWND,
		handler,
	)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("CreateCoreWebView2Controller failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (e *ICoreWebView2Environment) CreateWebResourceResponse(
	content *syswin32.IStream,
	statusCode int,
	reasonPhrase string,
	headers string,
) (*ICoreWebView2WebResourceResponse, error) {
	var resp *ICoreWebView2WebResourceResponse
	reasonPtr := syswin32.UTF16Ptr(reasonPhrase)
	headersPtr := syswin32.UTF16Ptr(headers)
	r1, _, _ := syswin32.ComSyscall(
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
	if !syswin32.SucceededHRESULT(r1) {
		return nil, fmt.Errorf("CreateWebResourceResponse failed: HRESULT 0x%08x", uint32(r1))
	}
	return resp, nil
}

func (c *ICoreWebView2Controller) AddRef() uint32  { return syswin32.ComAddRef(unsafe.Pointer(c)) }
func (c *ICoreWebView2Controller) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(c)) }

func (c *ICoreWebView2Controller) QueryInterface2() (*ICoreWebView2Controller2, error) {
	if c == nil {
		return nil, errors.New("nil ICoreWebView2Controller")
	}
	var out *ICoreWebView2Controller2
	iid := IIDCoreWebView2Controller2
	r1, _, _ := syswin32.ComSyscall(
		c.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !syswin32.SucceededHRESULT(r1) || out == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2Controller2) failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (c2 *ICoreWebView2Controller2) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(c2)) }

func (c2 *ICoreWebView2Controller2) GetDefaultBackgroundColor() (COREWEBVIEW2_COLOR, error) {
	var out COREWEBVIEW2_COLOR
	r1, _, _ := syswin32.ComSyscall(
		c2.Vtbl.GetDefaultBackgroundColor,
		uintptr(unsafe.Pointer(c2)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return out, fmt.Errorf("GetDefaultBackgroundColor failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (c2 *ICoreWebView2Controller2) PutDefaultBackgroundColor(color COREWEBVIEW2_COLOR) error {
	r1, _, _ := syswin32.ComSyscall(
		c2.Vtbl.PutDefaultBackgroundColor,
		uintptr(unsafe.Pointer(c2)),
		color.Pack(),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("PutDefaultBackgroundColor failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (cc *ICoreWebView2CompositionController) AddRef() uint32 {
	return syswin32.ComAddRef(unsafe.Pointer(cc))
}
func (cc *ICoreWebView2CompositionController) Release() uint32 {
	return syswin32.ComRelease(unsafe.Pointer(cc))
}

func (cc *ICoreWebView2CompositionController) QueryController() (*ICoreWebView2Controller, error) {
	if cc == nil {
		return nil, errors.New("nil ICoreWebView2CompositionController")
	}
	var out *ICoreWebView2Controller
	iid := IIDCoreWebView2Controller
	r1, _, _ := syswin32.ComSyscall(
		cc.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(cc)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !syswin32.SucceededHRESULT(r1) || out == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2Controller) failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (cc *ICoreWebView2CompositionController) PutRootVisualTarget(visual uintptr) error {
	r1, _, _ := syswin32.ComSyscall(
		cc.Vtbl.PutRootVisualTarget,
		uintptr(unsafe.Pointer(cc)),
		visual,
	)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("PutRootVisualTarget failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (cc *ICoreWebView2CompositionController) SendMouseInput(eventKind, virtualKeys, mouseData uint32, point syswin32.POINT) error {
	if cc == nil {
		return errors.New("nil ICoreWebView2CompositionController")
	}
	var r1 uintptr
	if unsafe.Sizeof(uintptr(0)) == 4 {
		// 32-bit x86 stdcall pushes 8-byte POINT as two 32-bit words (X, Y).
		r1, _, _ = syswin32.ComSyscall(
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
		r1, _, _ = syswin32.ComSyscall(
			cc.Vtbl.SendMouseInput,
			uintptr(unsafe.Pointer(cc)),
			uintptr(eventKind),
			uintptr(virtualKeys),
			uintptr(mouseData),
			uintptr(point.Pack64()),
		)
	}
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("SendMouseInput failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (cc *ICoreWebView2CompositionController) SendPointerInput(eventKind uint32, pointerInfo uintptr) error {
	if cc == nil {
		return errors.New("nil ICoreWebView2CompositionController")
	}
	r1, _, _ := syswin32.ComSyscall(
		cc.Vtbl.SendPointerInput,
		uintptr(unsafe.Pointer(cc)),
		uintptr(eventKind),
		pointerInfo,
	)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("SendPointerInput failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (cc *ICoreWebView2CompositionController) GetCursor() (uintptr, error) {
	if cc == nil {
		return 0, errors.New("nil ICoreWebView2CompositionController")
	}
	var hCursor uintptr
	r1, _, _ := syswin32.ComSyscall(
		cc.Vtbl.GetCursor,
		uintptr(unsafe.Pointer(cc)),
		uintptr(unsafe.Pointer(&hCursor)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return 0, fmt.Errorf("GetCursor failed: HRESULT 0x%08x", uint32(r1))
	}
	return hCursor, nil
}

func (cc *ICoreWebView2CompositionController) GetSystemCursorId() (uint32, error) {
	if cc == nil {
		return 0, errors.New("nil ICoreWebView2CompositionController")
	}
	var id uint32
	r1, _, _ := syswin32.ComSyscall(
		cc.Vtbl.GetSystemCursorId,
		uintptr(unsafe.Pointer(cc)),
		uintptr(unsafe.Pointer(&id)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return 0, fmt.Errorf("GetSystemCursorId failed: HRESULT 0x%08x", uint32(r1))
	}
	return id, nil
}

func (cc *ICoreWebView2CompositionController) AddCursorChanged(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	if cc == nil {
		return token, errors.New("nil ICoreWebView2CompositionController")
	}
	r1, _, _ := syswin32.ComSyscall(
		cc.Vtbl.AddCursorChanged,
		uintptr(unsafe.Pointer(cc)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddCursorChanged failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (cc *ICoreWebView2CompositionController) RemoveCursorChanged(token EventRegistrationToken) {
	if cc == nil {
		return
	}
	_, _, _ = syswin32.ComSyscall(
		cc.Vtbl.RemoveCursorChanged,
		uintptr(unsafe.Pointer(cc)),
		uintptr(token.Value),
	)
}

func NewCompositionControllerCompletedHandler(fn func(hr uintptr, ctrl *ICoreWebView2CompositionController)) uintptr {
	return NewCOMHandler(IIDCoreWebView2CreateCoreWebView2CompositionControllerCompletedHandler, func(arg1, arg2 uintptr) uintptr {
		if fn != nil {
			var ctrl *ICoreWebView2CompositionController
			if arg2 != 0 {
				ctrl = (*ICoreWebView2CompositionController)(syswin32.PtrFromUintptr(arg2))
			}
			fn(arg1, ctrl)
		}
		return syswin32.HRESULT_S_OK
	})
}

func (d *IDCompositionDevice) AddRef() uint32  { return syswin32.ComAddRef(unsafe.Pointer(d)) }
func (d *IDCompositionDevice) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(d)) }

func (d *IDCompositionDevice) Commit() error {
	r1, _, _ := syswin32.ComSyscall(d.Vtbl.Commit, uintptr(unsafe.Pointer(d)))
	if !syswin32.SucceededHRESULT(r1) {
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
	r1, _, _ := syswin32.ComSyscall(
		d.Vtbl.CreateTargetForHwnd,
		uintptr(unsafe.Pointer(d)),
		hwnd,
		tm,
		uintptr(unsafe.Pointer(&target)),
	)
	if !syswin32.SucceededHRESULT(r1) || target == nil {
		return nil, fmt.Errorf("IDCompositionDevice.CreateTargetForHwnd failed: HRESULT 0x%08x", uint32(r1))
	}
	return target, nil
}

func (d *IDCompositionDevice) CreateVisual() (*IDCompositionVisual, error) {
	var visual *IDCompositionVisual
	r1, _, _ := syswin32.ComSyscall(
		d.Vtbl.CreateVisual,
		uintptr(unsafe.Pointer(d)),
		uintptr(unsafe.Pointer(&visual)),
	)
	if !syswin32.SucceededHRESULT(r1) || visual == nil {
		return nil, fmt.Errorf("IDCompositionDevice.CreateVisual failed: HRESULT 0x%08x", uint32(r1))
	}
	return visual, nil
}

func (t *IDCompositionTarget) AddRef() uint32  { return syswin32.ComAddRef(unsafe.Pointer(t)) }
func (t *IDCompositionTarget) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(t)) }

func (t *IDCompositionTarget) SetRoot(visual *IDCompositionVisual) error {
	r1, _, _ := syswin32.ComSyscall(
		t.Vtbl.SetRoot,
		uintptr(unsafe.Pointer(t)),
		uintptr(unsafe.Pointer(visual)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionTarget.SetRoot failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (v *IDCompositionVisual) AddRef() uint32  { return syswin32.ComAddRef(unsafe.Pointer(v)) }
func (v *IDCompositionVisual) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(v)) }

func (v *IDCompositionVisual) SetContent(content uintptr) error {
	r1, _, _ := syswin32.ComSyscall(v.Vtbl.SetContent, uintptr(unsafe.Pointer(v)), content)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionVisual.SetContent failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (v *IDCompositionVisual) AddVisual(child uintptr, insertAbove bool, refVisual uintptr) error {
	var above uintptr
	if insertAbove {
		above = 1
	}
	r1, _, _ := syswin32.ComSyscall(
		v.Vtbl.AddVisual,
		uintptr(unsafe.Pointer(v)),
		child,
		above,
		refVisual,
	)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionVisual.AddVisual failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (v *IDCompositionVisual) RemoveVisual(child uintptr) error {
	r1, _, _ := syswin32.ComSyscall(v.Vtbl.RemoveVisual, uintptr(unsafe.Pointer(v)), child)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionVisual.RemoveVisual failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (v *IDCompositionVisual) RemoveAllVisuals() error {
	r1, _, _ := syswin32.ComSyscall(v.Vtbl.RemoveAllVisuals, uintptr(unsafe.Pointer(v)))
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("IDCompositionVisual.RemoveAllVisuals failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (c *ICoreWebView2Controller) PutIsVisible(visible bool) error {
	var v uintptr
	if visible {
		v = 1
	}
	r1, _, _ := syswin32.ComSyscall(c.Vtbl.PutIsVisible, uintptr(unsafe.Pointer(c)), v)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("PutIsVisible failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (c *ICoreWebView2Controller) PutBounds(rect syswin32.RECT) error {
	var r1 uintptr
	if runtime.GOARCH == "arm64" {
		// Windows ARM64 AAPCS64 passes 16-byte RECT by value in two 64-bit registers (x1, x2).
		w1 := uintptr(uint64(uint32(rect.Left)) | (uint64(uint32(rect.Top)) << 32))
		w2 := uintptr(uint64(uint32(rect.Right)) | (uint64(uint32(rect.Bottom)) << 32))
		r1, _, _ = syswin32.ComSyscall(
			c.Vtbl.PutBounds,
			uintptr(unsafe.Pointer(c)),
			w1,
			w2,
		)
	} else {
		// Windows x64 ABI passes 16-byte RECT by implicit pointer.
		r1, _, _ = syswin32.ComSyscall(
			c.Vtbl.PutBounds,
			uintptr(unsafe.Pointer(c)),
			uintptr(unsafe.Pointer(&rect)),
		)
	}
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("PutBounds failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

// MoveFocus moves keyboard focus into the WebView2 content.
func (c *ICoreWebView2Controller) MoveFocus(reason uint32) error {
	r1, _, _ := syswin32.ComSyscall(c.Vtbl.MoveFocus, uintptr(unsafe.Pointer(c)), uintptr(reason))
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("MoveFocus failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (c *ICoreWebView2Controller) NotifyParentWindowPositionChanged() {
	_, _, _ = syswin32.ComSyscall(c.Vtbl.NotifyParentWindowPositionChanged, uintptr(unsafe.Pointer(c)))
}

func (c *ICoreWebView2Controller) Close() error {
	r1, _, _ := syswin32.ComSyscall(c.Vtbl.Close, uintptr(unsafe.Pointer(c)))
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("ICoreWebView2Controller.Close failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (c *ICoreWebView2Controller) GetCoreWebView2() (*ICoreWebView2, error) {
	var wv *ICoreWebView2
	r1, _, _ := syswin32.ComSyscall(
		c.Vtbl.GetCoreWebView2,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(&wv)),
	)
	if !syswin32.SucceededHRESULT(r1) || wv == nil {
		return nil, fmt.Errorf("GetCoreWebView2 failed: HRESULT 0x%08x", uint32(r1))
	}
	return wv, nil
}

func (w *ICoreWebView2) AddRef() uint32  { return syswin32.ComAddRef(unsafe.Pointer(w)) }
func (w *ICoreWebView2) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(w)) }

func (w *ICoreWebView2) QueryInterface4() (*ICoreWebView2_4, error) {
	if w == nil {
		return nil, fmt.Errorf("nil ICoreWebView2")
	}
	var out *ICoreWebView2_4
	iid := IIDCoreWebView2_4
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	if !syswin32.SucceededHRESULT(r1) || out == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2_4) failed: HRESULT 0x%08x", uint32(r1))
	}
	return out, nil
}

func (w *ICoreWebView2) GetSource() string {
	if w == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(w.Vtbl.GetSource, uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(&raw)))
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return syswin32.TakeCOMString(raw)
}

func (w *ICoreWebView2) AddNavigationStarting(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.AddNavigationStarting,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddNavigationStarting failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) AddContentLoading(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.AddContentLoading,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddContentLoading failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveContentLoading(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(
		w.Vtbl.RemoveContentLoading,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) RemoveNavigationStarting(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(
		w.Vtbl.RemoveNavigationStarting,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddNewWindowRequested(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.AddNewWindowRequested,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddNewWindowRequested failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveNewWindowRequested(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(
		w.Vtbl.RemoveNewWindowRequested,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w4 *ICoreWebView2_4) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(w4)) }

func (w4 *ICoreWebView2_4) AddDownloadStarting(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(
		w4.Vtbl.AddDownloadStarting,
		uintptr(unsafe.Pointer(w4)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddDownloadStarting failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w4 *ICoreWebView2_4) RemoveDownloadStarting(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(
		w4.Vtbl.RemoveDownloadStarting,
		uintptr(unsafe.Pointer(w4)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) GetSettings() (*ICoreWebView2Settings, error) {
	var settings *ICoreWebView2Settings
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.GetSettings,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(&settings)),
	)
	if !syswin32.SucceededHRESULT(r1) || settings == nil {
		return nil, fmt.Errorf("GetSettings failed: HRESULT 0x%08x", uint32(r1))
	}
	return settings, nil
}

func (w *ICoreWebView2) Navigate(rawURL string) error {
	urlPtr := syswin32.UTF16Ptr(rawURL)
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.Navigate,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(urlPtr)),
	)
	runtime.KeepAlive(urlPtr)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("Navigate(%q) failed: HRESULT 0x%08x", rawURL, uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) Reload() error {
	r1, _, _ := syswin32.ComSyscall(w.Vtbl.Reload, uintptr(unsafe.Pointer(w)))
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("Reload failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) NavigateToString(html string) error {
	htmlPtr := syswin32.UTF16Ptr(html)
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.NavigateToString,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(htmlPtr)),
	)
	runtime.KeepAlive(htmlPtr)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("NavigateToString failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) AddNavigationCompleted(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.AddNavigationCompleted,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddNavigationCompleted failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveNavigationCompleted(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(
		w.Vtbl.RemoveNavigationCompleted,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddProcessFailed(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.AddProcessFailed,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddProcessFailed failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveProcessFailed(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(
		w.Vtbl.RemoveProcessFailed,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddWindowCloseRequested(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(w.Vtbl.AddWindowCloseRequested, uintptr(unsafe.Pointer(w)), handler, uintptr(unsafe.Pointer(&token)))
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddWindowCloseRequested failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveWindowCloseRequested(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(w.Vtbl.RemoveWindowCloseRequested, uintptr(unsafe.Pointer(w)), uintptr(token.Value))
}

func NewWindowCloseRequestedHandler(fn func()) uintptr {
	return NewCOMHandler(IIDCoreWebView2WindowCloseRequestedEventHandler, func(_, _ uintptr) uintptr {
		fn()
		return syswin32.HRESULT_S_OK
	})
}

func (w *ICoreWebView2) AddContainsFullScreenElementChanged(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(w.Vtbl.AddContainsFullScreenElementChanged, uintptr(unsafe.Pointer(w)), handler, uintptr(unsafe.Pointer(&token)))
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddContainsFullScreenElementChanged failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveContainsFullScreenElementChanged(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(w.Vtbl.RemoveContainsFullScreenElementChanged, uintptr(unsafe.Pointer(w)), uintptr(token.Value))
}

func (w *ICoreWebView2) GetContainsFullScreenElement() (bool, error) {
	var val int32
	r1, _, _ := syswin32.ComSyscall(w.Vtbl.GetContainsFullScreenElement, uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(&val)))
	if !syswin32.SucceededHRESULT(r1) {
		return false, fmt.Errorf("GetContainsFullScreenElement failed: HRESULT 0x%08x", uint32(r1))
	}
	return val != 0, nil
}

func NewContainsFullScreenElementChangedHandler(fn func(sender *ICoreWebView2)) uintptr {
	return NewCOMHandler(IIDCoreWebView2ContainsFullScreenElementChangedEventHandler, func(sender, _ uintptr) uintptr {
		if fn != nil {
			var wv *ICoreWebView2
			if sender != 0 {
				wv = (*ICoreWebView2)(syswin32.PtrFromUintptr(sender))
			}
			fn(wv)
		}
		return syswin32.HRESULT_S_OK
	})
}

// AddScriptToExecuteOnDocumentCreated registers js and calls done with the result
// when WebView2 has finished. A document that starts to load before that may run
// without js. done is not called when an error is returned.
func (w *ICoreWebView2) AddScriptToExecuteOnDocumentCreated(js string, done func(error)) error {
	handler := NewCOMHandler(IIDCoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler, func(hr, _ uintptr) uintptr {
		var err error
		if !syswin32.SucceededHRESULT(hr) {
			err = fmt.Errorf("AddScriptToExecuteOnDocumentCreated failed: HRESULT 0x%08x", uint32(hr))
		}
		done(err)
		return syswin32.HRESULT_S_OK
	})
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(handler))
	jsPtr := syswin32.UTF16Ptr(js)
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.AddScriptToExecuteOnDocumentCreated,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(jsPtr)),
		handler,
	)
	runtime.KeepAlive(jsPtr)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("AddScriptToExecuteOnDocumentCreated failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) ExecuteScript(js string) error {
	jsPtr := syswin32.UTF16Ptr(js)
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.ExecuteScript,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(jsPtr)),
		0,
	)
	runtime.KeepAlive(jsPtr)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("ExecuteScript failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (w *ICoreWebView2) AddWebMessageReceived(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.AddWebMessageReceived,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddWebMessageReceived failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveWebMessageReceived(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(
		w.Vtbl.RemoveWebMessageReceived,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddWebResourceRequested(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.AddWebResourceRequested,
		uintptr(unsafe.Pointer(w)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddWebResourceRequested failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (w *ICoreWebView2) RemoveWebResourceRequested(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(
		w.Vtbl.RemoveWebResourceRequested,
		uintptr(unsafe.Pointer(w)),
		uintptr(token.Value),
	)
}

func (w *ICoreWebView2) AddWebResourceRequestedFilter(uriPattern string, resourceContext uintptr) error {
	patPtr := syswin32.UTF16Ptr(uriPattern)
	r1, _, _ := syswin32.ComSyscall(
		w.Vtbl.AddWebResourceRequestedFilter,
		uintptr(unsafe.Pointer(w)),
		uintptr(unsafe.Pointer(patPtr)),
		resourceContext,
	)
	runtime.KeepAlive(patPtr)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("AddWebResourceRequestedFilter(%q) failed: HRESULT 0x%08x", uriPattern, uint32(r1))
	}
	return nil
}

func (s *ICoreWebView2Settings) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(s)) }

func (s *ICoreWebView2Settings) PutIsScriptEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = syswin32.ComSyscall(s.Vtbl.PutIsScriptEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) PutIsWebMessageEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = syswin32.ComSyscall(s.Vtbl.PutIsWebMessageEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) PutAreDefaultScriptDialogsEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = syswin32.ComSyscall(s.Vtbl.PutAreDefaultScriptDialogsEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) PutIsStatusBarEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = syswin32.ComSyscall(s.Vtbl.PutIsStatusBarEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) GetIsStatusBarEnabled() (bool, error) {
	var v int32
	r1, _, _ := syswin32.ComSyscall(s.Vtbl.GetIsStatusBarEnabled, uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(&v)))
	if !syswin32.SucceededHRESULT(r1) {
		return false, fmt.Errorf("get_IsStatusBarEnabled failed: HRESULT 0x%08x", uint32(r1))
	}
	return v != 0, nil
}

func (s *ICoreWebView2Settings) PutAreDevToolsEnabled(enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	_, _, _ = syswin32.ComSyscall(s.Vtbl.PutAreDevToolsEnabled, uintptr(unsafe.Pointer(s)), v)
}

func (s *ICoreWebView2Settings) QuerySettings2() (*ICoreWebView2Settings2, error) {
	if s == nil {
		return nil, fmt.Errorf("nil ICoreWebView2Settings")
	}
	var s2 *ICoreWebView2Settings2
	iid := IIDCoreWebView2Settings2
	r1, _, _ := syswin32.ComSyscall(
		s.Vtbl.QueryInterface,
		uintptr(unsafe.Pointer(s)),
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&s2)),
	)
	if !syswin32.SucceededHRESULT(r1) || s2 == nil {
		return nil, fmt.Errorf("QueryInterface(ICoreWebView2Settings2) failed: HRESULT 0x%08x", uint32(r1))
	}
	return s2, nil
}

func (s2 *ICoreWebView2Settings2) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(s2)) }

func (s2 *ICoreWebView2Settings2) PutUserAgent(userAgent string) error {
	uaPtr := syswin32.UTF16Ptr(userAgent)
	r1, _, _ := syswin32.ComSyscall(
		s2.Vtbl.PutUserAgent,
		uintptr(unsafe.Pointer(s2)),
		uintptr(unsafe.Pointer(uaPtr)),
	)
	runtime.KeepAlive(uaPtr)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("PutUserAgent failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (a *ICoreWebView2WebMessageReceivedEventArgs) GetSource() string {
	if a == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(
		a.Vtbl.GetSource,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&raw)),
	)
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return syswin32.TakeCOMString(raw)
}

func (a *ICoreWebView2WebMessageReceivedEventArgs) TryGetWebMessageAsString() (string, bool) {
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(
		a.Vtbl.TryGetWebMessageAsString,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&raw)),
	)
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return "", false
	}
	return syswin32.TakeCOMString(raw), true
}

func (a *ICoreWebView2WebMessageReceivedEventArgs) GetWebMessageAsJson() (string, bool) {
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(
		a.Vtbl.GetWebMessageAsJson,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&raw)),
	)
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return "", false
	}
	return syswin32.TakeCOMString(raw), true
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) AddRef() uint32 {
	return syswin32.ComAddRef(unsafe.Pointer(a))
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) Release() uint32 {
	return syswin32.ComRelease(unsafe.Pointer(a))
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) GetRequest() (*ICoreWebView2WebResourceRequest, error) {
	var req *ICoreWebView2WebResourceRequest
	r1, _, _ := syswin32.ComSyscall(
		a.Vtbl.GetRequest,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&req)),
	)
	if !syswin32.SucceededHRESULT(r1) || req == nil {
		return nil, fmt.Errorf("GetRequest failed: HRESULT 0x%08x", uint32(r1))
	}
	return req, nil
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) PutResponse(resp *ICoreWebView2WebResourceResponse) error {
	r1, _, _ := syswin32.ComSyscall(
		a.Vtbl.PutResponse,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(resp)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("PutResponse failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

func (a *ICoreWebView2WebResourceRequestedEventArgs) GetDeferral() (*ICoreWebView2Deferral, error) {
	var def *ICoreWebView2Deferral
	r1, _, _ := syswin32.ComSyscall(
		a.Vtbl.GetDeferral,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&def)),
	)
	if !syswin32.SucceededHRESULT(r1) || def == nil {
		return nil, fmt.Errorf("GetDeferral failed: HRESULT 0x%08x", uint32(r1))
	}
	return def, nil
}

func (r *ICoreWebView2WebResourceRequest) Release() uint32 {
	return syswin32.ComRelease(unsafe.Pointer(r))
}

func (r *ICoreWebView2WebResourceRequest) GetUri() string {
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(r.Vtbl.GetUri, uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&raw)))
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return syswin32.TakeCOMString(raw)
}

func (r *ICoreWebView2WebResourceRequest) GetMethod() string {
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(r.Vtbl.GetMethod, uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&raw)))
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return "GET"
	}
	return syswin32.TakeCOMString(raw)
}

func (r *ICoreWebView2WebResourceRequest) GetContent() *syswin32.IStream {
	var s *syswin32.IStream
	r1, _, _ := syswin32.ComSyscall(r.Vtbl.GetContent, uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&s)))
	if !syswin32.SucceededHRESULT(r1) {
		return nil
	}
	return s
}

func (r *ICoreWebView2WebResourceRequest) GetHeaders() *ICoreWebView2HttpRequestHeaders {
	var h *ICoreWebView2HttpRequestHeaders
	r1, _, _ := syswin32.ComSyscall(r.Vtbl.GetHeaders, uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&h)))
	if !syswin32.SucceededHRESULT(r1) {
		return nil
	}
	return h
}

func (r *ICoreWebView2WebResourceResponse) Release() uint32 {
	return syswin32.ComRelease(unsafe.Pointer(r))
}

func (h *ICoreWebView2HttpRequestHeaders) Release() uint32 {
	return syswin32.ComRelease(unsafe.Pointer(h))
}

func (h *ICoreWebView2HttpRequestHeaders) ToMap() map[string]string {
	var iter *ICoreWebView2HttpHeadersCollectionIterator
	r1, _, _ := syswin32.ComSyscall(h.Vtbl.GetIterator, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&iter)))
	if !syswin32.SucceededHRESULT(r1) || iter == nil {
		return nil
	}
	defer iter.Release()

	out := make(map[string]string)
	for {
		var hasCurrent int32
		r1, _, _ = syswin32.ComSyscall(iter.Vtbl.GetHasCurrentHeader, uintptr(unsafe.Pointer(iter)), uintptr(unsafe.Pointer(&hasCurrent)))
		if !syswin32.SucceededHRESULT(r1) || hasCurrent == 0 {
			break
		}
		var namePtr, valPtr *uint16
		r1, _, _ = syswin32.ComSyscall(
			iter.Vtbl.GetCurrentHeader,
			uintptr(unsafe.Pointer(iter)),
			uintptr(unsafe.Pointer(&namePtr)),
			uintptr(unsafe.Pointer(&valPtr)),
		)
		if syswin32.SucceededHRESULT(r1) {
			name := syswin32.TakeCOMString(namePtr)
			val := syswin32.TakeCOMString(valPtr)
			if name != "" {
				out[name] = val
			}
		}
		var hasNext int32
		r1, _, _ = syswin32.ComSyscall(iter.Vtbl.MoveNext, uintptr(unsafe.Pointer(iter)), uintptr(unsafe.Pointer(&hasNext)))
		if !syswin32.SucceededHRESULT(r1) || hasNext == 0 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (it *ICoreWebView2HttpHeadersCollectionIterator) Release() uint32 {
	return syswin32.ComRelease(unsafe.Pointer(it))
}

func (a *ICoreWebView2NavigationCompletedEventArgs) GetIsSuccess() bool {
	if a == nil {
		return false
	}
	var ok int32
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetIsSuccess, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&ok)))
	return syswin32.SucceededHRESULT(r1) && ok != 0
}

func (a *ICoreWebView2NavigationCompletedEventArgs) GetWebErrorStatus() uint32 {
	if a == nil {
		return 0
	}
	var status uint32
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetWebErrorStatus, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&status)))
	if !syswin32.SucceededHRESULT(r1) {
		return 0
	}
	return status
}

func (a *ICoreWebView2NavigationCompletedEventArgs) GetNavigationId() uint64 {
	if a == nil {
		return 0
	}
	var id uint64
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetNavigationId, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&id)))
	if !syswin32.SucceededHRESULT(r1) {
		return 0
	}
	return id
}

func (a *ICoreWebView2NavigationStartingEventArgs) GetNavigationId() uint64 {
	if a == nil {
		return 0
	}
	var id uint64
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetNavigationId, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&id)))
	if !syswin32.SucceededHRESULT(r1) {
		return 0
	}
	return id
}

func (a *ICoreWebView2ContentLoadingEventArgs) GetNavigationId() uint64 {
	if a == nil {
		return 0
	}
	var id uint64
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetNavigationId, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&id)))
	if !syswin32.SucceededHRESULT(r1) {
		return 0
	}
	return id
}

func (a *ICoreWebView2NavigationStartingEventArgs) GetUri() string {
	if a == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetUri, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&raw)))
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return syswin32.TakeCOMString(raw)
}

func (a *ICoreWebView2NavigationStartingEventArgs) GetIsRedirected() bool {
	if a == nil {
		return false
	}
	var ok int32
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetIsRedirected, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&ok)))
	return syswin32.SucceededHRESULT(r1) && ok != 0
}

func (a *ICoreWebView2NavigationStartingEventArgs) PutCancel(cancel bool) {
	if a == nil {
		return
	}
	var v uintptr
	if cancel {
		v = 1
	}
	_, _, _ = syswin32.ComSyscall(a.Vtbl.PutCancel, uintptr(unsafe.Pointer(a)), v)
}

func (a *ICoreWebView2NewWindowRequestedEventArgs) GetUri() string {
	if a == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetUri, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&raw)))
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return syswin32.TakeCOMString(raw)
}

func (a *ICoreWebView2NewWindowRequestedEventArgs) PutHandled(handled bool) {
	if a == nil {
		return
	}
	var v uintptr
	if handled {
		v = 1
	}
	_, _, _ = syswin32.ComSyscall(a.Vtbl.PutHandled, uintptr(unsafe.Pointer(a)), v)
}

func (a *ICoreWebView2DownloadStartingEventArgs) GetDownloadOperation() (*ICoreWebView2DownloadOperation, error) {
	if a == nil {
		return nil, fmt.Errorf("nil DownloadStartingEventArgs")
	}
	var op *ICoreWebView2DownloadOperation
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetDownloadOperation, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&op)))
	if !syswin32.SucceededHRESULT(r1) || op == nil {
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
	_, _, _ = syswin32.ComSyscall(a.Vtbl.PutCancel, uintptr(unsafe.Pointer(a)), v)
}

func (a *ICoreWebView2DownloadStartingEventArgs) GetResultFilePath() string {
	if a == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.GetResultFilePath, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&raw)))
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return syswin32.TakeCOMString(raw)
}

func (a *ICoreWebView2DownloadStartingEventArgs) PutResultFilePath(path string) error {
	if a == nil {
		return fmt.Errorf("nil DownloadStartingEventArgs")
	}
	pPtr := syswin32.UTF16Ptr(path)
	r1, _, _ := syswin32.ComSyscall(a.Vtbl.PutResultFilePath, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(pPtr)))
	runtime.KeepAlive(pPtr)
	if !syswin32.SucceededHRESULT(r1) {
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
	_, _, _ = syswin32.ComSyscall(a.Vtbl.PutHandled, uintptr(unsafe.Pointer(a)), v)
}

func (d *ICoreWebView2DownloadOperation) AddRef() uint32 {
	return syswin32.ComAddRef(unsafe.Pointer(d))
}
func (d *ICoreWebView2DownloadOperation) Release() uint32 {
	return syswin32.ComRelease(unsafe.Pointer(d))
}

func (d *ICoreWebView2DownloadOperation) AddStateChanged(handler uintptr) (EventRegistrationToken, error) {
	var token EventRegistrationToken
	r1, _, _ := syswin32.ComSyscall(
		d.Vtbl.AddStateChanged,
		uintptr(unsafe.Pointer(d)),
		handler,
		uintptr(unsafe.Pointer(&token)),
	)
	if !syswin32.SucceededHRESULT(r1) {
		return token, fmt.Errorf("AddStateChanged failed: HRESULT 0x%08x", uint32(r1))
	}
	return token, nil
}

func (d *ICoreWebView2DownloadOperation) RemoveStateChanged(token EventRegistrationToken) {
	_, _, _ = syswin32.ComSyscall(d.Vtbl.RemoveStateChanged, uintptr(unsafe.Pointer(d)), uintptr(token.Value))
}

func (d *ICoreWebView2DownloadOperation) GetUri() string {
	if d == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(d.Vtbl.GetUri, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&raw)))
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return syswin32.TakeCOMString(raw)
}

func (d *ICoreWebView2DownloadOperation) GetResultFilePath() string {
	if d == nil {
		return ""
	}
	var raw *uint16
	r1, _, _ := syswin32.ComSyscall(d.Vtbl.GetResultFilePath, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&raw)))
	if !syswin32.SucceededHRESULT(r1) || raw == nil {
		return ""
	}
	return syswin32.TakeCOMString(raw)
}

func (d *ICoreWebView2DownloadOperation) GetState() uint32 {
	if d == nil {
		return COREWEBVIEW2_DOWNLOAD_STATE_INTERRUPTED
	}
	var state uint32
	r1, _, _ := syswin32.ComSyscall(d.Vtbl.GetState, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&state)))
	if !syswin32.SucceededHRESULT(r1) {
		return COREWEBVIEW2_DOWNLOAD_STATE_INTERRUPTED
	}
	return state
}

func (d *ICoreWebView2DownloadOperation) GetInterruptReason() uint32 {
	if d == nil {
		return 0
	}
	var reason uint32
	r1, _, _ := syswin32.ComSyscall(d.Vtbl.GetInterruptReason, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&reason)))
	if !syswin32.SucceededHRESULT(r1) {
		return 0
	}
	return reason
}

func (d *ICoreWebView2Deferral) Release() uint32 { return syswin32.ComRelease(unsafe.Pointer(d)) }

func (d *ICoreWebView2Deferral) Complete() error {
	r1, _, _ := syswin32.ComSyscall(d.Vtbl.Complete, uintptr(unsafe.Pointer(d)))
	if !syswin32.SucceededHRESULT(r1) {
		return fmt.Errorf("ICoreWebView2Deferral.Complete failed: HRESULT 0x%08x", uint32(r1))
	}
	return nil
}

// --- Unmanaged COM Callback & Environment Options Objects ---
//
// Each Go-backed COM object is allocated in unmanaged memory via CoTaskMemAlloc
// containing only C-layout pointers (vtable pointer + numeric handle ID), so Go's
// garbage collector never moves or scans the COM pointers held by WebView2.

type unmanagedDualCOMStub struct {
	vtblPrimary   uintptr // ICoreWebView2EnvironmentOptions
	vtblSecondary uintptr // ICoreWebView2EnvironmentOptions4
	id            uintptr
}

type comHandlerEntry struct {
	iid      syswin32.GUID
	refCount atomic.Int32
	stubPtr  unsafe.Pointer
	invoke   func(arg1, arg2 uintptr) uintptr
	dropped  func() // may be nil
}

type CustomSchemeEntry struct {
	refCount           atomic.Int32
	stubPtr            unsafe.Pointer
	schemeName         string
	treatAsSecure      bool
	hasAuthority       bool
	allowedOrigins     []string
	SchemeNameCalls    atomic.Int32
	HasAuthorityCalls  atomic.Int32
	treatAsSecureCalls atomic.Int32
	allowedOriginCalls atomic.Int32
}

type EnvOptionsEntry struct {
	refCount            atomic.Int32
	stubPtr             unsafe.Pointer
	additionalArgs      string
	language            string
	targetVersion       string
	allowSSO            bool
	SchemeRegistrations []uintptr // unmanaged customSchemeEntry pointers (owned)
	CustomSchemeQueries atomic.Int32
}

var (
	comObjMu      sync.RWMutex
	comNextID     atomic.Uintptr
	comHandlers   = make(map[uintptr]*comHandlerEntry)
	comSchemes    = make(map[uintptr]*CustomSchemeEntry)
	comEnvOptions = make(map[uintptr]*EnvOptionsEntry)

	comVtablesOnce     sync.Once
	comHandlerVtblAddr uintptr
	comSchemeVtblAddr  uintptr
	comEnvOptVtblAddr  uintptr
	comEnvOpt4VtblAddr uintptr
)

func initCOMVtables() {
	comVtablesOnce.Do(func() {
		// 1. Generic 4-slot WebView2 event/completion handler vtable
		hVtbl := (*COMHandlerVtbl)(syswin32.CoTaskMemAlloc(unsafe.Sizeof(COMHandlerVtbl{})))
		hVtbl.QueryInterface = syscall.NewCallback(comHandlerQueryInterface)
		hVtbl.AddRef = syscall.NewCallback(comHandlerAddRef)
		hVtbl.Release = syscall.NewCallback(comHandlerRelease)
		hVtbl.Invoke = syscall.NewCallback(comHandlerInvoke)
		comHandlerVtblAddr = uintptr(unsafe.Pointer(hVtbl))

		// 2. ICoreWebView2CustomSchemeRegistration vtable
		sVtbl := (*ICoreWebView2CustomSchemeRegistrationVtbl)(syswin32.CoTaskMemAlloc(unsafe.Sizeof(ICoreWebView2CustomSchemeRegistrationVtbl{})))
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
		eVtbl := (*ICoreWebView2EnvironmentOptionsVtbl)(syswin32.CoTaskMemAlloc(unsafe.Sizeof(ICoreWebView2EnvironmentOptionsVtbl{})))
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
		e4Vtbl := (*ICoreWebView2EnvironmentOptions4Vtbl)(syswin32.CoTaskMemAlloc(unsafe.Sizeof(ICoreWebView2EnvironmentOptions4Vtbl{})))
		e4Vtbl.QueryInterface = syscall.NewCallback(comEnvOpt4QueryInterface)
		e4Vtbl.AddRef = syscall.NewCallback(comEnvOpt4AddRef)
		e4Vtbl.Release = syscall.NewCallback(comEnvOpt4Release)
		e4Vtbl.GetCustomSchemeRegistrations = syscall.NewCallback(comEnvOpt4GetCustomSchemes)
		e4Vtbl.SetCustomSchemeRegistrations = syscall.NewCallback(comEnvOpt4SetCustomSchemes)
		comEnvOpt4VtblAddr = uintptr(unsafe.Pointer(e4Vtbl))
	})
}

func NewCOMHandler(iid syswin32.GUID, invoke func(arg1, arg2 uintptr) uintptr) uintptr {
	return NewCOMHandlerWithDrop(iid, invoke, nil)
}

// NewCOMHandlerWithDrop also calls dropped, once, when the last reference is released.
func NewCOMHandlerWithDrop(iid syswin32.GUID, invoke func(arg1, arg2 uintptr) uintptr, dropped func()) uintptr {
	initCOMVtables()
	id := comNextID.Add(1)
	raw := syswin32.CoTaskMemAlloc(unsafe.Sizeof(syswin32.UnmanagedCOMStub{}))
	stub := (*syswin32.UnmanagedCOMStub)(raw)
	stub.Vtbl = comHandlerVtblAddr
	stub.ID = id

	entry := &comHandlerEntry{
		iid:     iid,
		stubPtr: raw,
		invoke:  invoke,
		dropped: dropped,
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
	stub := (*syswin32.UnmanagedCOMStub)(syswin32.PtrFromUintptr(this))
	comObjMu.RLock()
	entry := comHandlers[stub.ID]
	comObjMu.RUnlock()
	return entry
}

func comHandlerQueryInterface(this, riid, ppvObject uintptr) uintptr {
	if ppvObject == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	ppv := (*uintptr)(syswin32.PtrFromUintptr(ppvObject))
	*ppv = 0
	entry := lookupCOMHandler(this)
	if entry == nil || riid == 0 {
		return syswin32.HRESULT_E_NOINTERFACE
	}
	iid := *(*syswin32.GUID)(syswin32.PtrFromUintptr(riid))
	if iid.Equal(syswin32.IIDUnknown) || iid.Equal(entry.iid) {
		*ppv = this
		entry.refCount.Add(1)
		return syswin32.HRESULT_S_OK
	}
	return syswin32.HRESULT_E_NOINTERFACE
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
	stub := (*syswin32.UnmanagedCOMStub)(syswin32.PtrFromUintptr(this))
	id := stub.ID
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
		syswin32.CoTaskMemFree(entry.stubPtr)
		if entry.dropped != nil {
			entry.dropped()
		}
		return 0
	}
	return uintptr(rem)
}

// HandlerCountExcept returns the number of active COM handler stubs whose IID
// differs from exclude.
func HandlerCountExcept(exclude syswin32.GUID) int {
	comObjMu.RLock()
	defer comObjMu.RUnlock()
	n := 0
	for _, entry := range comHandlers {
		if entry.iid != exclude {
			n++
		}
	}
	return n
}

func comHandlerInvoke(this, arg1, arg2 uintptr) uintptr {
	entry := lookupCOMHandler(this)
	if entry == nil || entry.invoke == nil {
		return syswin32.HRESULT_S_OK
	}
	return entry.invoke(arg1, arg2)
}

func NewEnvCompletedHandler(fn func(hr uintptr, env *ICoreWebView2Environment)) uintptr {
	return NewCOMHandler(IIDCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler, func(arg1, arg2 uintptr) uintptr {
		var env *ICoreWebView2Environment
		if arg2 != 0 {
			env = (*ICoreWebView2Environment)(syswin32.PtrFromUintptr(arg2))
		}
		fn(arg1, env)
		return syswin32.HRESULT_S_OK
	})
}

func NewControllerCompletedHandler(fn func(hr uintptr, ctrl *ICoreWebView2Controller)) uintptr {
	return NewCOMHandler(IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler, func(arg1, arg2 uintptr) uintptr {
		var ctrl *ICoreWebView2Controller
		if arg2 != 0 {
			ctrl = (*ICoreWebView2Controller)(syswin32.PtrFromUintptr(arg2))
		}
		fn(arg1, ctrl)
		return syswin32.HRESULT_S_OK
	})
}

func NewWebMessageReceivedHandler(fn func(sender *ICoreWebView2, args *ICoreWebView2WebMessageReceivedEventArgs)) uintptr {
	return NewCOMHandler(IIDCoreWebView2WebMessageReceivedEventHandler, func(arg1, arg2 uintptr) uintptr {
		var sender *ICoreWebView2
		var args *ICoreWebView2WebMessageReceivedEventArgs
		if arg1 != 0 {
			sender = (*ICoreWebView2)(syswin32.PtrFromUintptr(arg1))
		}
		if arg2 != 0 {
			args = (*ICoreWebView2WebMessageReceivedEventArgs)(syswin32.PtrFromUintptr(arg2))
		}
		fn(sender, args)
		return syswin32.HRESULT_S_OK
	})
}

func NewWebResourceRequestedHandler(fn func(sender *ICoreWebView2, args *ICoreWebView2WebResourceRequestedEventArgs)) uintptr {
	return NewCOMHandler(IIDCoreWebView2WebResourceRequestedEventHandler, func(arg1, arg2 uintptr) uintptr {
		var sender *ICoreWebView2
		var args *ICoreWebView2WebResourceRequestedEventArgs
		if arg1 != 0 {
			sender = (*ICoreWebView2)(syswin32.PtrFromUintptr(arg1))
		}
		if arg2 != 0 {
			args = (*ICoreWebView2WebResourceRequestedEventArgs)(syswin32.PtrFromUintptr(arg2))
		}
		fn(sender, args)
		return syswin32.HRESULT_S_OK
	})
}

func NewNavigationCompletedHandler(fn func(sender *ICoreWebView2, args *ICoreWebView2NavigationCompletedEventArgs)) uintptr {
	return NewCOMHandler(IIDCoreWebView2NavigationCompletedEventHandler, func(arg1, arg2 uintptr) uintptr {
		var sender *ICoreWebView2
		var args *ICoreWebView2NavigationCompletedEventArgs
		if arg1 != 0 {
			sender = (*ICoreWebView2)(syswin32.PtrFromUintptr(arg1))
		}
		if arg2 != 0 {
			args = (*ICoreWebView2NavigationCompletedEventArgs)(syswin32.PtrFromUintptr(arg2))
		}
		fn(sender, args)
		return syswin32.HRESULT_S_OK
	})
}

func NewProcessFailedHandler(fn func(sender *ICoreWebView2)) uintptr {
	return NewCOMHandler(IIDCoreWebView2ProcessFailedEventHandler, func(arg1, _ uintptr) uintptr {
		var sender *ICoreWebView2
		if arg1 != 0 {
			sender = (*ICoreWebView2)(syswin32.PtrFromUintptr(arg1))
		}
		fn(sender)
		return syswin32.HRESULT_S_OK
	})
}

// --- ICoreWebView2CustomSchemeRegistration COM Implementation ---

func NewCustomSchemeRegistrationCOM(scheme string, allSchemes ...string) uintptr {
	initCOMVtables()
	id := comNextID.Add(1)
	raw := syswin32.CoTaskMemAlloc(unsafe.Sizeof(syswin32.UnmanagedCOMStub{}))
	stub := (*syswin32.UnmanagedCOMStub)(raw)
	stub.Vtbl = comSchemeVtblAddr
	stub.ID = id

	entry := &CustomSchemeEntry{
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

func LookupCustomScheme(this uintptr) *CustomSchemeEntry {
	if this == 0 {
		return nil
	}
	stub := (*syswin32.UnmanagedCOMStub)(syswin32.PtrFromUintptr(this))
	comObjMu.RLock()
	entry := comSchemes[stub.ID]
	comObjMu.RUnlock()
	return entry
}

func comSchemeQueryInterface(this, riid, ppvObject uintptr) uintptr {
	if ppvObject == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	ppv := (*uintptr)(syswin32.PtrFromUintptr(ppvObject))
	*ppv = 0
	entry := LookupCustomScheme(this)
	if entry == nil || riid == 0 {
		return syswin32.HRESULT_E_NOINTERFACE
	}
	iid := *(*syswin32.GUID)(syswin32.PtrFromUintptr(riid))
	if iid.Equal(syswin32.IIDUnknown) || iid.Equal(IIDCoreWebView2CustomSchemeRegistration) {
		*ppv = this
		entry.refCount.Add(1)
		return syswin32.HRESULT_S_OK
	}
	return syswin32.HRESULT_E_NOINTERFACE
}

func comSchemeAddRef(this uintptr) uintptr {
	entry := LookupCustomScheme(this)
	if entry == nil {
		return 0
	}
	return uintptr(entry.refCount.Add(1))
}

func comSchemeRelease(this uintptr) uintptr {
	if this == 0 {
		return 0
	}
	stub := (*syswin32.UnmanagedCOMStub)(syswin32.PtrFromUintptr(this))
	id := stub.ID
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
		syswin32.CoTaskMemFree(entry.stubPtr)
		return 0
	}
	return uintptr(rem)
}

func comSchemeGetSchemeName(this, outName uintptr) uintptr {
	if outName == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	entry := LookupCustomScheme(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	entry.SchemeNameCalls.Add(1)
	*(**uint16)(syswin32.PtrFromUintptr(outName)) = syswin32.CoTaskMemAllocUTF16(entry.schemeName)
	return syswin32.HRESULT_S_OK
}

func comSchemeGetTreatAsSecure(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	entry := LookupCustomScheme(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	entry.treatAsSecureCalls.Add(1)
	var v int32
	if entry.treatAsSecure {
		v = 1
	}
	*(*int32)(syswin32.PtrFromUintptr(outVal)) = v
	return syswin32.HRESULT_S_OK
}

func comSchemePutTreatAsSecure(this, val uintptr) uintptr {
	entry := LookupCustomScheme(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	entry.treatAsSecure = val != 0
	return syswin32.HRESULT_S_OK
}

func comSchemeGetAllowedOrigins(this, outCount, outOrigins uintptr) uintptr {
	if outCount == 0 || outOrigins == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	entry := LookupCustomScheme(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	entry.allowedOriginCalls.Add(1)
	n := len(entry.allowedOrigins)
	*(*uint32)(syswin32.PtrFromUintptr(outCount)) = uint32(n)
	if n == 0 {
		*(*uintptr)(syswin32.PtrFromUintptr(outOrigins)) = 0
		return syswin32.HRESULT_S_OK
	}
	arrRaw := syswin32.CoTaskMemAlloc(uintptr(n) * unsafe.Sizeof(uintptr(0)))
	arr := unsafe.Slice((**uint16)(arrRaw), n)
	for i, origin := range entry.allowedOrigins {
		arr[i] = syswin32.CoTaskMemAllocUTF16(origin)
	}
	*(*uintptr)(syswin32.PtrFromUintptr(outOrigins)) = uintptr(arrRaw)
	return syswin32.HRESULT_S_OK
}

func comSchemeSetAllowedOrigins(this, count, origins uintptr) uintptr {
	entry := LookupCustomScheme(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	n := int(uint32(count))
	if n == 0 || origins == 0 {
		entry.allowedOrigins = nil
		return syswin32.HRESULT_S_OK
	}
	src := unsafe.Slice((**uint16)(syswin32.PtrFromUintptr(origins)), n)
	out := make([]string, 0, n)
	for _, p := range src {
		if s := syswin32.UTF16PtrToString(p); s != "" {
			out = append(out, s)
		}
	}
	entry.allowedOrigins = out
	return syswin32.HRESULT_S_OK
}

func comSchemeGetHasAuthorityComponent(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	entry := LookupCustomScheme(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	entry.HasAuthorityCalls.Add(1)
	var v int32
	if entry.hasAuthority {
		v = 1
	}
	*(*int32)(syswin32.PtrFromUintptr(outVal)) = v
	return syswin32.HRESULT_S_OK
}

func comSchemePutHasAuthorityComponent(this, val uintptr) uintptr {
	entry := LookupCustomScheme(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	entry.hasAuthority = val != 0
	return syswin32.HRESULT_S_OK
}

// --- ICoreWebView2EnvironmentOptions + ICoreWebView2EnvironmentOptions4 Dual COM Object ---

func NewEnvOptionsCOM(schemes []string, additionalArgs, targetVersion string) uintptr {
	initCOMVtables()
	id := comNextID.Add(1)
	raw := syswin32.CoTaskMemAlloc(unsafe.Sizeof(unmanagedDualCOMStub{}))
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
		regs = append(regs, NewCustomSchemeRegistrationCOM(s, normalized...))
	}

	resolvedTargetVersion := strings.TrimSpace(targetVersion)
	if !IsFourPartVersion(resolvedTargetVersion) {
		resolvedTargetVersion = DefaultTargetCompatibleBrowserVersion
	}

	entry := &EnvOptionsEntry{
		stubPtr:             raw,
		additionalArgs:      additionalArgs,
		targetVersion:       resolvedTargetVersion,
		SchemeRegistrations: regs,
	}
	entry.refCount.Store(1)

	comObjMu.Lock()
	comEnvOptions[id] = entry
	comObjMu.Unlock()
	return uintptr(raw)
}

func LookupEnvOptionsPrimary(this uintptr) *EnvOptionsEntry {
	if this == 0 {
		return nil
	}
	stub := (*unmanagedDualCOMStub)(syswin32.PtrFromUintptr(this))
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
		return syswin32.HRESULT_E_POINTER
	}
	ppv := (*uintptr)(syswin32.PtrFromUintptr(ppvObject))
	*ppv = 0
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil || riid == 0 {
		return syswin32.HRESULT_E_NOINTERFACE
	}
	iid := *(*syswin32.GUID)(syswin32.PtrFromUintptr(riid))
	switch {
	case iid.Equal(syswin32.IIDUnknown), iid.Equal(IIDCoreWebView2EnvironmentOptions):
		*ppv = this
		entry.refCount.Add(1)
		return syswin32.HRESULT_S_OK
	case iid.Equal(IIDCoreWebView2EnvironmentOptions4):
		*ppv = secondaryAddrFromPrimary(this)
		entry.refCount.Add(1)
		return syswin32.HRESULT_S_OK
	default:
		return syswin32.HRESULT_E_NOINTERFACE
	}
}

func comEnvOptAddRef(this uintptr) uintptr {
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil {
		return 0
	}
	return uintptr(entry.refCount.Add(1))
}

func comEnvOptRelease(this uintptr) uintptr {
	if this == 0 {
		return 0
	}
	stub := (*unmanagedDualCOMStub)(syswin32.PtrFromUintptr(this))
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
		for _, regPtr := range entry.SchemeRegistrations {
			syswin32.ComRelease(syswin32.PtrFromUintptr(regPtr))
		}
		syswin32.CoTaskMemFree(entry.stubPtr)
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
		return syswin32.HRESULT_E_POINTER
	}
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	if entry.additionalArgs == "" {
		*(**uint16)(syswin32.PtrFromUintptr(outVal)) = nil
		return syswin32.HRESULT_S_OK
	}
	*(**uint16)(syswin32.PtrFromUintptr(outVal)) = syswin32.CoTaskMemAllocUTF16(entry.additionalArgs)
	return syswin32.HRESULT_S_OK
}

func comEnvOptPutAdditionalArgs(this, val uintptr) uintptr {
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	if val != 0 {
		entry.additionalArgs = syswin32.UTF16PtrToString((*uint16)(syswin32.PtrFromUintptr(val)))
	} else {
		entry.additionalArgs = ""
	}
	return syswin32.HRESULT_S_OK
}

func comEnvOptGetLanguage(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	if entry.language == "" {
		*(**uint16)(syswin32.PtrFromUintptr(outVal)) = nil
		return syswin32.HRESULT_S_OK
	}
	*(**uint16)(syswin32.PtrFromUintptr(outVal)) = syswin32.CoTaskMemAllocUTF16(entry.language)
	return syswin32.HRESULT_S_OK
}

func comEnvOptPutLanguage(this, val uintptr) uintptr {
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	if val != 0 {
		entry.language = syswin32.UTF16PtrToString((*uint16)(syswin32.PtrFromUintptr(val)))
	} else {
		entry.language = ""
	}
	return syswin32.HRESULT_S_OK
}

func comEnvOptGetTargetVersion(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	ver := entry.targetVersion
	if !IsFourPartVersion(ver) {
		ver = DefaultTargetCompatibleBrowserVersion
	}
	*(**uint16)(syswin32.PtrFromUintptr(outVal)) = syswin32.CoTaskMemAllocUTF16(ver)
	return syswin32.HRESULT_S_OK
}

func comEnvOptPutTargetVersion(this, val uintptr) uintptr {
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	if val != 0 {
		entry.targetVersion = syswin32.UTF16PtrToString((*uint16)(syswin32.PtrFromUintptr(val)))
	} else {
		entry.targetVersion = ""
	}
	return syswin32.HRESULT_S_OK
}

func comEnvOptGetAllowSSO(this, outVal uintptr) uintptr {
	if outVal == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	var v int32
	if entry.allowSSO {
		v = 1
	}
	*(*int32)(syswin32.PtrFromUintptr(outVal)) = v
	return syswin32.HRESULT_S_OK
}

func comEnvOptPutAllowSSO(this, val uintptr) uintptr {
	entry := LookupEnvOptionsPrimary(this)
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	entry.allowSSO = val != 0
	return syswin32.HRESULT_S_OK
}

func comEnvOpt4GetCustomSchemes(thisSecondary, outCount, outRegs uintptr) uintptr {
	if outCount == 0 || outRegs == 0 {
		return syswin32.HRESULT_E_POINTER
	}
	entry := LookupEnvOptionsPrimary(primaryAddrFromSecondary(thisSecondary))
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	entry.CustomSchemeQueries.Add(1)
	n := len(entry.SchemeRegistrations)
	*(*uint32)(syswin32.PtrFromUintptr(outCount)) = uint32(n)
	if n == 0 {
		*(*uintptr)(syswin32.PtrFromUintptr(outRegs)) = 0
		return syswin32.HRESULT_S_OK
	}
	arrRaw := syswin32.CoTaskMemAlloc(uintptr(n) * unsafe.Sizeof(uintptr(0)))
	arr := unsafe.Slice((*uintptr)(arrRaw), n)
	for i, regPtr := range entry.SchemeRegistrations {
		syswin32.ComAddRef(syswin32.PtrFromUintptr(regPtr))
		arr[i] = regPtr
	}
	*(*uintptr)(syswin32.PtrFromUintptr(outRegs)) = uintptr(arrRaw)
	return syswin32.HRESULT_S_OK
}

func comEnvOpt4SetCustomSchemes(thisSecondary, count, regs uintptr) uintptr {
	entry := LookupEnvOptionsPrimary(primaryAddrFromSecondary(thisSecondary))
	if entry == nil {
		return syswin32.HRESULT_E_FAIL
	}
	for _, old := range entry.SchemeRegistrations {
		syswin32.ComRelease(syswin32.PtrFromUintptr(old))
	}
	entry.SchemeRegistrations = nil

	n := int(uint32(count))
	if n == 0 || regs == 0 {
		return syswin32.HRESULT_S_OK
	}
	src := unsafe.Slice((*uintptr)(syswin32.PtrFromUintptr(regs)), n)
	entry.SchemeRegistrations = make([]uintptr, 0, n)
	for _, p := range src {
		if p != 0 {
			syswin32.ComAddRef(syswin32.PtrFromUintptr(p))
			entry.SchemeRegistrations = append(entry.SchemeRegistrations, p)
		}
	}
	return syswin32.HRESULT_S_OK
}

func CreateDCompositionDevice() (*IDCompositionDevice, error) {
	if err := syswin32.ProcDCompositionCreateDevice.Find(); err != nil {
		return nil, fmt.Errorf("dcomp.dll DCompositionCreateDevice unavailable: %w", err)
	}
	iid := IIDDCompositionDevice
	var dev *IDCompositionDevice
	hr, _, _ := syswin32.ProcDCompositionCreateDevice.Call(
		0, // nullptr DXGI device -> system default desktop composition device
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&dev)),
	)
	if !syswin32.SucceededHRESULT(hr) || dev == nil {
		return nil, fmt.Errorf("DCompositionCreateDevice failed: HRESULT 0x%08x", uint32(hr))
	}
	return dev, nil
}
