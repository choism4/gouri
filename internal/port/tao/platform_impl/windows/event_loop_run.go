// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/event_loop.rs: the event loop,
// its wait thread, the window that receives the messages of the thread, and the ways to
// reach it from other threads. The window procedure of the real windows is in
// event_loop.go.
//
// Ownership. Upstream sends boxed closures, events and instants through messages and a
// channel. Here a message carries at most a number, and what it stands for stays in a
// table until the message arrives or its receiver is gone. So a message that another
// process sends, or one that is never delivered, frees nothing and calls nothing.
//
// Departures from upstream:
// - NewEventLoop returns an error where upstream panics, and also when the window for
//   the messages cannot be created. Upstream goes on with a null window, for which
//   Windows gives every message to the thread that posts it.
// - A closure or event that can no longer arrive is refused, or dropped and reported to
//   whoever waits for it (threadTarget). Upstream leaks closures. It posts to the old
//   handle, which can belong to another window.
// - A wake-up message without an event is ignored. Upstream waits for one for ever.
// - An unknown WM_INPUT_DEVICE_CHANGE is ignored. Upstream panics.
// - A function that arrives while a panic is waiting to be raised again does not run, as
//   upstream. Whoever waits for it is told.
// - The wait thread makes its message queue before it tells its number. Upstream does it
//   after that: a WaitUntil that is sent in between is refused, and the event loop sleeps
//   until the next message.
// - Close during a run takes effect when the run ends. In Rust it does not compile, nor
//   does a second run inside the first one or a use on another thread; those panic.
// - The process is ended by a function of the owner, as port/ARCHITECTURE.md asks.

package windows

