// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/app.rs.

package tauri

import (
	"errors"
	"log/slog"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/trayicon"
)

type AppHandle struct {
	managerRef
	core   *AppManager
	handle rt.RuntimeHandle
}

type App struct {
	managerRef
	*appLoop
}

type appLoop struct {
	runtime                 rt.Runtime
	ranSetup, finishing     bool
	iterating, closePending bool
	setupHook               func(*App) error
	setupErr                error
	configured              func(*App, *tauriutils.WindowConfig) (*WebviewWindow, error)
}

type RunEvent struct{ Runtime rt.RunEvent }
type WindowEvent = rt.WindowEvent
type WebviewEvent = rt.WebviewEvent
type InvokeHandler = ipc.InvokeHandler
type RunCallback func(*AppHandle, RunEvent)

const RestartExitCode int32 = math.MaxInt32

func (e RunEvent) PreventExit() error {
	if x, ok := e.Runtime.(rt.RunEventExitRequested); ok && (x.Code == nil || *x.Code != RestartExitCode) {
		return x.Tx.Send(rt.ExitRequestedEventActionPrevent)
	}
	return nil
}

func (e RunEvent) PreventClose() error {
	if x, ok := e.Runtime.(rt.RunEventWindowEvent); ok {
		if c, ok := x.Event.(rt.WindowEventCloseRequested); ok {
			return c.SignalTx.Send(true)
		}
	}
	return nil
}

type applicationOptions struct {
	defaultMenu     bool
	factory         rt.RuntimeType
	setup           func(*App) error
	plugins         pluginStore
	state           *StateManager
	anyThread, tray bool
	activate        bool
	filter          rt.DeviceEventFilter
	menu            func(*AppHandle) (*Menu, error)
	core            []func() (*Plugin, error)
	configured      func(*App, *tauriutils.WindowConfig) (*WebviewWindow, error)
	hooks           appHooks
}

type appHooks struct {
	extensionHooks
	async        map[string]AsyncProtocol
	invokeKey    string
	menu         []func(*AppHandle, MenuEvent)
	tray         []func(*AppHandle, TrayIconEvent)
	page         func(*Webview, PageLoadPayload)
	permission   func(*Webview, rt.PermissionKind) rt.PermissionResponse
	terminated   func(*Webview)
	windows      []func(*Window, WindowEvent)
	views        []func(*Webview, WebviewEvent)
	protocols    map[string]rt.UriSchemeProtocolHandler
	invoke       InvokeHandler
	interceptor  ipc.ChannelInterceptorFn
	script       string
	scriptSuffix string
	customInvoke bool
}

type Builder struct {
	owner *atomic.Pointer[applicationOptions]
}

var errMoved = errors.New("tauri: builder or runtime already consumed")

func own(o *applicationOptions) *Builder {
	b := &Builder{new(atomic.Pointer[applicationOptions])}
	b.owner.Store(o)
	return b
}

func NewBuilder(factory rt.RuntimeType) *Builder {
	key := generateInvokeKey()
	return own(&applicationOptions{
		defaultMenu: true, factory: factory, state: NewStateManager(), activate: true,
		filter: rt.DefaultDeviceEventFilter(), configured: buildConfiguredWindow,
		setup: func(*App) error { return nil },
		hooks: appHooks{
			protocols: map[string]rt.UriSchemeProtocolHandler{},
			invoke:    func(ipc.Invoke) bool { return false },
			invokeKey: key, script: defaultInvokeScript(key),
		},
	})
}

func (b *Builder) take() (*applicationOptions, error) {
	if b != nil && b.owner != nil {
		if o := b.owner.Swap(nil); o != nil {
			return o, nil
		}
	}
	return nil, errMoved
}

func (b *Builder) Close() { _, _ = b.take() }
func (b *Builder) with(f func(*applicationOptions)) (*Builder, error) {
	o, e := b.take()
	if e != nil {
		return nil, e
	}
	f(o)
	return own(o), nil
}

func (b *Builder) Setup(f func(*App) error) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.setup = f })
}

func (b *Builder) Plugin(p *Plugin) (*Builder, error) {
	return b.with(func(o *applicationOptions) { v := copyPlugin(p); o.plugins.replace(v.Name, &v) })
}

func (b *Builder) InvokeHandler(f InvokeHandler) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.invoke = f })
}

func (b *Builder) OnPageLoad(f func(*Webview, PageLoadPayload)) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.page = f })
}

func (b *Builder) OnPermissionRequest(f func(*Webview, rt.PermissionKind) rt.PermissionResponse) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.permission = f })
}

