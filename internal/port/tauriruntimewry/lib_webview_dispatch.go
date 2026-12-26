// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: WryWebviewDispatcher.
//
// Departures:
//   - Reparent off the main thread does not hold the window ID while it waits. Upstream does, and then
//     both threads wait for each other if a handler of the webview needs the ID meanwhile. So the main
//     thread sets the new ID itself, before it answers: a call there must not find the old window.
//   - Reparent, CookiesForURL and MonitorFromPoint fail where upstream panics, if there is no answer.

package tauriruntimewry

import (
	"cmp"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// WryWebviewDispatcher is the handle to a webview. Its copies share the ID of the window.
type WryWebviewDispatcher struct {
	windowID  *windowIDCell
	webviewID WebviewID
	context   *Context
}

var _ tauriruntime.WebviewDispatch = WryWebviewDispatcher{}

func (d WryWebviewDispatcher) message(message WebviewMessage) Message {
	return MessageWebview{d.windowID.get(), d.webviewID, message, d.windowID}
}

func (d WryWebviewDispatcher) send(message WebviewMessage) error {
	return d.context.sendUserMessage(d.message(message))
}

func (d WryWebviewDispatcher) RunOnMainThread(f func()) error { return d.context.runOnMainThread(f) }

func (d WryWebviewDispatcher) OnWebviewEvent(f func(tauriruntime.WebviewEvent)) tauriruntime.WebviewEventID {
	id := d.context.nextWebviewEventID()
	if f != nil {
		_ = d.context.Proxy.send(d.message(WebviewMessageAddEventListener{ID: id, Listener: f}))
	}
	return id
}

func (d WryWebviewDispatcher) WithWebview(f func(webview any), dropped ...func()) error {
	signal := &dropSignal{dropped: dropped}
	if f == nil {
		signal.drop()
		return errNil("function")
	}
	run := func(webview any) {
		if signal.take() {
			f(webview)
		}
	}
	if d.context.system.OS() == OSIOS {
		if len(dropped) == 0 {
			return d.waitForBorrow(run)
		}
		return d.send(WebviewMessageWithWebview{dropSignal: signal, F: func(v any) {
			if _, refused := v.(invalidIOSBorrow); refused {
				signal.drop()
				return
			}
			run(v)
		}})
	}
	return d.send(WebviewMessageWithWebview{F: run, dropSignal: signal})
}

// waitForBorrow is WithWebview on iOS for a caller without a dropped function.
// A plugin waits for its callback. Upstream dropping the closure disconnects
// that receiver. Report a failed borrow instead of hanging. Acknowledge before
// f so the worker can participate in the callback.
func (d WryWebviewDispatcher) waitForBorrow(f func(webview any)) error {
	failure, err := webviewGetter(d, func(tx Reply[error]) WebviewMessage {
		return WebviewMessageWithWebview{ready: &tx, F: func(v any) {
			if invalid, ok := v.(invalidIOSBorrow); ok {
				tx.Send(invalid)
				return
			}
			tx.Send(nil)
			f(v)
		}}
	})
	if err != nil {
		return err
	}
	return failure
}

func (d WryWebviewDispatcher) OpenDevtools() {
	if d.context.devtools {
		_ = d.send(WebviewMessageOpenDevTools{})
	}
}

func (d WryWebviewDispatcher) CloseDevtools() {
	if d.context.devtools {
		_ = d.send(WebviewMessageCloseDevTools{})
	}
}

func (d WryWebviewDispatcher) IsDevtoolsOpen() (bool, error) {
	if !d.context.devtools {
		return false, tauriruntime.UnsupportedError{}
	}
	return webviewGetter(d, func(tx Reply[bool]) WebviewMessage { return WebviewMessageIsDevToolsOpen{Reply: tx} })
}

// Getters.

func (d WryWebviewDispatcher) URL() (string, error) {
	return webviewGetterResult(d, func(tx Reply[result[string]]) WebviewMessage { return WebviewMessageURL{Reply: tx} })
}

func (d WryWebviewDispatcher) Bounds() (tauriruntime.Rect, error) {
	return webviewGetterResult(d, func(tx Reply[result[tauriruntime.Rect]]) WebviewMessage {
		return WebviewMessageBounds{Reply: tx}
	})
}

func (d WryWebviewDispatcher) Position() (dpi.PhysicalPosition, error) {
	return webviewGetterResult(d, func(tx Reply[result[dpi.PhysicalPosition]]) WebviewMessage {
		return WebviewMessagePosition{Reply: tx}
	})
}

func (d WryWebviewDispatcher) Size() (dpi.PhysicalSize, error) {
	return webviewGetterResult(d, func(tx Reply[result[dpi.PhysicalSize]]) WebviewMessage {
		return WebviewMessageSize{Reply: tx}
	})
}

// Setters.

func (d WryWebviewDispatcher) Navigate(url *url.URL) error {
	if url == nil {
		return errNil("URL")
	}
	return d.send(WebviewMessageNavigate{URL: url})
}

func (d WryWebviewDispatcher) Reload() error { return d.send(WebviewMessageReload{}) }
func (d WryWebviewDispatcher) Print() error  { return d.send(WebviewMessagePrint{}) }
func (d WryWebviewDispatcher) Close() error  { return d.send(WebviewMessageClose{}) }

func (d WryWebviewDispatcher) SetBounds(bounds tauriruntime.Rect) error {
	if bounds.Position == nil || bounds.Size == nil {
		return errNil("position or size")
	}
	return d.send(WebviewMessageSetBounds{Bounds: bounds})
}

func (d WryWebviewDispatcher) SetSize(size dpi.Size) error {
	if size == nil {
		return errNil("size")
	}
	return d.send(WebviewMessageSetSize{Size: size})
}

func (d WryWebviewDispatcher) SetPosition(position dpi.Position) error {
	if position == nil {
		return errNil("position")
	}
	return d.send(WebviewMessageSetPosition{Position: position})
}

func (d WryWebviewDispatcher) SetFocus() error { return d.send(WebviewMessageSetFocus{}) }

func (d WryWebviewDispatcher) Reparent(windowID tauriruntime.WindowID) error {
	if !d.context.onMainThread() {
		d.windowID.reparenting.Lock()
		defer d.windowID.reparenting.Unlock()
	}
	moved, err := webviewGetter(d, func(tx Reply[error]) WebviewMessage {
		return WebviewMessageReparent{WindowID: windowID, cell: d.windowID, Reply: tx}
	})
	return cmp.Or(err, moved)
}

func (d WryWebviewDispatcher) CookiesForURL(url *url.URL) ([]tauriruntime.Cookie, error) {
	if url == nil {
		return nil, errNil("URL")
	}
	return webviewGetterResult(d, func(tx Reply[result[[]tauriruntime.Cookie]]) WebviewMessage {
		return WebviewMessageCookiesForURL{URL: url, Reply: tx}
	})
}

func (d WryWebviewDispatcher) Cookies() ([]tauriruntime.Cookie, error) {
	return webviewGetterResult(d, func(tx Reply[result[[]tauriruntime.Cookie]]) WebviewMessage {
		return WebviewMessageCookies{Reply: tx}
	})
}

func (d WryWebviewDispatcher) SetCookie(cookie tauriruntime.Cookie) error {
	return d.send(WebviewMessageSetCookie{Cookie: cookie})
}

func (d WryWebviewDispatcher) DeleteCookie(cookie tauriruntime.Cookie) error {
	return d.send(WebviewMessageDeleteCookie{Cookie: cookie})
}

func (d WryWebviewDispatcher) SetAutoResize(autoResize bool) error {
	return d.send(WebviewMessageSetAutoResize{AutoResize: autoResize})
}

func (d WryWebviewDispatcher) EvalScript(script string) error {
	return d.send(WebviewMessageEvaluateScript{Script: script})
}

func (d WryWebviewDispatcher) EvalScriptWithCallback(script string, callback func(string)) error {
	if callback == nil {
		return errNil("callback")
	}
	return d.send(WebviewMessageEvaluateScriptWithCallback{Script: script, Callback: callback})
}

func (d WryWebviewDispatcher) SetZoom(scaleFactor float64) error {
	return d.send(WebviewMessageSetZoom{ScaleFactor: scaleFactor})
}

func (d WryWebviewDispatcher) ClearAllBrowsingData() error {
	return d.send(WebviewMessageClearAllBrowsingData{})
}

func (d WryWebviewDispatcher) Hide() error { return d.send(WebviewMessageHide{}) }
func (d WryWebviewDispatcher) Show() error { return d.send(WebviewMessageShow{}) }

func (d WryWebviewDispatcher) SetBackgroundColor(color *tauriutils.Color) error {
	return d.send(WebviewMessageSetBackgroundColor{Color: clonePtr(color)})
}