import (
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// Errors of the event loop.
var (
	// ErrNotEventLoopThread is not in upstream, where EventLoopWindowTarget is not Send.
	ErrNotEventLoopThread = errors.New("the window is created on another thread than the one of the event loop")
	ErrNotMainThread      = errors.New("Initializing the event loop outside of the main thread is a significant " +
		"cross-platform compatibility hazard. If you absolutely need to create an " +
		"EventLoop on a different thread, you can use the " +
		"`EventLoopBuilderExtWindows::any_thread` function.")
	// ErrFunctionPanicked is the result of ExecuteInThreadAndWait when the function did
	// not run to its end because of a panic: its own, or an earlier one that the event
	// loop had not raised again yet. In that case the function has not run at all.
	ErrFunctionPanicked = errors.New("a panic on the thread of the event loop kept the function from running to its end")
	// ErrMessageQueueFull is the result of ExecuteInThread when Windows does not take
	// the message. A queue has room for 10,000 by default.
	ErrMessageQueueFull = errors.New("PostMessage failed, is the message queue full?")
)

// PlatformSpecificEventLoopAttributes is PlatformSpecificEventLoopAttributes.
type PlatformSpecificEventLoopAttributes struct {
	AnyThread bool
	DpiAware  bool
	// MsgHook sees every message first and returns true to keep it from being
	// dispatched. It must not keep the pointer.
	MsgHook        func(msg *MSG) bool
	PreferredTheme *tao.Theme

	// ExitProcess is std::process::exit. It is required.
	ExitProcess func(code int)
}

// DefaultPlatformSpecificEventLoopAttributes is the Default impl. ExitProcess is not set.
func DefaultPlatformSpecificEventLoopAttributes() PlatformSpecificEventLoopAttributes {
	return PlatformSpecificEventLoopAttributes{DpiAware: true}
}

// WithAnyThread is EventLoopBuilderExtWindows::with_any_thread.
func (a *PlatformSpecificEventLoopAttributes) WithAnyThread(anyThread bool) *PlatformSpecificEventLoopAttributes {
	a.AnyThread = anyThread
	return a
}

// WithDpiAware is EventLoopBuilderExtWindows::with_dpi_aware.
func (a *PlatformSpecificEventLoopAttributes) WithDpiAware(dpiAware bool) *PlatformSpecificEventLoopAttributes {
	a.DpiAware = dpiAware
	return a
}

// WithMsgHook is EventLoopBuilderExtWindows::with_msg_hook.
func (a *PlatformSpecificEventLoopAttributes) WithMsgHook(callback func(msg *MSG) bool) *PlatformSpecificEventLoopAttributes {
	a.MsgHook = callback
	return a
}

// WithTheme is EventLoopBuilderExtWindows::with_theme.
func (a *PlatformSpecificEventLoopAttributes) WithTheme(theme *tao.Theme) *PlatformSpecificEventLoopAttributes {
	a.PreferredTheme = theme
	return a
}

// EventLoop is EventLoop. It implements tao.PlatformEventLoop. Every method belongs to
// the thread that created it, which must be locked with runtime.LockOSThread.
type EventLoop struct {
	target       *EventLoopWindowTarget
	msgHook      func(msg *MSG) bool
	exitProcess  func(code int)
	running      bool
	closePending bool
	closed       bool
}

// EventLoopWindowTarget is EventLoopWindowTarget. It implements
// tao.PlatformEventLoopWindowTarget.
type EventLoopWindowTarget struct {
	thread         *threadTarget
	preferredTheme *atomic.Pointer[tao.Theme] // shared with every window
	runner         *eventLoopRunner
	oleInitialized int // the calls of OleInitialize that Close undoes. For the thread of the loop
}

// EventLoopBackend implements tao.PlatformEventLoopBackend. The attributes must be a
// PlatformSpecificEventLoopAttributes.
type EventLoopBackend struct{}

// NewEventLoop implements tao.PlatformEventLoopBackend.
func (EventLoopBackend) NewEventLoop(attrs *tao.PlatformEventLoopAttributes) (tao.PlatformEventLoop, error) {
	if attrs != nil {
		if a, ok := (*attrs).(PlatformSpecificEventLoopAttributes); ok {
			loop, err := NewEventLoop(a)
			if err != nil {
				return nil, err
			}
			return loop, nil
		}
	}
	return nil, errors.New("the event loop attributes are not those of Windows")
}

// startWaitThread runs f on a new thread of its own, which ends with f.
var startWaitThread = func(f func()) {
	go func() {
		runtime.LockOSThread()
		f()
	}()
}

// NewEventLoop is EventLoop::new.
func NewEventLoop(attributes PlatformSpecificEventLoopAttributes) (*EventLoop, error) {
	if attributes.ExitProcess == nil {
		return nil, errors.New("PlatformSpecificEventLoopAttributes.ExitProcess is not set")
	}
	threadID := sys.GetCurrentThreadId()

	if !attributes.AnyThread && threadID != sys.MainThreadId() {
		return nil, ErrNotMainThread
	}

	// Windows raises the priority of a thread for a moment when a message or an event
	// wakes it. The Go runtime switches that off for the whole process, also for the
	// threads of WebView2, and on a busy computer every message is then late. A Rust
	// program has it on, so the event loop restores it. See Departures in ARCHITECTURE.md.
	sys.SetProcessPriorityBoost(false)

	if attributes.DpiAware {
		BecomeDpiAware()
	}

	threadMsgTarget, err := createEventTargetWindow()
	if err != nil {
		return nil, fmt.Errorf("creating the window for the messages of the thread: %w", err)
	}

	AllowDarkModeForApp(true)

	// As upstream, the wait thread stays until the process ends.
	startWaitThread(func() { waitThread(threadID, threadMsgTarget) })
	waitThreadID, err := getWaitThreadID()
	if err != nil {
		sys.DestroyWindow(threadMsgTarget)
		return nil, err
	}

	runner := newEventLoopRunner(threadMsgTarget, waitThreadID)

	thread := insertEventTargetWindowData(threadMsgTarget, threadID, runner, attributes.ExitProcess)
	registerAllMiceAndKeyboardsForRawInput(threadMsgTarget, tao.DefaultDeviceEventFilter())

	target := &EventLoopWindowTarget{
		thread:         thread,
		preferredTheme: &atomic.Pointer[tao.Theme]{},
		runner:         runner,
	}
	target.preferredTheme.Store(copyThemePtr(attributes.PreferredTheme))
	return &EventLoop{target: target, msgHook: attributes.MsgHook, exitProcess: attributes.ExitProcess}, nil
}

// WindowTarget implements tao.PlatformEventLoop.
func (l *EventLoop) WindowTarget() tao.PlatformEventLoopWindowTarget { return l.target }

// Target is WindowTarget with its own type.
func (l *EventLoop) Target() *EventLoopWindowTarget { return l.target }

// Run is EventLoop::run: RunReturn, and then the process ends.
func (l *EventLoop) Run(eventHandler tao.EventHandler) {
	exitCode := l.RunReturn(eventHandler)
	l.exitProcess(int(exitCode))
}

// RunReturn is EventLoop::run_return. It raises a panic of the handler, or of anything
// else that ran in a window procedure, again after the message in which it was caught. A
// panic during LoopDestroyed comes after the last message: it is only logged, and
// RunReturn returns the exit code, as upstream.
func (l *EventLoop) RunReturn(eventHandler tao.EventHandler) int32 {
	if !l.target.thread.inEventLoopThread() {
		panic("tao: the event loop runs on another thread than the one that created it")
	}
	if l.running || l.closed {
		panic("tao: the event loop is running already or closed")
	}
	l.running = true
	defer func() {
		l.running = false
		if l.closePending {
			l.Close()
		}
	}()

	target := tao.NewEventLoopWindowTarget(l.target)
	runner := l.target.runner
	runner.setEventHandler(func(event tao.Event, controlFlow *tao.ControlFlow) {
		eventHandler(event, &target, controlFlow)
	})

	exitCode := l.pump(runner)

	runner.loopDestroyed()
	runner.resetRunner()
	return exitCode
}

func (l *EventLoop) pump(runner *eventLoopRunner) int32 {
	var msg MSG

	runner.poll()
	for {
		if exit, ok := runner.controlFlow.(tao.ControlFlowExitWithCode); ok {
			// Drain messages already queued for this turn, but never wait for
			// WM_PAINT after exit. A nested pump (e.g. WebView2) can consume
			// RDW_INTERNALPAINT. loopDestroyed emits any remaining end-of-turn events.
			if !sys.PeekMessage(&msg, 0, 0, 0, PM_REMOVE) {
				return exit.Code
			}
			const wmQuit = 0x0012
			if msg.Message == wmQuit {
				return 0
			}
		} else if !sys.GetMessage(&msg, 0, 0, 0) {
			return 0
		}

		handled := false
		if l.msgHook != nil {
			handled = l.msgHook(&msg)
		}
		if !handled {
			sys.TranslateMessage(&msg)
			sys.DispatchMessage(&msg)
		}

		if payload := runner.takePanicError(); payload != nil {
			runner.resetRunner()
			panic(payload.value)
		}

		if exit, ok := runner.controlFlow.(tao.ControlFlowExitWithCode); ok && !runner.handlingEvents() {
			return exit.Code
		}
	}
}

// CreateProxy implements tao.PlatformEventLoop.
func (l *EventLoop) CreateProxy() tao.PlatformEventLoopProxy {
	return &EventLoopProxy{thread: l.target.thread}
}

// Close is Drop for EventLoop. Functions and events that have not arrived are dropped.
func (l *EventLoop) Close() {
	if !l.target.thread.inEventLoopThread() {
		panic("tao: the event loop is closed on another thread than the one that created it")
	}
	if l.running {
		l.closePending = true
		return
	}
	if l.closed {
		return
	}
	l.closed = true
	// Gouri returns to the caller. There is no pump left for the windows
	// dropped after RunReturn, and their drop targets still need OLE.
	for hwnd, w := range l.target.runner.windows {
		if w == nil {
			continue
		}
		w.life.mu.Lock()
		ready := w.life.postDone && !w.life.destroyed
		w.life.mu.Unlock()
		if !ready {
			continue
		}
		// Remove the request before the handle can be reused. PeekMessage
		// can itself run window procedures, so check the owner again.
		var msg MSG
		sys.PeekMessage(&msg, hwnd, DestroyMsgID(), DestroyMsgID(), PM_REMOVE)
		if data := windowDataOf(hwnd); data != nil && data.window == w {
			w.OnDestroyMsg()
		}
	}
	sys.DestroyWindow(l.target.thread.hwnd)
	// WM_NCDESTROY has done this, unless the window could not be destroyed or a panic was
	// waiting to be raised again.
	l.target.thread.close()
	removeEventTargetWindowData(l.target.thread)
	// Not at the end of each window: a web view in another one can rely on OLE too.
	for ; l.target.oleInitialized > 0; l.target.oleInitialized-- {
		sys.OleUninitialize()
	}
}

// Executor is create_thread_executor. It is safe to use from any thread.
func (t *EventLoopWindowTarget) Executor() EventLoopThreadExecutor {
	return EventLoopThreadExecutor{thread: t.thread}
}

// AvailableMonitors implements tao.PlatformEventLoopWindowTarget.
func (t *EventLoopWindowTarget) AvailableMonitors() []tao.PlatformMonitorHandle {
	monitors := AvailableMonitors()
	out := make([]tao.PlatformMonitorHandle, len(monitors))
	for i, m := range monitors {
		out[i] = monitorHandleAdapter{m: m}
	}
	return out
}

// PrimaryMonitor implements tao.PlatformEventLoopWindowTarget.
func (t *EventLoopWindowTarget) PrimaryMonitor() (tao.MonitorHandle, bool) {
	return PrimaryMonitor().ToTaoMonitorHandle(), true
}

// MonitorFromPoint implements tao.PlatformEventLoopWindowTarget.
func (t *EventLoopWindowTarget) MonitorFromPoint(x, y float64) (tao.PlatformMonitorHandle, bool) {
	m, ok := FromPoint(x, y)
	if !ok {
		return nil, false
	}
	return monitorHandleAdapter{m: m}, true
}

// SetDeviceEventFilter implements tao.PlatformEventLoopWindowTarget.
func (t *EventLoopWindowTarget) SetDeviceEventFilter(filter tao.DeviceEventFilter) {
	registerAllMiceAndKeyboardsForRawInput(t.thread.hwnd, filter)
}

// CursorPosition implements tao.PlatformEventLoopWindowTarget.
func (t *EventLoopWindowTarget) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	pos, err := cursorPosition()
	if err != nil {
		return dpi.PhysicalPositionF64{}, tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(err)}
	}
	return pos, nil
}