func (b *Builder) OnWindowEvent(f func(*Window, WindowEvent)) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.windows = append(o.hooks.windows, f) })
}

func (b *Builder) OnWebviewEvent(f func(*Webview, WebviewEvent)) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.views = append(o.hooks.views, f) })
}

func (b *Builder) RegisterURISchemeProtocol(name string, f rt.UriSchemeProtocolHandler) (*Builder, error) {
	return b.with(func(o *applicationOptions) { delete(o.hooks.async, name); o.hooks.protocols[name] = f })
}

func (b *Builder) AnyThread() (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.anyThread = true })
}

func (b *Builder) Menu(f func(*AppHandle) (*Menu, error)) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.menu = f })
}

func (b *Builder) DeviceEventFilter(v rt.DeviceEventFilter) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.filter = v })
}

func BuilderManage[T any](b *Builder, v T) (*Builder, error) {
	o, e := b.take()
	if e != nil {
		return nil, e
	}
	if !SetState(o.state, v) {
		return nil, errors.New("state already managed")
	}
	return own(o), nil
}

func (b *Builder) Build(ctx *Context) (*App, error) {
	o, e := b.take()
	if e != nil {
		return nil, e
	}
	if ctx == nil || o.factory == nil {
		return nil, errors.New("tauri: missing context or runtime factory")
	}
	m, e := newAppManager(ctx, o)
	if e != nil {
		return nil, e
	}
	ctx = m.context
	// A configured icon requires the tray feature even without a listener.
	o.tray = o.tray || ctx.Config.App.TrayIcon != nil
	if mode := ctx.Config.Bundle.Windows.WebviewInstallMode; runtime.GOOS == "windows" && mode.Type == "fixedRuntime" {
		if exe, e := tauriutils.CurrentExe(); e == nil {
			if folder, ok := besideExe(exe, mode.Path); ok {
				if e = os.Setenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", folder); e != nil {
					return nil, e
				}
			}
		}
	}
	if e = configureAssetMedia(ctx); e != nil {
		return nil, e
	}
	args := rt.RuntimeInitArgs{
		ShouldTerminate: ctx.ShouldTerminate,
		Devtools:        ctx.Devtools,
		ZeroExitStatus:  coreBefore(ctx.TauriDependencies["tauri/tauri-runtime-wry"], 12),
		MonitorLayout:   monitorLayout(runtime.GOOS, ctx.TauriDependencies["tauri/tauri-runtime-wry"]),
	}
	if runtime.GOOS == "windows" {
		args.MsgHook = func(msg uintptr) bool {
			m.Menu.mu.Lock()
			var menus []*Menu
			for _, v := range m.Menu.stash {
				menus = append(menus, cloneMenu(v))
			}
			m.Menu.mu.Unlock()
			defer func() {
				for _, v := range menus {
					closeMenu(v)
				}
			}()
			for _, v := range menus {
				native, ok := any(v).(interface{ haccel() uintptr })
				if !ok || ctx.TranslateAccelerator == nil {
					panic(MissingSliceError{"menu accelerator translation"})
				}
				if ctx.TranslateAccelerator(msg, native.haccel()) {
					return true
				}
			}
			return false
		}
	}
	if runtime.GOOS == "linux" && ctx.Config.App.EnableGTKAppID {
		id := ctx.Config.Identifier
		args.AppID = &id
	}
	create := o.factory.New
	if o.anyThread {
		create = o.factory.NewAnyThread
	}
	r, e := create(args)
	if e != nil {
		return nil, e
	}
	success := false
	defer func() {
		if !success {
			r.Close()
		}
	}()
	if runtime.GOOS == "darwin" {
		r.SetActivateIgnoringOtherApps(o.activate)
	}
	if !mobileOS && o.core == nil {
		proxy := r.CreateProxy()
		muda.SetMenuEventHandler(func(e muda.MenuEvent) { _ = proxy.SendEvent(MenuEvent{ID: e.ID().String()}) })
		conv, ok := any(TrayIconEvent{}).(interface {
			fromNative(trayicon.TrayIconEvent) TrayIconEvent
		})
		if !ok {
			return nil, MissingSliceError{"tray/mod.rs native events"}
		}
		trayProxy := r.CreateProxy()
		trayicon.SetTrayIconEventHandler(func(e trayicon.TrayIconEvent) { _ = trayProxy.SendEvent(conv.fromNative(e)) })
	}
	r.SetDeviceEventFilter(o.filter)
	h := &AppHandle{core: m, handle: r.Handle()}
	h.managerRef = managerRef{app: h, table: resources.NewTable(), target: event.TargetOfApp()}
	for name, p := range o.hooks.async {
		m.protocols[name] = p.bind(h)
	}
	defer func() {
		if !success {
			h.releaseWindowMenus()
			h.CleanupBeforeExit()
		}
	}()
	a := &App{h.managerRef, &appLoop{runtime: r, setupHook: o.setup, configured: o.configured}}
	if o.core == nil {
		webview := func() (*Plugin, error) { return webviewPluginWithDevtools(ctx.Devtools) }
		images := func() (*Plugin, error) { return imagePluginWithDecoder(ctx.ImageDecoder) }
		o.core = []func() (*Plugin, error){pathPlugin, m.eventPlugin, windowPlugin, webview, appPlugin, resourcesPlugin, images}
		if runtime.GOOS != "ios" && runtime.GOOS != "android" {
			o.core = append(o.core, menuPlugin)
			if !ctx.DisableTray {
				o.core = append(o.core, trayPlugin)
			}
		}
	}
	for _, makePlugin := range o.core {
		p, e := makePlugin()
		if e != nil {
			return nil, e
		}
		if e = h.Plugin(p); e != nil {
			return nil, e
		}
	}
	if runtime.GOOS == "darwin" && o.menu == nil && o.defaultMenu {
		o.menu = ctx.DefaultMenu
		if o.menu == nil {
			return nil, MissingSliceError{"menu/mod.rs default menu"}
		}
	}
	if o.menu != nil {
		menu, e := o.menu(h)
		if e != nil {
			return nil, e
		}
		m.Menu.insert(menu)
		m.Menu.menu = menu
		if runtime.GOOS == "darwin" {
			if x, ok := any(menu).(interface{ initForApp() error }); ok {
				if e := x.initForApp(); e != nil {
					return nil, e
				}
			} else {
				return nil, MissingSliceError{"menu/mod.rs initForApp"}
			}
		}
	}
	Manage(a, tauriutils.Env{ArgsOS: slices.Clone(os.Args), AppImage: os.Getenv("APPIMAGE"), AppDir: os.Getenv("APPDIR")})
	Manage(a, Scopes{AllowDrop: ctx.AllowDrop})
	if !Manage(a, m.channels) {
		m.channels = *ManagedState[*ipc.ChannelDataIpcQueue](a).Get()
	}
	if e = h.Plugin(&Plugin{Name: ipc.ChannelPluginName, ExtendAPI: func(i ipc.Invoke) bool {
		if i.Message.Command() != "fetch" {
			return false
		}
		v, e := ipc.Fetch(i.Message.Webview(), i.Message.Headers(), m.channels)
		if e != nil {
			_ = i.Resolver.Reject(e)
		} else {
			_ = i.Resolver.Resolve(v)
		}
		return true
	}}); e != nil {
		return nil, e
	}
	if o.tray && ctx.Config.App.TrayIcon != nil {
		if ctx.BuildTray == nil {
			return nil, MissingSliceError{"tray/mod.rs configured tray"}
		}
		if e := ctx.BuildTray(h, ctx.Config.App.TrayIcon); e != nil {
			return nil, e
		}
	}
	for _, p := range m.plugins.snapshot() {
		if !m.plugins.registered(p) {
			continue
		}
		if e = p.initialize(h); e != nil {
			return nil, e
		}
	}
	success = true
	return a, nil
}

