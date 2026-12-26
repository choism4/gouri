// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: the messages to the main thread and the getter
// macros.
//
// Changed in form, not in behaviour:
//   - An enum is an interface with a struct per variant.
//   - A message with an answer embeds a Reply, which is both ends of the channel. Dropping the message
//     hangs up. Go has no drop, so whoever is done with a message calls dropMessage.
//   - CreateWebview and CreateWindow carry the pending value next to the closure, as a dropped closure
//     drops what it holds.
//   - The variants of the feature tracing are missing: EvaluateScript with a channel and a span.

package tauriruntimewry

import (
	"sync"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// WebviewID identifies a webview of the runtime. It is never used again.
type WebviewID = uint32

// Reply is an mpsc channel for one answer.
type Reply[T any] struct {
	answer chan T
	once   *sync.Once
}

// NewReply is channel().
func NewReply[T any]() Reply[T] { return Reply[T]{make(chan T, 1), new(sync.Once)} }

// Send answers. Only the first answer counts.
func (r Reply[T]) Send(answer T) {
	r.once.Do(func() {
		r.answer <- answer
		close(r.answer)
	})
}

// drop is the drop of the sender: a receiver without an answer stops waiting.
func (r Reply[T]) drop() { r.once.Do(func() { close(r.answer) }) }

// recv waits for the answer.
func (r Reply[T]) recv() (T, error) {
	answer, ok := <-r.answer
	if !ok {
		return answer, tauriruntime.FailedToReceiveMessageError{}
	}
	return answer, nil
}

// Recv is the receiver of the channel, for a message that another package has made.
func (r Reply[T]) Recv() (T, error) { return r.recv() }

// dropSignal makes sure that of a closure and the functions for its drop only the first counts, whatever
// a System or a plugin does with them. Nil tells nobody.
type dropSignal struct {
	once    sync.Once
	dropped []func()
}

// take says whether the closure may run now.
func (s *dropSignal) take() (first bool) {
	s.once.Do(func() { first = true })
	return first
}

func (s *dropSignal) drop() {
	if s != nil {
		s.once.Do(func() {
			for _, f := range s.dropped {
				if f != nil {
					f()
				}
			}
		})
	}
}

// result is the Result<T> that some getters answer with.
type result[T any] struct {
	value T
	err   error
}

// dropMessage drops what a message holds. It may be called for one that was handled.
func dropMessage(message Message) {
	var part any = message
	switch m := message.(type) {
	case MessageWindow:
		part = m.Message
	case MessageWebview:
		part = m.Message
	case MessageEventLoopWindowTarget:
		part = m.Message
	case MessageApplication:
		part = m.Message
	}
	if d, ok := part.(interface{ drop() }); ok {
		d.drop()
	}
}

// DropMessage is the drop of a message that another package has made and does not send.
func DropMessage(message Message) { dropMessage(message) }

// getter sends the message made with a new channel and waits for the answer.
func getter[T any](c *Context, message func(tx Reply[T]) Message) (T, error) {
	tx := NewReply[T]()
	if err := c.sendUserMessage(message(tx)); err != nil {
		var none T
		return none, err
	}
	return tx.recv()
}

// getterResult is getter(…)?: the answer is a Result itself.
func getterResult[T any](c *Context, message func(tx Reply[result[T]]) Message) (T, error) {
	r, err := getter(c, message)
	if err != nil {
		return r.value, err
	}
	return r.value, r.err
}

func windowGetter[T any](d WryWindowDispatcher, message func(tx Reply[T]) WindowMessage) (T, error) {
	return getter(d.context, func(tx Reply[T]) Message { return MessageWindow{d.windowID, message(tx)} })
}

func windowGetterResult[T any](d WryWindowDispatcher, message func(tx Reply[result[T]]) WindowMessage) (T, error) {
	return getterResult(d.context, func(tx Reply[result[T]]) Message { return MessageWindow{d.windowID, message(tx)} })
}

func eventLoopWindowGetter[T any](h WryHandle, message func(tx Reply[T]) EventLoopWindowTargetMessage) (T, error) {
	return getter(h.context, func(tx Reply[T]) Message { return MessageEventLoopWindowTarget{message(tx)} })
}

func webviewGetter[T any](d WryWebviewDispatcher, message func(tx Reply[T]) WebviewMessage) (T, error) {
	return getter(d.context, func(tx Reply[T]) Message {
		return d.message(message(tx))
	})
}

func webviewGetterResult[T any](d WryWebviewDispatcher, message func(tx Reply[result[T]]) WebviewMessage) (T, error) {
	return getterResult(d.context, func(tx Reply[result[T]]) Message {
		return d.message(message(tx))
	})
}

// Message is what the runtime sends to its event loop.
type Message interface{ message() }

type (
	// MessageTask runs a function.
	MessageTask struct{ Task func() }
	// MessageRelease gives back an object of the main thread. It is not in tauri-runtime-wry, where an
	// object is dropped with its message. If the loop ends first, Release runs then.
	MessageRelease struct{ Release func() }
	// MessageSetActivationPolicy is for macOS.
	MessageSetActivationPolicy struct {
		ActivationPolicy tauriruntime.ActivationPolicy
	}
	// MessageSetDockVisibility is for macOS.
	MessageSetDockVisibility struct{ Visible bool }
	// MessageRequestExit is only for the event loop.
	MessageRequestExit struct{ Code int32 }
	// MessageApplication is about the application.
	MessageApplication struct{ Message ApplicationMessage }
	// MessageWindow is for a window.
	MessageWindow struct {
		WindowID tauriruntime.WindowID
		Message  WindowMessage
	}
	// MessageWebview is for a webview.
	MessageWebview struct {
		WindowID  tauriruntime.WindowID
		WebviewID WebviewID
		Message   WebviewMessage
		parent    *windowIDCell // dispatcher commands follow the view across a move
	}
	// MessageEventLoopWindowTarget is about the event loop.
	MessageEventLoopWindowTarget struct {
		Message EventLoopWindowTargetMessage
	}
	// MessageCreateWebview creates a webview in a window.
	MessageCreateWebview struct {
		WindowID tauriruntime.WindowID
		handler  createWebviewClosure
		pending  *tauriruntime.PendingWebview
		Reply[error]
	}
	// MessageCreateWindow creates a window.
	MessageCreateWindow struct {
		WindowID tauriruntime.WindowID
		handler  createWindowClosure
		pending  *tauriruntime.PendingWindow
		Reply[error]
	}
	// MessageCreateRawWindow creates a window that only has a tao window builder.
	MessageCreateRawWindow struct {
		WindowID tauriruntime.WindowID
		Handler  func() (string, TaoWindowBuilder)
		Reply[result[WeakWindow]]
	}
	// MessageUserEvent is an event of the application.
	MessageUserEvent struct{ Event tauriruntime.UserEvent }
)

type (
	createWindowClosure  func(eventLoop tao.EventLoopWindowTarget) (*windowWrapper, error)
	createWebviewClosure func(window *sharedWindow, options createWebviewOptions) (*webviewWrapper, error)
)

// createWebviewOptions are CreateWebviewOptions.
type createWebviewOptions struct {
	focusedWebview *focusCell // Windows
}

func (MessageTask) message()                  {}
func (MessageRelease) message()               {}
func (MessageSetActivationPolicy) message()   {}
func (MessageSetDockVisibility) message()     {}
func (MessageRequestExit) message()           {}
func (MessageApplication) message()           {}
func (MessageWindow) message()                {}
func (MessageWebview) message()               {}
func (MessageEventLoopWindowTarget) message() {}
func (MessageCreateWebview) message()         {}
func (MessageCreateWindow) message()          {}
func (MessageCreateRawWindow) message()       {}
func (MessageUserEvent) message()             {}

func (m MessageCreateWebview) drop() {
	m.pending.Close()
	m.Reply.drop()
}

func (m MessageCreateWindow) drop() {
	m.pending.Close()
	m.Reply.drop()
}

// ApplicationMessage is about the application (macOS and iOS).
type ApplicationMessage interface{ applicationMessage() }

type (
	// ApplicationMessageShow is for macOS.
	ApplicationMessageShow struct{}
	// ApplicationMessageHide is for macOS.
	ApplicationMessageHide struct{}
	// ApplicationMessageFetchDataStoreIdentifiers is for macOS and iOS.
	ApplicationMessageFetchDataStoreIdentifiers struct {
		Callback func([][16]byte)
		reply    Reply[error] // whether WebKit accepted the callback
	}
	// ApplicationMessageRemoveDataStore is for macOS and iOS.
	ApplicationMessageRemoveDataStore struct {
		UUID     [16]byte
		Callback func(error)
	}
)

func (ApplicationMessageShow) applicationMessage()                      {}
func (ApplicationMessageHide) applicationMessage()                      {}
func (ApplicationMessageFetchDataStoreIdentifiers) applicationMessage() {}
func (ApplicationMessageRemoveDataStore) applicationMessage()           {}

func (m ApplicationMessageFetchDataStoreIdentifiers) drop() {
	if m.reply.answer != nil {
		m.reply.drop()
	}
}

// EventLoopWindowTargetMessage is about the event loop.
type EventLoopWindowTargetMessage interface{ eventLoopWindowTargetMessage() }

type (
	EventLoopWindowTargetMessageCursorPosition struct {
		Reply[result[dpi.PhysicalPositionF64]]
	}
	EventLoopWindowTargetMessagePrimaryMonitor struct {
		Reply[*tauriruntime.Monitor]
	}
	EventLoopWindowTargetMessageMonitorFromPoint struct {
		Reply[*tauriruntime.Monitor]
		X, Y float64
	}
	EventLoopWindowTargetMessageAvailableMonitors struct {
		Reply[[]tauriruntime.Monitor]
	}
	EventLoopWindowTargetMessageSetTheme             struct{ Theme *tauriutils.Theme }
	EventLoopWindowTargetMessageSetDeviceEventFilter struct {
		Filter tauriruntime.DeviceEventFilter
	}
)

func (EventLoopWindowTargetMessageCursorPosition) eventLoopWindowTargetMessage()       {}
func (EventLoopWindowTargetMessagePrimaryMonitor) eventLoopWindowTargetMessage()       {}
func (EventLoopWindowTargetMessageMonitorFromPoint) eventLoopWindowTargetMessage()     {}
func (EventLoopWindowTargetMessageAvailableMonitors) eventLoopWindowTargetMessage()    {}
func (EventLoopWindowTargetMessageSetTheme) eventLoopWindowTargetMessage()             {}
func (EventLoopWindowTargetMessageSetDeviceEventFilter) eventLoopWindowTargetMessage() {}

// SynthesizedWindowEvent is a window event that comes from a webview.
type SynthesizedWindowEvent interface{ synthesizedWindowEvent() }

type (
	SynthesizedWindowEventFocused  struct{ Focused bool }
	SynthesizedWindowEventDragDrop struct{ Event tauriruntime.DragDropEvent }
)

func (SynthesizedWindowEventFocused) synthesizedWindowEvent()  {}
func (SynthesizedWindowEventDragDrop) synthesizedWindowEvent() {}

// WindowMessage is for a window.
type WindowMessage interface{ windowMessage() }

// isWindowMessage marks the variants of WindowMessage.
type isWindowMessage struct{}

func (isWindowMessage) windowMessage() {}

type (
	WindowMessageAddEventListener struct {
		isWindowMessage
		ID       tauriruntime.WindowEventID
		Listener WindowEventHandler
	}

	// Getters.

	WindowMessageScaleFactor struct {
		isWindowMessage
		Reply[float64]
	}
	WindowMessageInnerPosition struct {
		isWindowMessage
		Reply[result[dpi.PhysicalPosition]]
	}
	WindowMessageOuterPosition struct {
		isWindowMessage
		Reply[result[dpi.PhysicalPosition]]
	}
	WindowMessageInnerSize struct {
		isWindowMessage
		Reply[dpi.PhysicalSize]
	}
	WindowMessageOuterSize struct {
		isWindowMessage
		Reply[dpi.PhysicalSize]
	}
	WindowMessageIsFullscreen struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsMinimized struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsMaximized struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsFocused struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsDecorated struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsResizable struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsMaximizable struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsMinimizable struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsClosable struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsVisible struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageTitle struct {
		isWindowMessage
		Reply[string]
	}
	WindowMessageCurrentMonitor struct {
		isWindowMessage
		Reply[*tauriruntime.Monitor]
	}
	WindowMessagePrimaryMonitor struct {
		isWindowMessage
		Reply[*tauriruntime.Monitor]
	}
	WindowMessageMonitorFromPoint struct {
		isWindowMessage
		Reply[*tauriruntime.Monitor]
		X, Y float64
	}
	WindowMessageAvailableMonitors struct {
		isWindowMessage
		Reply[[]tauriruntime.Monitor]
	}
	// WindowMessageGTKWindow and WindowMessageGTKBox are for Linux.
	WindowMessageGTKWindow struct {
		isWindowMessage
		Reply[any]
	}
	WindowMessageGTKBox struct {
		isWindowMessage
		Reply[any]
	}
	// WindowMessageActivityName is for Android.
	WindowMessageActivityName struct {
		isWindowMessage
		Reply[string]
	}
	// WindowMessageSceneIdentifier is for iOS.
	WindowMessageSceneIdentifier struct {
		isWindowMessage
		Reply[string]
	}
	WindowMessageRawWindowHandle struct {
		isWindowMessage
		Reply[result[any]]
	}
	WindowMessageTheme struct {
		isWindowMessage
		Reply[tauriutils.Theme]
	}
	WindowMessageIsEnabled struct {
		isWindowMessage
		Reply[bool]
	}
	WindowMessageIsAlwaysOnTop struct {
		isWindowMessage
		Reply[bool]
	}

	// Setters.

	WindowMessageCenter               struct{ isWindowMessage }
	WindowMessageRequestUserAttention struct {
		isWindowMessage
		RequestType *tauriruntime.UserAttentionType
	}
	WindowMessageSetEnabled struct {
		isWindowMessage
		Enabled bool
	}
	WindowMessageSetResizable struct {
		isWindowMessage
		Resizable bool
	}
	WindowMessageSetMaximizable struct {
		isWindowMessage
		Maximizable bool
	}
	WindowMessageSetMinimizable struct {
		isWindowMessage
		Minimizable bool
	}
	WindowMessageSetClosable struct {
		isWindowMessage
		Closable bool
	}
	WindowMessageSetTitle struct {
		isWindowMessage
		Title string
	}
	WindowMessageMaximize   struct{ isWindowMessage }
	WindowMessageUnmaximize struct{ isWindowMessage }
	WindowMessageMinimize   struct{ isWindowMessage }
	WindowMessageUnminimize struct{ isWindowMessage }
	WindowMessageShow       struct{ isWindowMessage }
	WindowMessageHide       struct{ isWindowMessage }
	// WindowMessageClose and WindowMessageDestroy are only for the event loop.
	WindowMessageClose          struct{ isWindowMessage }
	WindowMessageDestroy        struct{ isWindowMessage }
	WindowMessageSetDecorations struct {
		isWindowMessage
		Decorations bool
	}
	WindowMessageSetShadow struct {
		isWindowMessage
		Enable bool
	}
	WindowMessageSetAlwaysOnBottom struct {
		isWindowMessage
		AlwaysOnBottom bool
	}
	WindowMessageSetAlwaysOnTop struct {
		isWindowMessage
		AlwaysOnTop bool
	}
	WindowMessageSetVisibleOnAllWorkspaces struct {
		isWindowMessage
		VisibleOnAllWorkspaces bool
	}
	WindowMessageSetContentProtected struct {
		isWindowMessage
		Protected bool
	}
	WindowMessageSetSize struct {
		isWindowMessage
		Size dpi.Size
	}
	WindowMessageSetMinSize struct {
		isWindowMessage
		Size dpi.Size
	}
	WindowMessageSetMaxSize struct {
		isWindowMessage
		Size dpi.Size
	}
	WindowMessageSetSizeConstraints struct {
		isWindowMessage
		Constraints tauriruntime.WindowSizeConstraints
	}
	WindowMessageSetPosition struct {
		isWindowMessage
		Position dpi.Position
	}
	WindowMessageSetFullscreen struct {
		isWindowMessage
		Fullscreen bool
	}
	WindowMessageSetFullscreenOnMonitor struct {
		isWindowMessage
		Position dpi.PhysicalPositionF64
	}
	// WindowMessageSetSimpleFullscreen is for macOS.
	WindowMessageSetSimpleFullscreen struct {
		isWindowMessage
		Enable bool
	}
	WindowMessageSetFocus     struct{ isWindowMessage }
	WindowMessageSetFocusable struct {
		isWindowMessage
		Focusable bool
	}
	WindowMessageSetIcon struct {
		isWindowMessage
		Icon tao.Icon
	}
	WindowMessageSetSkipTaskbar struct {
		isWindowMessage
		Skip bool
	}
	WindowMessageSetCursorGrab struct {
		isWindowMessage
		Grab bool
	}
	WindowMessageSetCursorVisible struct {
		isWindowMessage
		Visible bool
	}
	WindowMessageSetCursorIcon struct {
		isWindowMessage
		Icon tauriruntime.CursorIcon
	}
	WindowMessageSetCursorPosition struct {
		isWindowMessage
		Position dpi.Position
	}
	WindowMessageSetIgnoreCursorEvents struct {
		isWindowMessage
		Ignore bool
	}
	WindowMessageSetBadgeCount struct {
		isWindowMessage
		Count           *int64
		DesktopFilename *string
	}
	WindowMessageSetBadgeLabel struct {
		isWindowMessage
		Label *string
	}
	WindowMessageSetOverlayIcon struct {
		isWindowMessage
		Icon *tao.Icon
	}
	WindowMessageSetProgressBar struct {
		isWindowMessage
		State tauriruntime.ProgressBarState
	}
	WindowMessageSetTitleBarStyle struct {
		isWindowMessage
		Style tauriutils.TitleBarStyle
	}
	WindowMessageSetTrafficLightPosition struct {
		isWindowMessage
		Position dpi.Position
	}
	WindowMessageSetTheme struct {
		isWindowMessage
		Theme *tauriutils.Theme
	}
	WindowMessageSetBackgroundColor struct {
		isWindowMessage
		Color *tauriutils.Color
	}
	WindowMessageDragWindow       struct{ isWindowMessage }
	WindowMessageResizeDragWindow struct {
		isWindowMessage
		Direction tauriruntime.ResizeDirection
	}
	WindowMessageRequestRedraw struct{ isWindowMessage }
)

func (m WindowMessageSetIcon) drop()        { m.Icon.Close() }
func (m WindowMessageSetOverlayIcon) drop() { m.Icon.Close() }

// WebviewMessage is for a webview.
type WebviewMessage interface{ webviewMessage() }

// isWebviewMessage marks the variants of WebviewMessage.
type isWebviewMessage struct{}

func (isWebviewMessage) webviewMessage() {}

type (
	WebviewMessageAddEventListener struct {
		isWebviewMessage
		ID       tauriruntime.WebviewEventID
		Listener WebviewEventHandler
	}
	WebviewMessageEvaluateScript struct {
		isWebviewMessage
		Script string
	}
	WebviewMessageEvaluateScriptWithCallback struct {
		isWebviewMessage
		Script   string
		Callback func(string)
	}
	WebviewMessageCookiesForURL struct {
		isWebviewMessage
		URL *url.URL
		Reply[result[[]tauriruntime.Cookie]]
	}
	WebviewMessageCookies struct {
		isWebviewMessage
		Reply[result[[]tauriruntime.Cookie]]
	}
	WebviewMessageSetCookie struct {
		isWebviewMessage
		Cookie tauriruntime.Cookie
	}
	WebviewMessageDeleteCookie struct {
		isWebviewMessage
		Cookie tauriruntime.Cookie
	}
	// WebviewMessageWebviewEvent and WebviewMessageSynthesizedWindowEvent are only for the event loop.
	WebviewMessageWebviewEvent struct {
		isWebviewMessage
		Event tauriruntime.WebviewEvent
	}
	WebviewMessageSynthesizedWindowEvent struct {
		isWebviewMessage
		Event SynthesizedWindowEvent
	}
	WebviewMessageNavigate struct {
		isWebviewMessage
		URL *url.URL
	}
	WebviewMessageReload      struct{ isWebviewMessage }
	WebviewMessagePrint       struct{ isWebviewMessage }
	WebviewMessageClose       struct{ isWebviewMessage }
	WebviewMessageShow        struct{ isWebviewMessage }
	WebviewMessageHide        struct{ isWebviewMessage }
	WebviewMessageSetPosition struct {
		isWebviewMessage
		Position dpi.Position
	}
	WebviewMessageSetSize struct {
		isWebviewMessage
		Size dpi.Size
	}
	WebviewMessageSetBounds struct {
		isWebviewMessage
		Bounds tauriruntime.Rect
	}
	WebviewMessageSetFocus struct{ isWebviewMessage }
	WebviewMessageReparent struct {
		isWebviewMessage
		WindowID tauriruntime.WindowID
		// cell is the window of the dispatcher, which follows the webview.
		cell *windowIDCell
		Reply[error]
	}
	WebviewMessageSetAutoResize struct {
		isWebviewMessage
		AutoResize bool
	}
	WebviewMessageSetZoom struct {
		isWebviewMessage
		ScaleFactor float64
	}
	WebviewMessageSetBackgroundColor struct {
		isWebviewMessage
		Color *tauriutils.Color
	}
	WebviewMessageClearAllBrowsingData struct{ isWebviewMessage }

	// Getters.

	WebviewMessageURL struct {
		isWebviewMessage
		Reply[result[string]]
	}
	WebviewMessageBounds struct {
		isWebviewMessage
		Reply[result[tauriruntime.Rect]]
	}
	WebviewMessagePosition struct {
		isWebviewMessage
		Reply[result[dpi.PhysicalPosition]]
	}
	WebviewMessageSize struct {
		isWebviewMessage
		Reply[result[dpi.PhysicalSize]]
	}
	WebviewMessageWithWebview struct {
		isWebviewMessage
		F     func(webview any)
		ready *Reply[error] // set on iOS for a caller without a dropped function
		*dropSignal
	}

	// Devtools.

	WebviewMessageOpenDevTools   struct{ isWebviewMessage }
	WebviewMessageCloseDevTools  struct{ isWebviewMessage }
	WebviewMessageIsDevToolsOpen struct {
		isWebviewMessage
		Reply[bool]
	}
)

// A dropped callback must wake a plugin that is waiting for registration.
func (m WebviewMessageWithWebview) drop() {
	m.dropSignal.drop()
	if m.ready != nil {
		m.ready.drop()
	}
}