// SetProgressBar implements tao.PlatformEventLoopWindowTarget. Upstream has it on a
// window on Windows, not on the event loop.
func (t *EventLoopWindowTarget) SetProgressBar(tao.ProgressBarState) {}

// SetTheme implements tao.PlatformEventLoopWindowTarget.
func (t *EventLoopWindowTarget) SetTheme(theme *tao.Theme) {
	t.preferredTheme.Store(copyThemePtr(theme))
	t.runner.ownedWindows(func(window HWND) {
		sys.SendMessage(window, ChangeThemeMsgID(), 0, 0)
	})
}

func getWaitThreadID() (uint32, error) {
	var msg MSG
	id := sendWaitThreadIDMsgID()
	result := sys.GetMessage(&msg, 0, id, id)
	if msg.Message != id {
		return 0, fmt.Errorf("the wait thread did not answer: GetMessageW returned %v", result)
	}
	return uint32(msg.LParam), nil
}

// waitThread is wait_thread: it wakes the event loop at the time of
// ControlFlow::WaitUntil.
func waitThread(parentThreadID uint32, msgWindowID HWND) {
	var msg MSG

	// The first call that asks for messages makes the queue of a thread. Without one,
	// PostThreadMessageW fails.
	sys.PeekMessage(&msg, 0, WM_USER, WM_USER, PM_NOREMOVE)

	curThreadID := sys.GetCurrentThreadId()
	sys.PostThreadMessage(parentThreadID, sendWaitThreadIDMsgID(), 0, uintptr(curThreadID))

	var waitUntil *tao.Instant
	for {
		// Zeroing out the message ensures that an instant is not looked up twice if
		// MsgWaitForMultipleObjectsEx returns early and there aren't additional
		// messages to process.
		msg = MSG{}

		if waitUntil != nil {
			if sys.PeekMessage(&msg, 0, 0, 0, PM_REMOVE) {
				sys.TranslateMessage(&msg)
				sys.DispatchMessage(&msg)
			}
		} else if !sys.GetMessage(&msg, 0, 0, 0) {
			return
		} else {
			sys.TranslateMessage(&msg)
			sys.DispatchMessage(&msg)
		}

		switch msg.Message {
		case waitUntilMsgID():
			if until, ok := waitUntilInstants.take(msg.LParam); ok {
				waitUntil = &until
			}
		case cancelWaitUntilMsgID():
			waitUntil = nil
		}

		if waitUntil != nil {
			if remaining := waitUntil.Sub(sys.InstantNow()); remaining > 0 {
				// MsgWaitForMultipleObjects tends to overshoot just a little bit. We
				// subtract 1 millisecond from the requested time and spinlock for the
				// remainder to compensate for that.
				timeout := dur2timeout(remaining)
				if timeout > 0 {
					timeout--
				}
				if sys.MsgWaitForMultipleObjectsEx(timeout, QS_ALLEVENTS, MWMO_INPUTAVAILABLE) == WAIT_TIMEOUT {
					sys.PostMessage(msgWindowID, processNewEventsMsgID(), 0, 0)
					waitUntil = nil
				}
			} else {
				sys.PostMessage(msgWindowID, processNewEventsMsgID(), 0, 0)
				waitUntil = nil
			}
		}
	}
}