// besideExe is exe_dir.join(path) of Windows, where exe keeps the verbatim prefix of its canonical form.
func besideExe(exe, path string) (string, bool) {
	dir, ok := rustpath.Windows.Parent(exe)
	return rustpath.Windows.Join(dir, path), ok
}

func (h *AppHandle) RuntimeHandle() rt.RuntimeHandle { return h.handle }
func (h *AppHandle) RuntimeType() rt.RuntimeType     { return h.core.factory }
func (h *AppHandle) RunOnMainThread(f func()) error  { return h.handle.RunOnMainThread(f) }
func (h *AppHandle) Authority() *ipc.RuntimeAuthority {
	if h == nil || h.core == nil || h.core.context == nil {
		return nil
	}
	return h.core.context.Authority
}
func (h *AppHandle) Plugin(p *Plugin) error {
	v := copyPlugin(p)
	if e := v.initialize(h); e != nil {
		v.drop(h)
		return e
	}
	h.core.plugins.replace(v.Name, &v).drop(h)
	return nil
}

func (h *AppHandle) Exit(code int32) error {
	if e := h.handle.RequestExit(code); e != nil {
		if h.core.context.ExitReturns {
			return e
		}
		slog.Error("failed to exit", "error", e)
		h.CleanupBeforeExit()
		os.Exit(int(code))
	}
	return nil
}

