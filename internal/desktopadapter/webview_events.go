package desktopadapter

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
)

// NativePageEvent converts a Tauri notification without filtering load phases.
func NativePageEvent(label string, p tauri.PageLoadPayload) core.PageLoadEvent {
	e := core.PageLoadEvent{WindowLabel: label, Event: core.PageLoadStarted}
	if p.URL != nil {
		e.URL = p.URL.String()
	}
	if p.Event == rt.PageLoadEventFinished {
		e.Event = core.PageLoadFinished
	}
	return e
}

// Use the manager's callbacks. A portable observer may filter a Finished
// without a preceding Started, and lacks the identity of a child webview.
func (a *App) connectWebviewEvents(b *tauri.Builder) (*tauri.Builder, error) {
	var err error
	hooks := a.opts.Hooks.get()
	if fn := hooks.OnPermissionRequest; fn != nil {
		b, err = b.OnPermissionRequest(PermissionPolicy(fn))
		if err != nil {
			return nil, err
		}
	}
	if fn := hooks.ChannelInterceptor; fn != nil {
		b, err = b.ChannelInterceptor(func(sender ipc.Webview, callback ipc.CallbackFn, index int, body ipc.InvokeResponseBody) bool {
			// Migrated commands retain the originating document around the
			// native handle. Never reselect a webview by its current label.
			if doc, ok := sender.(channelDocument); ok {
				if !doc.IsRegistered() {
					return true
				}
				sender = doc.Webview
			}
			view, ok := sender.(*tauri.Webview)
			if !ok || view == nil {
				return false
			}
			return a.askBool("channel_interceptor_panic", func() bool { return fn(view, uint32(callback), index, body) })
		})
		if err != nil {
			return nil, err
		}
	}
	if fn := hooks.OnWebviewPageLoad; fn != nil {
		b, err = b.OnPageLoad(func(v *tauri.Webview, p tauri.PageLoadPayload) {
			a.tell("on_webview_page_load_panic", func() { fn(v, NativePageEvent(v.WindowLabel(), p)) })
		})
		if err != nil {
			return nil, err
		}
	}
	for _, fn := range hooks.WebviewEvents {
		b, err = b.OnWebviewEvent(func(v *tauri.Webview, e tauri.WebviewEvent) {
			a.tell("on_webview_event_panic", func() { fn(v, e) })
		})
		if err != nil {
			return nil, err
		}
	}
	return b, nil
}

// GuardViewCallback recovers a failed observer at the native boundary.
// The callbacks run on a native boundary. A failed navigation policy
// must not grant permission for the attempted navigation.
func GuardViewCallback(name string) {
	if r := recover(); r != nil {
		slog.Error(name, "panic", r)
	}
}

// NavigationURL gives a policy the same parsed components used by the
// webview and the protocol dispatcher. HasHost distinguishes no host
// from an empty host.
type NavigationURL interface {
	String() string
	AsStr() string
	Scheme() string
	Path() string
	HasHost() bool
	HostStr() string
	Port() (uint16, bool)
	PortOrKnownDefault() (uint16, bool)
	Query() (string, bool)
	Fragment() (string, bool)
}

// NavigationPolicy passes a snapshot of the parsed target to the application.
func NavigationPolicy(fn func(NavigationURL) bool) rt.NavigationHandler {
	return func(u *url.URL) bool {
		defer GuardViewCallback("on_window_navigation_panic")
		if u == nil {
			return false
		}
		snapshot := *u
		return fn(&snapshot)
	}
}