// dur2timeout rounds up to milliseconds. What does not fit is INFINITE.
func dur2timeout(dur time.Duration) uint32 {
	ms := uint64(dur / time.Millisecond)
	if dur%time.Millisecond > 0 {
		ms++
	}
	if ms > uint64(^uint32(0)) {
		return INFINITE
	}
	return uint32(ms)
}

// valueTable holds what messages stand for. It replaces Box::into_raw and from_raw.
type valueTable[T any] struct {
	mu     sync.Mutex
	nextID uintptr
	values map[uintptr]T
}

func (t *valueTable[T]) put(v T) uintptr {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.values == nil {
		t.values = map[uintptr]T{}
	}
	t.nextID++
	t.values[t.nextID] = v
	return t.nextID
}

// take returns the value of id once.
func (t *valueTable[T]) take(id uintptr) (T, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.values[id]
	delete(t.values, id)
	return v, ok
}

// waitUntilInstants are the instants on their way to wait threads.
var waitUntilInstants valueTable[tao.Instant]

// threadTarget is the window that receives the messages of the event loop's thread, with
// the functions and user events on their way there. Every executor and proxy shares it.
type threadTarget struct {
	hwnd     HWND
	threadID uint32

	// mu is also held while a message is posted. PostMessageW does not run handlers.
	mu         sync.Mutex
	closed     bool
	nextID     uintptr
	functions  map[uintptr]*queuedFunction
	userEvents []any
}

// queuedFunction is ThreadExecFn.
type queuedFunction struct {
	run  func()
	done chan error // has room for the one result, nil if nobody waits
}

func (q *queuedFunction) finish(err error) {
	if q.done != nil {
		q.done <- err
	}
}

func (t *threadTarget) inEventLoopThread() bool { return sys.GetCurrentThreadId() == t.threadID }

// close drops what has not arrived and refuses everything from now on.
func (t *threadTarget) close() {
	t.mu.Lock()
	t.closed = true
	functions := t.functions
	t.functions, t.userEvents = nil, nil
	t.mu.Unlock()
	for _, q := range functions {
		q.finish(ErrThreadGone)
	}
}

func (t *threadTarget) postFunction(q *queuedFunction) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return ErrThreadGone
	}
	t.nextID++
	if !sys.PostMessage(t.hwnd, execMsgID(), t.nextID, 0) {
		return ErrMessageQueueFull
	}
	t.functions[t.nextID] = q
	return nil
}

func (t *threadTarget) takeFunction(id uintptr) *queuedFunction {
	t.mu.Lock()
	defer t.mu.Unlock()
	q := t.functions[id]
	delete(t.functions, id)
	return q
}

func (t *threadTarget) takeUserEvent() (event any, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.userEvents) == 0 {
		return nil, false
	}
	event = t.userEvents[0]
	t.userEvents[0] = nil
	t.userEvents = t.userEvents[1:]
	return event, true
}

// EventLoopThreadExecutor is EventLoopThreadExecutor. It is safe to use from any thread.
type EventLoopThreadExecutor struct{ thread *threadTarget }

// InEventLoopThread checks whether we're in the parent event loop's thread.
func (e EventLoopThreadExecutor) InEventLoopThread() bool { return e.thread.inEventLoopThread() }