// The first queued restart chooses how the process will be relaunched,
// as with the restart_on_exit OnceLock in Tauri 2.13.
type restartRequest struct{ terminate bool }

func (h *AppHandle) restartNow(terminate bool) error {
	h.CleanupBeforeExit()
	if terminate && h.core.context.RestartAndExit != nil {
		h.core.context.RestartAndExit(*h.Env())
		return nil
	}
	if h.core.context.RestartProcess == nil {
		return MissingSliceError{"process.rs restart"}
	}
	return h.core.context.RestartProcess()
}

func (h *AppHandle) RequestRestart() error {
	return h.requestRestart(false)
}

func (h *AppHandle) requestRestart(terminate bool) error {
	h.core.restart.CompareAndSwap(nil, &restartRequest{terminate: terminate})
	if e := h.handle.RequestExit(RestartExitCode); e != nil {
		if h.core.context.ExitReturns && !terminate {
			return e
		}
		return h.restartNow(terminate)
	}
	return nil
}

func (h *AppHandle) Restart() error {
	if h.core.context.ExitReturns && h.core.context.RestartAndExit == nil {
		return h.RequestRestart()
	}
	if h.core.context.MainThread == nil {
		return MissingSliceError{"runtime main thread probe"}
	}
	if h.core.context.MainThread() {
		return h.restartNow(true)
	}
	if e := h.requestRestart(true); e != nil {
		return e
	}
	select {}
}

// CleanupBeforeExit uses CloseAll to release the Go owners. In Rust,
// clearing a table drops its entries without calling Resource::close.
func (r managerRef) CleanupBeforeExit() {
	m := r.manager()
	m.Tray.mu.Lock()
	m.Tray.icons = nil
	m.Tray.mu.Unlock()
	batched := coreAtLeast13(m.context.TauriCrateVersion)
	var pending []resources.Resource
	clearTable := func(table *resources.ResourceTable) {
		if batched {
			pending = append(pending, table.TakeAll()...)
		} else {
			table.CloseAll()
		}
	}
	clearTable(r.app.table)
	if !batched {
		m.Menu.clear()
	}
	for _, w := range m.Windows() {
		clearTable(w.table)
		if runtime.GOOS == "windows" {
			_ = w.Dispatcher().Hide()
		}
	}
	for _, v := range m.Webviews() {
		clearTable(v.table)
	}
	if batched {
		// Tauri 2.13 detaches every table before dropping anything.
		// A tray release can need the main thread while a callback on
		// that thread consults one of the other tables.
		defer r.app.finishMainThreadReleases()
		defer m.Menu.clear()
		resources.CloseResources(pending)
	}
}

// ReleaseOnMainThread is immediate on the main thread. On other threads
// the runtime executes even the releases pending when the event loop ends.
// An ordinary task could be discarded at shutdown, stranding the caller.
func (h *AppHandle) finishMainThreadReleases() {
	if h.handle == nil {
		return
	}
	done := make(chan struct{})
	if err := h.handle.ReleaseOnMainThread(func() { close(done) }); err == nil {
		<-done
	}
}

// Some windows never receive Destroyed before the event loop exits.
// Drop their private menu handles while the native dispatcher is still
// available. A standalone CleanupBeforeExit can leave the app running
// and must not mark its windows as closed.
func (r managerRef) releaseWindowMenus() {
	for _, w := range r.manager().Windows() {
		w.releaseMenu()
	}
}

func (a *App) Close() {
	if a.iterating {
		a.closePending = true
		return
	}
	if a.runtime != nil {
		r := a.runtime
		a.runtime = nil
		a.releaseWindowMenus()
		a.CleanupBeforeExit()
		defer a.manager().jobs.end()
		r.Close()
	}
}

func (a *App) setup() error {
	a.ranSetup = true
	ctx := a.manager().context
	for i := range ctx.Config.App.Windows {
		cfg := &ctx.Config.App.Windows[i]
		if cfg.Create && !ctx.HostCreatesWindows {
			if _, e := a.configured(a, cfg); e != nil {
				return e
			}
		}
	}
	if f := ctx.SetupAssets; f != nil {
		if e := f(a); e != nil {
			return e
		}
	}
	if f := a.setupHook; f != nil {
		a.setupHook = nil
		if e := f(a); e != nil {
			return &Error{Kind: ErrKindSetup, Cause: SetupError{Err: e}}
		}
	}
	return nil
}

// SetupError is why RunReturn panicked, if the setup failed in it.
func (a *App) SetupError() error { return a.setupErr }

