// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: Wry, WryHandle, EventProxy and the plugins.
//
// Changed in form, not in behaviour:
//   - Runtime::new and the constructors of WindowBuilder are methods of Type, which also knows the
//     System and what the cfg attributes for debug builds and devtools say.
//   - New locks the goroutine to its thread, as that thread owns the event loop. The end of the runtime
//     undoes it.
//
// Departures:
//   - WindowID says whether it knows the window, where upstream panics.
//   - The windows are closed at the end of a runtime, except on macOS after an exit. Upstream they stay until
//     the process ends in every case, also after a panic and if the runtime never ran; see end.

package tauriruntimewry

import (
	"fmt"
	"runtime"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// EventProxy sends user events to the loop.
type EventProxy struct{ proxy MessageProxy }

// SendEvent queues event.
func (p EventProxy) SendEvent(event tauriruntime.UserEvent) error {
	if p.proxy.send(MessageUserEvent{event}) != nil {
		return tauriruntime.EventLoopClosedError{}
	}
	return nil
}

// PluginBuilder makes a plugin.
type PluginBuilder interface{ Build(context *Context) Plugin }

// Plugin sees each event before the runtime does. If it returns true, nobody else gets the event.
type Plugin interface {
	OnEvent(event tao.Event, eventLoop *tao.EventLoopWindowTarget, proxy MessageProxy, controlFlow *tao.ControlFlow, context EventLoopIterationContext, webContext *WebContextStore) bool
}

// Type makes runtimes on a system.
type Type struct {
	System System
	// Devtools is cfg(any(debug_assertions, feature = "devtools")).
	Devtools bool
	// DebugAssertions is cfg(debug_assertions).
	DebugAssertions bool
}

var _ tauriruntime.RuntimeType = Type{}

// New is Wry::new.
func (t Type) New(args tauriruntime.RuntimeInitArgs) (tauriruntime.Runtime, error) {
	return t.newRuntime(args, false)
}

// NewAnyThread is Wry::new_any_thread.
func (t Type) NewAnyThread(args tauriruntime.RuntimeInitArgs) (tauriruntime.Runtime, error) {
	if os := t.System.OS(); os != OSWindows && os != OSLinux {
		return nil, tauriruntime.UnsupportedError{}
	}
	return t.newRuntime(args, true)
}

// NewWindowBuilder is WindowBuilderWrapper::new.
func (t Type) NewWindowBuilder() tauriruntime.WindowBuilder { return newWindowBuilder(t.System) }

// NewWindowBuilderWithConfig is WindowBuilderWrapper::with_config.
func (t Type) NewWindowBuilderWithConfig(config *tauriutils.WindowConfig) tauriruntime.WindowBuilder {
	return newWindowBuilderWithConfig(t.System, config)
}

// newRuntime is Wry::init_with_builder and Wry::init.
func (t Type) newRuntime(args tauriruntime.RuntimeInitArgs, anyThread bool) (tauriruntime.Runtime, error) {
	options := EventLoopOptions{AnyThread: anyThread}
	switch t.System.OS() {
	case OSWindows:
		options.MsgHook = args.MsgHook
	case OSLinux:
		options.AppID = args.AppID
	case OSMacOS:
		options.ShouldTerminate = args.ShouldTerminate
	}
	runtime.LockOSThread()
	eventLoop, err := t.System.NewEventLoop(options)
	if err != nil {
		runtime.UnlockOSThread()
		return nil, err
	}
	_, err = t.System.Webviews().WebViewVersion()
	return &Wry{
		context: &Context{
			WindowIDMap:  &WindowIDStore{},
			Proxy:        MessageProxy{eventLoop.CreateProxy(), &messageQueue{}},
			system:       t.System,
			mainThreadID: t.System.CurrentThread(),
			mainThread: DispatcherMainThreadContext{
				WindowTarget: eventLoop.WindowTarget(),
				WebContext:   &WebContextStore{contexts: map[webContextKey]*WebContext{}},
				windows:      &windowsStore{windows: map[tauriruntime.WindowID]*windowWrapper{}},
			},
			webviewRuntimeInstalled: err == nil,
			zeroExitStatus:          args.ZeroExitStatus,
			monitorLayout:           args.MonitorLayout,
			devtools:                args.Devtools || t.Devtools || t.DebugAssertions,
			debugAssertions:         t.DebugAssertions,
		},
		eventLoop: eventLoop,
	}, nil
}

// Wry is the runtime. Only the thread that made it uses it, except for CreateProxy and Handle.
type Wry struct {
	context       *Context
	eventLoop     tao.EventLoop
	used, running bool
}

var _ tauriruntime.Runtime = (*Wry)(nil)

// String stands for the Debug implementation.
func (w *Wry) String() string {
	return fmt.Sprintf("Wry { main_thread_id: %d, event_loop: %v, .. }", w.context.mainThreadID, w.eventLoop)
}

// usable says whether the loop can be used by the caller.
func (w *Wry) usable() error {
	if !w.context.onMainThread() {
		return tauriruntime.WrongThreadError{}
	}
	if w.context.Proxy.queue.isClosed() {
		return tauriruntime.AlreadyUsedError{What: "runtime"}
	}
	return nil
}

func (w *Wry) CreateProxy() tauriruntime.EventLoopProxy { return EventProxy{w.context.Proxy} }

func (w *Wry) Handle() tauriruntime.RuntimeHandle { return WryHandle{w.context} }

func (w *Wry) CreateWindow(pending *tauriruntime.PendingWindow, afterWindowCreation func(tauriruntime.RawWindow)) (tauriruntime.DetachedWindow, error) {
	if err := w.usable(); err != nil {
		pending.Close()
		return tauriruntime.DetachedWindow{}, err
	}
	return w.context.createWindow(pending, afterWindowCreation)
}

func (w *Wry) CreateWebview(windowID tauriruntime.WindowID, pending *tauriruntime.PendingWebview) (tauriruntime.DetachedWebview, error) {
	if err := w.usable(); err != nil {
		pending.Close()
		return tauriruntime.DetachedWebview{}, err
	}
	if window := w.context.mainThread.windows.get(windowID); window == nil || window.inner == nil {
		pending.Close()
		return tauriruntime.DetachedWebview{}, tauriruntime.WindowNotFoundError{}
	}
	return w.context.createWebview(windowID, pending)
}

func (w *Wry) PrimaryMonitor() *tauriruntime.Monitor {
	if w.usable() != nil {
		return nil
	}
	return w.context.monitorIf(w.context.mainThread.WindowTarget.PrimaryMonitor())
}

func (w *Wry) MonitorFromPoint(x, y float64) *tauriruntime.Monitor {
	if w.usable() != nil {
		return nil
	}
	return w.context.monitorIf(w.context.mainThread.WindowTarget.MonitorFromPoint(x, y))
}

func (w *Wry) AvailableMonitors() []tauriruntime.Monitor {
	if w.usable() != nil {
		return nil
	}
	return w.context.monitors(w.context.mainThread.WindowTarget.AvailableMonitors())
}

func (w *Wry) CursorPosition() (dpi.PhysicalPositionF64, error) {
	if err := w.usable(); err != nil {
		return dpi.PhysicalPositionF64{}, err
	}
	position := cursorPosition(w.context.mainThread.WindowTarget)
	return position.value, position.err
}

func cursorPosition(target tao.EventLoopWindowTarget) result[dpi.PhysicalPositionF64] {
	position, err := target.CursorPosition()
	if err != nil {
		return result[dpi.PhysicalPositionF64]{err: tauriruntime.FailedToGetCursorPositionError{}}
	}
	return result[dpi.PhysicalPositionF64]{value: position}
}

func (w *Wry) SetTheme(theme *tauriutils.Theme) {
	if w.usable() == nil {
		w.context.mainThread.WindowTarget.SetTheme(toTaoTheme(theme))
	}
}

// onMacOS says whether a method that upstream has on macOS only does something.
func (w *Wry) onMacOS() bool { return w.context.system.OS() == OSMacOS && w.usable() == nil }

func (w *Wry) SetActivationPolicy(activationPolicy tauriruntime.ActivationPolicy) {
	if w.onMacOS() {
		w.context.system.SetActivationPolicy(w.eventLoop, activationPolicy)
	}
}

func (w *Wry) SetActivateIgnoringOtherApps(ignore bool) {
	if w.onMacOS() {
		w.context.system.SetActivateIgnoringOtherApps(w.eventLoop, ignore)
	}
}

func (w *Wry) SetDockVisibility(visible bool) {
	if w.onMacOS() {
		w.context.system.SetDockVisibility(w.eventLoop, visible)
	}
}

func (w *Wry) Show() {
	if w.onMacOS() {
		w.context.system.ShowApplication(w.context.mainThread.WindowTarget)
	}
}

func (w *Wry) Hide() {
	if w.onMacOS() {
		w.context.system.HideApplication(w.context.mainThread.WindowTarget)
	}
}

func (w *Wry) SetDeviceEventFilter(filter tauriruntime.DeviceEventFilter) {
	if w.usable() == nil {
		w.context.mainThread.WindowTarget.SetDeviceEventFilter(deviceEventFilter(filter))
	}
}

// start is what the three ways to run have in common. Rust's borrow checker and moves do it upstream.
func (w *Wry) start(callback func(tauriruntime.RunEvent)) error {
	if callback == nil {
		return errNil("callback")
	}
	if !w.context.onMainThread() {
		return tauriruntime.WrongThreadError{}
	}
	if w.used || w.running {
		return tauriruntime.AlreadyUsedError{What: "runtime"}
	}
	w.running = true
	return nil
}

func (w *Wry) RunIteration(callback func(tauriruntime.RunEvent)) error {
	if !w.context.system.OS().desktop() {
		return tauriruntime.UnsupportedError{}
	}
	if err := w.start(callback); err != nil {
		return err
	}
	w.context.enter()
	defer w.context.leave()
	defer func() { w.running = false }()
	_, err := w.context.system.RunReturn(w.eventLoop, w.context.eventHandler(callback, true))
	return err
}

func (w *Wry) Run(callback func(tauriruntime.RunEvent)) error {
	code, err := w.run(callback)
	if err != nil {
		return err
	}
	w.context.system.Exit(code)
	return nil
}

func (w *Wry) RunReturn(callback func(tauriruntime.RunEvent)) (int32, error) {
	if w.context.system.OS() == OSIOS {
		return 0, w.Run(callback)
	}
	return w.run(callback)
}

func (w *Wry) run(callback func(tauriruntime.RunEvent)) (code int32, err error) {
	if err := w.start(callback); err != nil {
		return 0, err
	}
	w.used = true
	exited := false // not if a callback panics, for example because the setup failed
	defer func() { w.context.whenIdle(func() { w.end(exited) }) }()
	code, err = w.context.system.RunReturn(w.eventLoop, w.context.eventHandler(callback, false))
	exited = err == nil
	return code, err
}

// Close drops a runtime that was not run. Rust does not let anybody drop it inside one of its own calls. In
// Go a callback can call Close there; the runtime then ends as soon as that call returns.
func (w *Wry) Close() {
	if w.used || !w.context.onMainThread() {
		return
	}
	w.used = true
	w.context.whenIdle(func() { w.end(false) })
}

// end drops the fields of a runtime: the context and the event loop.
//
// After an exit the windows of macOS stay as they are until the process ends, as upstream on every system.
// There tao's run_return, which run calls too, drops the event handler and with it the runtime's reference to
// the windows. But the IPC handler of each webview has a Context (create_ipc_handler), which has another one,
// so nothing closes them. On macOS an application would see the difference, as AppKit tells it that the
// window closes and is not key and main any more.
//
// The same reference keeps the windows upstream after a panic and when a runtime that never ran is dropped.
// The port closes them then on macOS too: the process may go on without an application, and nobody else could
// close them.
func (w *Wry) end(exited bool) {
	w.context.close()
	// On macOS an allowed popup has no managed window in the context.
	// RunReturn can end without AppKit posting a termination notification.
	if s, ok := w.context.system.(interface{ closePopups() }); ok {
		s.closePopups()
	}
	if exited && w.context.system.OS() == OSMacOS {
		w.context.forget()
	} else {
		w.context.drop()
	}
	w.eventLoop.Close()
	w.running = false
	runtime.UnlockOSThread()
}

// WryHandle is the handle to the runtime. Every goroutine may use it.
type WryHandle struct{ context *Context }

var _ tauriruntime.RuntimeHandle = WryHandle{}

// String is the Debug implementation.
func (h WryHandle) String() string { return fmt.Sprintf("WryHandle { context: %v }", h.context) }

// CreateTaoWindow makes a window out of what f returns, without a webview.
func (h WryHandle) CreateTaoWindow(f func() (label string, builder TaoWindowBuilder)) (WeakWindow, error) {
	if f == nil {
		return WeakWindow{}, errNil("function")
	}
	id := h.context.nextWindowID()
	return getterResult(h.context, func(tx Reply[result[WeakWindow]]) Message {
		return MessageCreateRawWindow{WindowID: id, Handler: f, Reply: tx}
	})
}

// WindowID finds the ID of a window of tao.
func (h WryHandle) WindowID(windowID tao.WindowId) (tauriruntime.WindowID, bool) {
	return h.context.WindowIDMap.Get(windowID)
}

// SendEvent queues message.
func (h WryHandle) SendEvent(message Message) error { return h.context.Proxy.send(message) }

// Plugin adds a plugin.
func (h WryHandle) Plugin(plugin PluginBuilder) {
	p := plugin.Build(h.context)
	h.context.pluginsMu.Lock()
	defer h.context.pluginsMu.Unlock()
	h.context.plugins = append(h.context.plugins[:len(h.context.plugins):len(h.context.plugins)], p)
}

func (h WryHandle) CreateProxy() tauriruntime.EventLoopProxy { return EventProxy{h.context.Proxy} }

// sendOnMacOS sends a message that upstream has on macOS only.
func (h WryHandle) sendOnMacOS(message Message) error {
	if h.context.system.OS() != OSMacOS {
		return nil
	}
	return h.context.sendUserMessage(message)
}

func (h WryHandle) SetActivationPolicy(activationPolicy tauriruntime.ActivationPolicy) error {
	return h.sendOnMacOS(MessageSetActivationPolicy{activationPolicy})
}

func (h WryHandle) SetDockVisibility(visible bool) error {
	return h.sendOnMacOS(MessageSetDockVisibility{visible})
}

// RequestExit is always queued, as it needs the callback of the loop.
func (h WryHandle) RequestExit(code int32) error {
	return h.context.Proxy.send(MessageRequestExit{code})
}

func (h WryHandle) CreateWindow(pending *tauriruntime.PendingWindow, afterWindowCreation func(tauriruntime.RawWindow)) (tauriruntime.DetachedWindow, error) {
	return h.context.createWindow(pending, afterWindowCreation)
}

func (h WryHandle) CreateWebview(windowID tauriruntime.WindowID, pending *tauriruntime.PendingWebview) (tauriruntime.DetachedWebview, error) {
	return h.context.createWebview(windowID, pending)
}

func (h WryHandle) RunOnMainThread(f func()) error { return h.context.runOnMainThread(f) }

// ReleaseOnMainThread is not in tauri-runtime-wry; see tauriruntime.RuntimeHandle.
func (h WryHandle) ReleaseOnMainThread(release func()) error {
	if release == nil {
		return errNil("function")
	}
	return h.context.releaseOnMainThread(release)
}

func (h WryHandle) DisplayHandle() (any, error) {
	if h.context.Proxy.queue.isClosed() {
		return nil, tauriruntime.FailedToSendMessageError{}
	}
	return h.context.system.DisplayHandle(h.context.mainThread.WindowTarget)
}

func (h WryHandle) PrimaryMonitor() (*tauriruntime.Monitor, error) {
	return eventLoopWindowGetter(h, func(tx Reply[*tauriruntime.Monitor]) EventLoopWindowTargetMessage {
		return EventLoopWindowTargetMessagePrimaryMonitor{tx}
	})
}

func (h WryHandle) MonitorFromPoint(x, y float64) (*tauriruntime.Monitor, error) {
	return eventLoopWindowGetter(h, func(tx Reply[*tauriruntime.Monitor]) EventLoopWindowTargetMessage {
		return EventLoopWindowTargetMessageMonitorFromPoint{tx, x, y}
	})
}

func (h WryHandle) AvailableMonitors() ([]tauriruntime.Monitor, error) {
	return eventLoopWindowGetter(h, func(tx Reply[[]tauriruntime.Monitor]) EventLoopWindowTargetMessage {
		return EventLoopWindowTargetMessageAvailableMonitors{tx}
	})
}

func (h WryHandle) CursorPosition() (dpi.PhysicalPositionF64, error) {
	r, err := eventLoopWindowGetter(h, func(tx Reply[result[dpi.PhysicalPositionF64]]) EventLoopWindowTargetMessage {
		return EventLoopWindowTargetMessageCursorPosition{tx}
	})
	if err != nil {
		return r.value, err
	}
	return r.value, r.err
}

func (h WryHandle) SetTheme(theme *tauriutils.Theme) {
	_ = h.context.sendUserMessage(MessageEventLoopWindowTarget{EventLoopWindowTargetMessageSetTheme{clonePtr(theme)}})
}

func (h WryHandle) Show() error { return h.sendOnMacOS(MessageApplication{ApplicationMessageShow{}}) }
func (h WryHandle) Hide() error { return h.sendOnMacOS(MessageApplication{ApplicationMessageHide{}}) }

func (h WryHandle) SetDeviceEventFilter(filter tauriruntime.DeviceEventFilter) {
	_ = h.context.sendUserMessage(MessageEventLoopWindowTarget{EventLoopWindowTargetMessageSetDeviceEventFilter{filter}})
}

func (h WryHandle) FindClass(env, activity any, name string) (any, error) {
	if h.context.system.OS() != OSAndroid {
		return nil, tauriruntime.UnsupportedError{}
	}
	return h.context.system.FindClass(env, activity, name)
}

func (h WryHandle) RunOnAndroidContext(f func(env, activity, webview any), dropped ...func()) {
	signal := &dropSignal{dropped: dropped}
	if f == nil || h.context.system.OS() != OSAndroid {
		signal.drop()
		return
	}
	h.context.system.RunOnAndroidContext(func(env, activity, webview any) {
		if signal.take() {
			f(env, activity, webview)
		}
	}, signal.drop)
}

// hasDataStores says whether upstream has the methods for data stores.
func (h WryHandle) hasDataStores() bool {
	os := h.context.system.OS()
	return os == OSMacOS || os == OSIOS
}

func (h WryHandle) FetchDataStoreIdentifiers(cb func([][16]byte)) error {
	if cb == nil {
		return errNil("callback")
	}
	if !h.hasDataStores() {
		return tauriruntime.UnsupportedError{}
	}
	// Wait only for registration. WebKit answers later on the main thread.
	fetchErr, err := getter(h.context, func(tx Reply[error]) Message {
		return MessageApplication{ApplicationMessageFetchDataStoreIdentifiers{cb, tx}}
	})
	if err != nil {
		return err
	}
	return fetchErr
}

func (h WryHandle) RemoveDataStore(uuid [16]byte, cb func(error)) error {
	if cb == nil {
		return errNil("callback")
	}
	if !h.hasDataStores() {
		return tauriruntime.UnsupportedError{}
	}
	return h.context.sendUserMessage(MessageApplication{ApplicationMessageRemoveDataStore{uuid, cb}})
}