// ExecuteInThread executes a function in the event loop thread. If we're already in the
// event loop thread, we just call the function directly. Otherwise this returns before
// the function has run.
//
// It returns ErrThreadGone if the function will not run because the event loop is
// closed, and ErrMessageQueueFull if there was no room for it. A function that is still
// waiting when the loop is closed, or that arrives while a panic is waiting to be raised
// again, does not run either.
func (e EventLoopThreadExecutor) ExecuteInThread(function func()) error {
	if e.InEventLoopThread() {
		function()
		return nil
	}
	err := e.thread.postFunction(&queuedFunction{run: function})
	if err != nil {
		// This can happen when we outlive the parent EventLoopWindowTarget.
		slog.Error("tao: a function for the event loop was not posted", "err", err)
	}
	return err
}

// ExecuteInThreadAndWait is not in upstream: it is ExecuteInThread for the methods of
// Window, which return the errors of the function (Hooks.ExecuteInThread). It returns
// nil only if the function has run to its end.
//
// The thread of the event loop must not wait for a thread that is in here, or both wait
// for ever. The wait ends when the function has run, when it is skipped because a panic
// is waiting to be raised again (ErrFunctionPanicked), or with the Close of the event
// loop. Without a run nothing else ends it.
func (e EventLoopThreadExecutor) ExecuteInThreadAndWait(function func()) error {
	if e.InEventLoopThread() {
		function()
		return nil
	}
	q := &queuedFunction{run: function, done: make(chan error, 1)}
	if err := e.thread.postFunction(q); err != nil {
		return err
	}
	return <-q.done
}

// EventLoopProxy is EventLoopProxy. It implements tao.PlatformEventLoopProxy and is safe
// to use from any thread.
type EventLoopProxy struct{ thread *threadTarget }

// Clone implements tao.PlatformEventLoopProxy.
func (p *EventLoopProxy) Clone() tao.PlatformEventLoopProxy { return &EventLoopProxy{thread: p.thread} }

// SendEvent implements tao.PlatformEventLoopProxy.
func (p *EventLoopProxy) SendEvent(event any) error {
	t := p.thread
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || !sys.PostMessage(t.hwnd, userEventMsgID(), 0, 0) {
		return tao.EventLoopClosed{Event: event}
	}
	t.userEvents = append(t.userEvents, event)
	return nil
}

// Registered messages of the event loop.
var (
	// userEventMsgID is USER_EVENT_MSG_ID, sent by the EventLoopProxy when we want to
	// wake up the thread. WPARAM and LPARAM are unused.
	userEventMsgID = registeredMessage("Tao::WakeupMsg")
	// execMsgID is EXEC_MSG_ID, sent when we want to execute a function in the thread.
	// WPARAM is its number in threadTarget.functions, and LPARAM is unused.
	execMsgID = registeredMessage("Tao::ExecMsg")
	// processNewEventsMsgID is PROCESS_NEW_EVENTS_MSG_ID.
	processNewEventsMsgID = registeredMessage("Tao::ProcessNewEvents")
	// sendWaitThreadIDMsgID is SEND_WAIT_THREAD_ID_MSG_ID. LPARAM is the wait thread's
	// id.
	sendWaitThreadIDMsgID = registeredMessage("Tao::SendWaitThreadId")
	// waitUntilMsgID is WAIT_UNTIL_MSG_ID. LPARAM is the number in waitUntilInstants of
	// the time processNewEventsMsgID should be sent.
	waitUntilMsgID = registeredMessage("Tao::WaitUntil")
	// cancelWaitUntilMsgID is CANCEL_WAIT_UNTIL_MSG_ID.
	cancelWaitUntilMsgID = registeredMessage("Tao::CancelWaitUntil")
)

func registeredMessage(name string) func() uint32 {
	return sync.OnceValue(func() uint32 { return sys.RegisterWindowMessage(name) })
}

func createEventTargetWindow() (HWND, error) {
	className := encodeWide("Tao Thread Event Target")
	class := WNDCLASSEXW{
		CbSize:      uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		LpfnWndProc: sys.ThreadEventTargetProc(),
		HInstance:   getInstanceHandle(),
		HCursor:     0, // must be null in order for cursor state to work properly
	}
	// Upstream ignores errors: a second event loop registers the class again.
	_ = sys.RegisterClassEx(&class, className)

	window, err := sys.CreateWindowEx(
		// WS_EX_TOOLWINDOW prevents this window from ever showing up in the taskbar,
		// which we want to avoid. If you remove this style, this window won't show up in
		// the taskbar initially, but it can show up at some later point. This can
		// sometimes happen on its own after several hours have passed, although this has
		// proven difficult to reproduce. Alternatively, it can be manually triggered by
		// killing explorer.exe and then starting the process back up. It is unclear why
		// the bug is triggered by waiting for several hours.
		WS_EX_NOACTIVATE|WS_EX_TRANSPARENT|WS_EX_LAYERED|WS_EX_TOOLWINDOW,
		className,
		nil,
		WS_OVERLAPPED,
		0,
		0,
		0,
		0,
		0,
		0,
		getInstanceHandle(),
		nil,
	)
	if err != nil {
		return 0, err
	}

	// The window technically has to be visible to receive WM_PAINT messages (which are
	// used for delivering events during resizes), but it isn't displayed to the user
	// because of the LAYERED style.
	sys.SetWindowLong(window, GWL_STYLE, WS_VISIBLE|WS_POPUP)
	return window, nil
}