func (a *App) dispatch(x rt.RunEvent, cb RunCallback) {
	m := a.manager()
	switch v := x.(type) {
	case rt.RunEventReady:
		if ctx := m.context; runtime.GOOS == "darwin" && ctx.Dev && ctx.AppIcon != nil {
			if ctx.SetAppIcon == nil {
				panic(MissingSliceError{"macOS application icon"})
			}
			if e := ctx.SetAppIcon(ctx.AppIcon); e != nil {
				panic(e)
			}
		}
	case rt.RunEventWindowEvent:
		if _, ok := v.Event.(rt.WindowEventDestroyed); ok {
			m.OnWindowClose(v.Label)
		}
	case rt.RunEventUserEvent:
		switch u := v.Event.(type) {
		case MenuEvent:
			m.Menu.dispatch(a.app, u)
		case TrayIconEvent:
			m.Tray.dispatch(a.app, u)
		}
	}
	e := RunEvent{x}
	for _, p := range m.plugins.snapshot() {
		if !m.plugins.registered(p) {
			continue
		}
		if p.OnEvent != nil {
			p.OnEvent(a.app, e)
		}
	}
	if cb != nil {
		cb(a.app, e)
	}
}

func (a *App) runCallback(cb RunCallback) func(rt.RunEvent) {
	return func(x rt.RunEvent) {
		switch v := x.(type) {
		case rt.RunEventReady:
			if e := a.setup(); e != nil {
				a.setupErr = e
				panic("Failed to setup app: " + e.Error())
			}
		case rt.RunEventExitRequested:
			if runtime.GOOS == "android" {
				if v.Code == nil && a.finishing {
					return
				}
				if v.Code != nil && *v.Code != RestartExitCode && len(a.Windows()) > 0 {
					tx, rx := rt.NewChannel[rt.ExitRequestedEventAction]()
					defer rx.Close()
					a.dispatch(rt.RunEventExitRequested{Code: v.Code, Tx: tx}, cb)
					if _, prevent := rx.TryRecv(); !prevent {
						f := a.manager().context.FinishActivity
						if f == nil {
							slog.Error("missing Android finish activity hook")
							return
						}
						if err := f(); err != nil {
							slog.Error("failed to finish the activity", "error", err)
							return
						}
						a.finishing = true
					}
					_ = v.Tx.Send(rt.ExitRequestedEventActionPrevent)
					return
				}
			}
		case rt.RunEventExit:
			a.dispatch(x, cb)
			a.releaseWindowMenus()
			if pending := a.manager().restart.Load(); pending != nil {
				if e := a.app.restartNow(pending.terminate); e != nil {
					panic(e)
				}
			} else {
				a.CleanupBeforeExit()
			}
			return
		}
		a.dispatch(x, cb)
	}
}

func (a *App) RunIteration(cb RunCallback) error {
	if a.runtime == nil || a.iterating {
		return errMoved
	}
	// Rust borrows the app for the entire turn. Defer a reentrant Close.
	a.iterating = true
	defer func() {
		a.iterating = false
		if a.closePending {
			a.Close()
		}
	}()
	if !a.ranSetup {
		if e := a.setup(); e != nil {
			panic("Failed to setup app: " + e.Error())
		}
	}
	return a.runtime.RunIteration(func(x rt.RunEvent) { a.dispatch(x, cb) })
}

func (a *App) RunReturn(cb RunCallback) (int32, error) {
	if a.runtime == nil || a.iterating {
		return 0, errMoved
	}
	r := a.runtime
	a.runtime = nil
	defer a.manager().jobs.end()
	return r.RunReturn(a.runCallback(cb))
}

func (a *App) Run(cb RunCallback) error {
	if a.runtime == nil || a.iterating {
		return errMoved
	}
	r := a.runtime
	a.runtime = nil
	defer a.manager().jobs.end()
	return r.Run(a.runCallback(cb))
}

func (b *Builder) InvokeSystem(script string) (*Builder, error) {
	return b.with(func(o *applicationOptions) {
		o.hooks.customInvoke = true
		o.hooks.scriptSuffix = ""
		o.hooks.script = strings.ReplaceAll(script, "__INVOKE_KEY__", `"`+o.hooks.invokeKey+`"`)
	})
}

func (b *Builder) AppendInvokeInitializationScript(script string) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.scriptSuffix += script })
}

func (b *Builder) ChannelInterceptor(f ipc.ChannelInterceptorFn) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.interceptor = f })
}

func (b *Builder) OnWebContentProcessTerminate(f func(*Webview)) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.terminated = f })
}

func (b *Builder) ActivateIgnoringOtherApps(v bool) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.activate = v })
}

func (b *Builder) OnMenuEvent(f func(*AppHandle, MenuEvent)) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.menu = append(o.hooks.menu, f) })
}