// threadMsgTargetData is ThreadMsgTargetData.
type threadMsgTargetData struct {
	runner      *eventLoopRunner
	thread      *threadTarget
	exitProcess func(code int)
}

// threadMsgTargets has the data of each message window until its WM_NCDESTROY or the
// Close of its event loop. Upstream keeps it in GWL_USERDATA.
var (
	threadMsgTargetsMu sync.Mutex
	threadMsgTargets   = map[HWND]*threadMsgTargetData{}
)

func insertEventTargetWindowData(threadMsgTarget HWND, threadID uint32, runner *eventLoopRunner, exitProcess func(int)) *threadTarget {
	thread := &threadTarget{hwnd: threadMsgTarget, threadID: threadID, functions: map[uintptr]*queuedFunction{}}
	threadMsgTargetsMu.Lock()
	defer threadMsgTargetsMu.Unlock()
	threadMsgTargets[threadMsgTarget] = &threadMsgTargetData{runner: runner, thread: thread, exitProcess: exitProcess}
	return thread
}

// removeEventTargetWindowData removes the data of a message window, unless its handle
// belongs to another event loop already.
func removeEventTargetWindowData(thread *threadTarget) {
	threadMsgTargetsMu.Lock()
	defer threadMsgTargetsMu.Unlock()
	if d := threadMsgTargets[thread.hwnd]; d != nil && d.thread == thread {
		delete(threadMsgTargets, thread.hwnd)
	}
}

// flushPaintMessages flushes redraw events for Tao's windows.
//
// Tao's API guarantees that all redraw events will be clustered together and dispatched
// all at once, but the standard Windows message loop doesn't always exhibit that
// behavior. If multiple windows have had redraws scheduled, but an input event is pushed
// to the message queue between the WM_PAINT call for the first window and the WM_PAINT
// call for the second window, Windows will dispatch the input event immediately instead
// of flushing all the redraw events. This function explicitly pulls all of Tao's redraw
// events out of the event queue so that they always all get processed in one fell swoop.
//
// It returns true if this invocation flushed all the redraw events. If this function is
// re-entrant, it won't flush the redraw events and will return false. except is 0 for
// none.
func flushPaintMessages(except HWND, runner *eventLoopRunner) bool {
	if runner.redrawing() {
		return false
	}
	runner.mainEventsCleared()
	var msg MSG
	runner.ownedWindows(func(redrawWindow HWND) {
		if redrawWindow == except {
			return
		}
		if !sys.PeekMessage(&msg, redrawWindow, WM_PAINT, WM_PAINT, PM_REMOVE|PM_QS_PAINT) {
			return
		}
		sys.TranslateMessage(&msg)
		sys.DispatchMessage(&msg)
	})
	return true
}

func processControlFlow(runner *eventLoopRunner) {
	switch c := runner.controlFlow.(type) {
	case tao.ControlFlowPoll:
		sys.PostMessage(runner.threadMsgTarget, processNewEventsMsgID(), 0, 0)
	case tao.ControlFlowWaitUntil:
		id := waitUntilInstants.put(c.Instant)
		if !sys.PostThreadMessage(runner.waitThreadID, waitUntilMsgID(), 0, id) {
			waitUntilInstants.take(id)
		}
	}
}

// ThreadEventTargetCallback is thread_event_target_callback, the window procedure of the
// message window.
func ThreadEventTargetCallback(window HWND, msg uint32, wparam, lparam uintptr) uintptr {
	threadMsgTargetsMu.Lock()
	userdata := threadMsgTargets[window]
	threadMsgTargetsMu.Unlock()
	if userdata == nil {
		// There is none yet for the first WM_GETMINMAXINFO, as well as WM_NCCREATE and
		// WM_CREATE.
		return sys.DefWindowProc(window, msg, wparam, lparam)
	}

	var result uintptr
	if !userdata.runner.catchUnwind(func() { result = userdata.onMessage(window, msg, wparam, lparam) }) {
		if msg == execMsgID() {
			// It is still there only if onMessage did not run.
			if function := userdata.thread.takeFunction(wparam); function != nil {
				function.finish(ErrFunctionPanicked)
			}
		}
		return ^uintptr(0) // LRESULT(-1)
	}
	return result
}