func (b *Builder) OnTrayIconEvent(f func(*AppHandle, TrayIconEvent)) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.tray = true; o.hooks.tray = append(o.hooks.tray, f) })
}

func (b *Builder) Run(c *Context) error {
	a, e := b.Build(c)
	if e != nil {
		return e
	}
	return a.Run(nil)
}

func (a *App) Handle() *AppHandle                { return a.app }
func (a *App) RunOnMainThread(f func()) error    { return a.app.RunOnMainThread(f) }
func (h *AppHandle) DisplayHandle() (any, error) { return h.handle.DisplayHandle() }
func (a *App) DisplayHandle() (any, error)       { return a.app.DisplayHandle() }
func (a *App) PrimaryMonitor() (*rt.Monitor, error) {
	if a.runtime == nil {
		return a.app.PrimaryMonitor()
	}
	return a.runtime.PrimaryMonitor(), nil
}
func (a *App) MonitorFromPoint(x, y float64) (*rt.Monitor, error) {
	if a.runtime == nil {
		return a.app.MonitorFromPoint(x, y)
	}
	return a.runtime.MonitorFromPoint(x, y), nil
}

func (a *App) AvailableMonitors() ([]rt.Monitor, error) {
	if a.runtime == nil {
		return a.app.AvailableMonitors()
	}
	return a.runtime.AvailableMonitors(), nil
}
func (a *App) CursorPosition() (dpi.PhysicalPositionF64, error) {
	if a.runtime == nil {
		return a.app.CursorPosition()
	}
	return a.runtime.CursorPosition()
}
func (h *AppHandle) PrimaryMonitor() (*rt.Monitor, error) { return h.handle.PrimaryMonitor() }
func (h *AppHandle) MonitorFromPoint(x, y float64) (*rt.Monitor, error) {
	return h.handle.MonitorFromPoint(x, y)
}

func (h *AppHandle) AvailableMonitors() ([]rt.Monitor, error) { return h.handle.AvailableMonitors() }
func (h *AppHandle) CursorPosition() (dpi.PhysicalPositionF64, error) {
	return h.handle.CursorPosition()
}

func (h *AppHandle) SetActivationPolicy(v rt.ActivationPolicy) error {
	return h.handle.SetActivationPolicy(v)
}

func (h *AppHandle) SetDockVisibility(v bool) error { return h.handle.SetDockVisibility(v) }
func (h *AppHandle) SetTheme(v *tauriutils.Theme) {
	h.applyMenuTheme(v)
	h.handle.SetTheme(v)
}
func (h *AppHandle) applyMenuTheme(v *tauriutils.Theme) {
	if windowGOOS != "windows" {
		return
	}
	// The theme is a Copy in Tauri. A caller can reuse its pointer while the
	// window still has a queued menu update.
	if v != nil {
		value := *v
		v = &value
	}
	for _, w := range h.Windows() {
		menu := w.Menu()
		if menu == nil {
			continue
		}
		// The Window still owns its handle. Resolve it on the main thread and
		// release the cloned menu even if the loop drops the queued change.
		_ = h.core.jobs.run(h.RunOnMainThread, func() {
			menu.setThemeForWindowNative(w, v)
		}, func() { closeMenu(menu) })
	}
}

func (h *AppHandle) Show() error                                 { return h.handle.Show() }
func (h *AppHandle) Hide() error                                 { return h.handle.Hide() }
func (h *AppHandle) SetDeviceEventFilter(v rt.DeviceEventFilter) { h.handle.SetDeviceEventFilter(v) }
func (a *App) SetActivationPolicy(v rt.ActivationPolicy) {
	if a.runtime == nil {
		_ = a.app.SetActivationPolicy(v)
		return
	}
	a.runtime.SetActivationPolicy(v)
}
func (a *App) SetDockVisibility(v bool) {
	if a.runtime == nil {
		_ = a.app.SetDockVisibility(v)
		return
	}
	a.runtime.SetDockVisibility(v)
}
func (a *App) SetTheme(v *tauriutils.Theme) {
	if a.runtime == nil {
		a.app.SetTheme(v)
		return
	}
	a.app.applyMenuTheme(v)
	a.runtime.SetTheme(v)
}
func (a *App) Show() error {
	r := managerRuntime(a)
	if r.loop == nil {
		return r.handle.Show()
	}
	r.loop.Show()
	return nil
}
func (a *App) Hide() error {
	r := managerRuntime(a)
	if r.loop == nil {
		return r.handle.Hide()
	}
	r.loop.Hide()
	return nil
}
func (a *App) SetDeviceEventFilter(v rt.DeviceEventFilter) {
	// The Rust unwrap panics after Run consumes the runtime. The handle
	// still owns a route to the same loop throughout setup.
	if a.runtime == nil {
		a.app.SetDeviceEventFilter(v)
		return
	}
	a.runtime.SetDeviceEventFilter(v)
}