func (d *threadMsgTargetData) onMessage(window HWND, msg uint32, wparam, lparam uintptr) uintptr {
	runner := d.runner
	switch msg {
	case WM_NCDESTROY:
		removeEventTargetWindowData(d.thread)
		d.thread.close()
		sys.RedrawWindow(window, RDW_INTERNALPAINT)
		return 0

	// Because WM_PAINT comes after all other messages, we use it during modal loops to
	// detect when the event queue has been emptied.
	case WM_PAINT:
		sys.ValidateRect(window)
		// If the WM_PAINT handler of a window has already flushed the redraw events,
		// handlingEvents will return false and we won't emit a second RedrawEventsCleared
		// event.
		if runner.handlingEvents() {
			if runner.shouldBuffer() {
				// This branch can be triggered when a nested win32 event loop is
				// triggered inside of the event handler.
				sys.RedrawWindow(window, RDW_INTERNALPAINT)
			} else {
				// This WM_PAINT handler will never be re-entrant because
				// flushPaintMessages doesn't call WM_PAINT for the thread event target
				// (i.e. this window).
				if !flushPaintMessages(0, runner) {
					panic("tao: the redraw events are being flushed already")
				}
				runner.redrawEventsCleared()
				processControlFlow(runner)
			}
		}

		// Default WM_PAINT behaviour. This makes sure modals and popups are shown
		// immediatly when opening them.
		return sys.DefWindowProc(window, msg, wparam, lparam)

	case WM_INPUT_DEVICE_CHANGE:
		var event tao.DeviceEvent
		switch uint32(wparam) {
		case GIDC_ARRIVAL:
			event = tao.DeviceEventAdded{}
		case GIDC_REMOVAL:
			event = tao.DeviceEventRemoved{}
		default:
			slog.Error("tao: unknown WM_INPUT_DEVICE_CHANGE", "wparam", wparam)
			return 0
		}
		runner.sendEvent(tao.EventDevice{DeviceId: wrapDeviceID(lparam), Event: event})
		sys.RedrawWindow(window, RDW_INTERNALPAINT)
		return 0

	case WM_INPUT:
		if data, ok := getRawInputData(lparam); ok {
			handleRawInput(runner, data)
			sys.RedrawWindow(window, RDW_INTERNALPAINT)
		}
		return sys.DefWindowProc(window, msg, wparam, lparam)

	// We don't process WM_QUERYENDSESSION yet until we introduce the same mechanism as
	// Tauri's ExitRequested event.
	case WM_ENDSESSION:
		// wParam is FALSE is for if the shutdown gets canceled, and we don't need to
		// handle that case since we didn't do anything prior in response to
		// WM_QUERYENDSESSION
		if wparam == 1 {
			runner.loopDestroyed()
			// WM_ENDSESSION can be sent by Windows during shutdown or by Restart Manager
			//
			// - From Windows shutdown: Windows will shut us down after we return 0 here
			// - From Restart Manager: Restart Manager only sends the message but will
			//   wait for us to shutdown ourselves
			//
			// So, we call exit here directly to align this behavior
			d.exitProcess(0)
		}
		return 0

	case userEventMsgID():
		if event, ok := d.thread.takeUserEvent(); ok {
			runner.sendEvent(tao.EventUser{Event: event})
		}
		sys.RedrawWindow(window, RDW_INTERNALPAINT)
		return 0

	case execMsgID():
		if function := d.thread.takeFunction(wparam); function != nil {
			err := ErrFunctionPanicked
			defer func() { function.finish(err) }()
			function.run()
			err = nil
		}
		sys.RedrawWindow(window, RDW_INTERNALPAINT)
		return 0

	case processNewEventsMsgID():
		sys.PostThreadMessage(runner.waitThreadID, cancelWaitUntilMsgID(), 0, 0)

		// if the control flow is WaitUntil, make sure the given moment has actually
		// passed before emitting NewEvents
		if c, ok := runner.controlFlow.(tao.ControlFlowWaitUntil); ok {
			var next MSG
			for sys.InstantNow().Compare(c.Instant) < 0 {
				if sys.PeekMessage(&next, 0, 0, 0, PM_NOREMOVE) {
					// This works around a "feature" in PeekMessageW. If the message
					// PeekMessageW gets is a WM_PAINT message that had RDW_INTERNALPAINT
					// set (i.e. doesn't have an update region), PeekMessageW will remove
					// that window from the redraw queue even though we told it not to
					// remove messages from the queue. We fix it by re-dispatching an
					// internal paint message to that window.
					if next.Message == WM_PAINT && !sys.GetUpdateRect(next.Hwnd) {
						sys.RedrawWindow(next.Hwnd, RDW_INTERNALPAINT)
					}
					break
				}
			}
		}
		runner.poll()
		sys.RedrawWindow(window, RDW_INTERNALPAINT)
		return 0
	}
	return sys.DefWindowProc(window, msg, wparam, lparam)
}

func handleRawInput(runner *eventLoopRunner, data *RAWINPUT) {
	deviceID := wrapDeviceID(data.Header.HDevice)
	send := func(event tao.DeviceEvent) { runner.sendEvent(tao.EventDevice{DeviceId: deviceID, Event: event}) }

	switch data.Header.DwType {
	case RIM_TYPEMOUSE:
		mouse := data.mouse()

		// MOUSE_MOVE_RELATIVE is 0, so upstream's has_flag is always true and absolute
		// positions are reported as motion, too.
		x := float64(mouse.LLastX)
		y := float64(mouse.LLastY)

		if x != 0 {
			send(tao.DeviceEventMotion{Axis: 0, Value: x})
		}
		if y != 0 {
			send(tao.DeviceEventMotion{Axis: 1, Value: y})
		}
		if x != 0 || y != 0 {
			send(tao.DeviceEventMouseMotion{Delta: [2]float64{x, y}})
		}

		if mouse.UsButtonFlags&RI_MOUSE_WHEEL != 0 {
			// UsButtonData must be interpreted as signed.
			delta := float32(int16(mouse.UsButtonData)) / WHEEL_DELTA
			send(tao.DeviceEventMouseWheel{Delta: tao.MouseScrollDeltaLineDelta{X: 0, Y: delta}})
		}

		// Left, middle, and right, respectively.
		for index, state := range rawMouseButtonState(mouse.UsButtonFlags) {
			if state != nil {
				// This gives us consistency with X11, since there doesn't seem to be
				// anything else reasonable to do for a mouse button ID.
				send(tao.DeviceEventButton{Button: tao.ButtonId(index + 1), State: *state})
			}
		}

	case RIM_TYPEKEYBOARD:
		keyboard := data.keyboard()

		pressed := keyboard.Message == WM_KEYDOWN || keyboard.Message == WM_SYSKEYDOWN
		released := keyboard.Message == WM_KEYUP || keyboard.Message == WM_SYSKEYUP
		if !pressed && !released {
			return
		}

		state := tao.ElementStateReleased
		if pressed {
			state = tao.ElementStatePressed
		}
		var extension uint16
		if keyboard.Flags&RI_KEY_E0 != 0 {
			extension = 0xE000
		} else if keyboard.Flags&RI_KEY_E1 != 0 {
			extension = 0xE100
		}
		var scancode uint16
		if keyboard.MakeCode == 0 {
			// In some cases (often with media keys) the device reports a scancode of 0
			// but a valid virtual key. In these cases we obtain the scancode from the
			// virtual key.
			scancode = uint16(sys.MapVirtualKey(uint32(keyboard.VKey), MAPVK_VK_TO_VSC_EX))
		} else {
			scancode = keyboard.MakeCode | extension
		}
		if scancode == 0xE11D || scancode == 0xE02A {
			// At the hardware (or driver?) level, pressing the Pause key is equivalent to
			// pressing Ctrl+NumLock.
			// This equvalence means that if the user presses Pause, the keyboard will
			// emit two subsequent keypresses:
			// 1, 0xE11D - Which is a left Ctrl (0x1D) with an extension flag (0xE100)
			// 2, 0x0045 - Which on its own can be interpreted as Pause
			//
			// There's another combination which isn't quite an equivalence:
			// PrtSc used to be Shift+Asterisk. This means that on some keyboards,
			// presssing PrtSc (print screen) produces the following sequence:
			// 1, 0xE02A - Which is a left shift (0x2A) with an extension flag (0xE000)
			// 2, 0xE037 - Which is a numpad multiply (0x37) with an exteion flag
			//             (0xE000). This on its own it can be interpreted as PrtSc
			//
			// For this reason, if we encounter the first keypress, we simply ignore it,
			// trusting that there's going to be another event coming, from which we can
			// extract the appropriate key.
			// For more on this, read the article by Raymond Chen, titled:
			// "Why does Ctrl+ScrollLock cancel dialogs?"
			// https://devblogs.microsoft.com/oldnewthing/20080211-00/?p=23503
			return
		}
		var code tao.KeyCode
		if keyboard.VKey == VK_NUMLOCK {
			// Historically, the NumLock and the Pause key were one and the same physical
			// key. The user could trigger Pause by pressing Ctrl+NumLock.
			// Now these are often physically separate and the two keys can be
			// differentiated by checking the extension flag of the scancode. NumLock is
			// 0xE045, Pause is 0x0045.
			//
			// However in this event, both keys are reported as 0x0045 even on modern
			// hardware. Therefore we use the virtual key instead to determine whether it's
			// a NumLock and set the KeyCode accordingly.
			code = tao.NewKeyCode(tao.KeyCodeKindNumLock)
		} else {
			code = KeyCodeFromScancode(uint32(scancode))
		}
		if keyboard.VKey == VK_SHIFT {
			switch code.Kind() {
			case tao.KeyCodeKindNumpadDecimal,
				tao.KeyCodeKindNumpad0,
				tao.KeyCodeKindNumpad1,
				tao.KeyCodeKindNumpad2,
				tao.KeyCodeKindNumpad3,
				tao.KeyCodeKindNumpad4,
				tao.KeyCodeKindNumpad5,
				tao.KeyCodeKindNumpad6,
				tao.KeyCodeKindNumpad7,
				tao.KeyCodeKindNumpad8,
				tao.KeyCodeKindNumpad9:
				// On Windows, holding the Shift key makes numpad keys behave as if NumLock
				// wasn't active. The way this is exposed to applications by the system is
				// that the application receives a fake key release event for the shift key
				// at the moment when the numpad key is pressed, just before receiving the
				// numpad key as well.
				//
				// The issue is that in the raw device event (here), the fake shift release
				// event reports the numpad key as the scancode. Unfortunately, the event
				// doesn't have any information to tell whether it's the left shift or the
				// right shift that needs to get the fake release (or press) event so we
				// don't forward this event to the application at all.
				//
				// For more on this, read the article by Raymond Chen, titled:
				// "The shift key overrides NumLock"
				// https://devblogs.microsoft.com/oldnewthing/20040906-00/?p=37953
				return
			}
		}
		send(tao.DeviceEventKey{Event: tao.RawKeyEvent{PhysicalKey: code, State: state}})
	}
}