type AssetResolver struct{ m *AppManager }

func (r managerRef) AssetResolver() AssetResolver { return AssetResolver{r.manager()} }
func (r AssetResolver) Iter() []tauriutils.AssetEntry {
	if r.m.context.Assets == nil {
		return nil
	}
	return r.m.context.Assets.Iter()
}

func (r AssetResolver) Get(path string) *protocol.TauriAsset {
	https := true
	for _, w := range r.m.Webviews() {
		if !w.https {
			https = false
			break
		}
	}
	return r.GetForScheme(path, https)
}

func (r AssetResolver) GetForScheme(path string, https bool) *protocol.TauriAsset {
	ctx := r.m.context
	if d := ctx.Config.Build.FrontendDist; ctx.Dev && ctx.Config.Build.DevURL != nil && d != nil && d.Kind == tauriutils.FrontendDistDirectory {
		root := d.Directory
		if ctx.ConfigParent != nil && !filepath.IsAbs(root) {
			root = filepath.Join(*ctx.ConfigParent, root)
		}
		// Security: confine dev assets to the configured directory, including through links.
		fs, e := os.OpenRoot(root)
		if e != nil {
			return nil
		}
		defer fs.Close()
		data, e := fs.ReadFile(strings.TrimLeft(path, "/"))
		if e != nil {
			return nil
		}
		return &protocol.TauriAsset{Bytes: data, MimeType: r.m.assetMime.Parse(data, path)}
	}
	v, e := r.m.GetAsset(path, https)
	if e != nil {
		return nil
	}
	return &v
}

func (a *App) InvokeKey() string                               { return a.app.InvokeKey() }
func (a *App) SetMenu(v *Menu) (*Menu, error)                  { return a.app.SetMenu(v) }
func (a *App) RemoveMenu() (*Menu, error)                      { return a.app.RemoveMenu() }
func (r managerRef) OnMenuEvent(f func(*AppHandle, MenuEvent)) { r.manager().Menu.OnMenuEvent(f) }
func (r managerRef) OnTrayIconEvent(f func(*AppHandle, TrayIconEvent)) {
	r.manager().Tray.OnTrayIconEvent(f)
}

// The Windows runtime searches the default data directory and every
// custom data directory used since launch, even after its view closes.
func (h *AppHandle) profileDataDirectories() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	h.core.mu.RLock()
	dirs := slices.Collect(maps.Keys(h.core.profileDirs))
	h.core.mu.RUnlock()
	if dir, err := h.Path().AppLocalDataDir(); err == nil {
		dirs = append(dirs, dir)
	}
	return dirs
}

// Start a data store operation on the main thread. Its completion arrives
// independently. A posted task dropped during shutdown must also answer.
func (h *AppHandle) startProfileOperation(start func() error, fail func(error)) error {
	started := false
	return h.core.jobs.run(h.RunOnMainThread, func() {
		started = true
		if e := start(); e != nil {
			fail(e)
		}
	}, func() {
		if !started {
			fail(rt.FailedToReceiveMessageError{})
		}
	})
}

func (h *AppHandle) FetchDataStoreIdentifiers(done func([][16]byte, error)) error {
	return h.fetchIdentifiers(h.handle.FetchDataStoreIdentifiers, done)
}

func (h *AppHandle) FetchProfileIdentifiers(done func([][16]byte, error)) error {
	dirs := h.profileDataDirectories()
	return h.fetchIdentifiers(func(cb func([][16]byte)) error {
		return h.handle.FetchProfileIdentifiers(dirs, cb)
	}, done)
}

func (h *AppHandle) fetchIdentifiers(fetch func(func([][16]byte)) error, done func([][16]byte, error)) error {
	if done == nil {
		return rt.InvalidArgumentError{What: "the callback is nil"}
	}
	var once sync.Once
	send := func(ids [][16]byte, e error) {
		once.Do(func() {
			if ids == nil && e == nil {
				ids = [][16]byte{}
			}
			done(ids, e)
		})
	}
	return h.startProfileOperation(func() error {
		return fetch(func(ids [][16]byte) { send(ids, nil) })
	}, func(err error) { send(nil, err) })
}

func (h *AppHandle) RemoveDataStore(id [16]byte, done func(error)) error {
	return h.removeIdentifier(func(cb func(error)) error { return h.handle.RemoveDataStore(id, cb) }, done)
}

func (h *AppHandle) RemoveProfile(id [16]byte, done func(error)) error {
	dirs := h.profileDataDirectories()
	return h.removeIdentifier(func(cb func(error)) error { return h.handle.RemoveProfile(dirs, id, cb) }, done)
}

func (h *AppHandle) removeIdentifier(remove func(func(error)) error, done func(error)) error {
	if done == nil {
		return rt.InvalidArgumentError{What: "the callback is nil"}
	}
	var once sync.Once
	send := func(e error) { once.Do(func() { done(e) }) }
	return h.startProfileOperation(func() error { return remove(send) }, send)
}

func (b *Builder) EnableMacOSDefaultMenu(v bool) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.defaultMenu = v })
}

func AppHandleFromCommand(c ipc.CommandItem) (*AppHandle, error) {
	if c.Message != nil {
		if w, ok := c.Message.Webview().(interface{ AppHandle() *AppHandle }); ok {
			return w.AppHandle(), nil
		}
	}
	return nil, MissingSliceError{"webview app handle"}
}

func (a *App) SupportsMultipleWindows() bool {
	if runtime.GOOS == "ios" {
		return a.app.supportsScenes()
	}
	return a.managerRef.SupportsMultipleWindows()
}
func (h *AppHandle) supportsScenes() bool {
	if check := h.core.context.SupportsMultipleScenes; check != nil {
		return check()
	}
	if b, ok := h.iosBridge().(interface{ SupportsMultipleScenes() bool }); ok {
		return b.SupportsMultipleScenes()
	}
	panic(MissingSliceError{"iOS scene support"})
}
func (r managerRef) SupportsMultipleWindows() bool {
	switch runtime.GOOS {
	case "ios":
		done := make(chan bool, 1)
		if err := r.app.RunOnMainThread(func() { done <- r.app.supportsScenes() }); err != nil {
			panic(err)
		}
		return <-done
	case "android":
		return r.app.androidMultipleWindows()
	default:
		return true
	}
}
func (h *AppHandle) androidMultipleWindows() bool {
	if h.handle == nil {
		panic(MissingSliceError{"Android runtime handle"})
	}
	done := make(chan bool, 1)
	h.handle.RunOnAndroidContext(func(env, _, _ any) {
		if sdk := h.core.context.AndroidSDK; sdk != nil {
			done <- sdk() >= 32
			return
		}
		e, ok := env.(interface{ SDK() int })
		done <- ok && e.SDK() >= 32
	}, func() {
		close(done)
	})
	if ok, received := <-done; received {
		return ok
	}
	panic(errors.New("failed to receive Android SDK version"))
}

type URISchemeContext struct {
	app   *AppHandle
	label string
}

func (c URISchemeContext) AppHandle() *AppHandle { return c.app }
func (c URISchemeContext) WebviewLabel() string  { return c.label }

type URISchemeResponder struct {
	send func(http.Response[[]byte])
	once *sync.Once
}

func (r URISchemeResponder) Respond(response http.Response[[]byte]) error {
	used := true
	r.once.Do(func() { used = false; r.send(response) })
	if used {
		return errMoved
	}
	return nil
}

type AsyncProtocol func(URISchemeContext, http.Request[[]byte], URISchemeResponder)

func (p AsyncProtocol) bind(h *AppHandle) rt.UriSchemeProtocolHandler {
	return func(label string, request http.Request[[]byte], reply func(http.Response[[]byte])) {
		p(URISchemeContext{h, label}, request, URISchemeResponder{reply, new(sync.Once)})
	}
}

func (b *Builder) RegisterAsynchronousURISchemeProtocol(name string, handler AsyncProtocol) (*Builder, error) {
	return b.with(func(o *applicationOptions) {
		if o.hooks.async == nil {
			o.hooks.async = make(map[string]AsyncProtocol)
		}
		o.hooks.async[name] = handler
		delete(o.hooks.protocols, name)
	})
}

func monitorLayout(platform, version string) rt.MonitorLayout {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return rt.PhysicalWorkArea
	}
	switch platform {
	case "linux", "freebsd", "openbsd", "netbsd", "dragonfly":
		if v.Minor < 6 {
			return rt.FullMonitor
		}
		if v.Compare(semver.Version{Major: 2, Minor: 9, Patch: 3}) < 0 {
			return rt.GTKLogicalWorkArea
		}
	case "darwin":
		switch {
		case v.Minor < 6:
			return rt.FullMonitor
		case v.Minor == 6:
			return rt.CocoaVisibleOrigin
		case v.Minor < 11:
			return rt.CocoaMonitorY
		}
	}
	return rt.PhysicalWorkArea
}
