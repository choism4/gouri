//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
)

// RunEvent is one event delivered by the desktop application's event loop.
// Use a type switch on the RunEvent variants below.
type RunEvent interface{ runEvent() }

// RunEventHandler corresponds to the callback passed to App::run and
// App::run_return. It runs synchronously, after plugin event handlers.
type RunEventHandler func(AppHandle, RunEvent)

// WithRunEvent installs the application's run callback. The last option
// wins. Ready follows setup. Exit precedes final cleanup.
func WithRunEvent(fn RunEventHandler) AppOption {
	return func(o *AppOptions) { o.RunEvent = fn }
}

// RunReturn runs an app from NewApp on the main thread. It returns a
// requested exit code to the caller instead of terminating the process
// on a nonzero code. The app can only be run once.
func RunReturn(app core.App) (int32, error) {
	a, ok := app.(*desktopapp.App)
	if !ok || a == nil {
		return 0, errors.New("run_return: expected a desktop application")
	}
	return a.RunReturn()
}

type RunEventReady struct{}
type RunEventResumed struct{}
type RunEventMainEventsCleared struct{}
type RunEventExit struct{}

// RestartExitCode is reserved for a restart. Such an exit cannot be prevented.
const RestartExitCode = tauri.RestartExitCode

// RunEventExitRequested carries the requested process status. Code is nil
// when the last window was destroyed. PreventExit must be called before
// the callback returns.
type RunEventExitRequested struct {
	Code    *int32
	request tauri.RunEvent
}

func (e RunEventExitRequested) PreventExit() error { return e.request.PreventExit() }

type RunEventWindowEvent struct {
	Label string
	Event WindowEvent
}
type RunEventWebviewEvent struct {
	Label string
	Event WebviewEvent
}
type RunEventMenuEvent struct{ ID string }
type RunEventTrayIconEvent struct{ Event TrayIconEvent }
type RunEventOpened struct{ URLs []string }
type RunEventReopen struct{ HasVisibleWindows bool }

func (RunEventReady) runEvent()             {}
func (RunEventResumed) runEvent()           {}
func (RunEventMainEventsCleared) runEvent() {}
func (RunEventExit) runEvent()              {}
func (RunEventExitRequested) runEvent()     {}
func (RunEventWindowEvent) runEvent()       {}
func (RunEventWebviewEvent) runEvent()      {}
func (RunEventMenuEvent) runEvent()         {}
func (RunEventTrayIconEvent) runEvent()     {}
func (RunEventOpened) runEvent()            {}
func (RunEventReopen) runEvent()            {}

func nativeRunHandler(fn RunEventHandler) tauri.RunCallback {
	return func(app *tauri.AppHandle, event tauri.RunEvent) {
		var translated RunEvent
		switch e := event.Runtime.(type) {
		case rt.RunEventReady:
			translated = RunEventReady{}
		case rt.RunEventResumed:
			translated = RunEventResumed{}
		case rt.RunEventMainEventsCleared:
			translated = RunEventMainEventsCleared{}
		case rt.RunEventExit:
			translated = RunEventExit{}
		case rt.RunEventExitRequested:
			// Rust hands out a copy. Changes to Code must not affect a restart
			// or the subsequent handling of this event by the adapter.
			var code *int32
			if e.Code != nil {
				value := *e.Code
				code = &value
			}
			translated = RunEventExitRequested{Code: code, request: event}
		case rt.RunEventWindowEvent:
			translated = RunEventWindowEvent{e.Label, e.Event}
		case rt.RunEventWebviewEvent:
			translated = RunEventWebviewEvent{e.Label, e.Event}
		case rt.RunEventOpened:
			urls := make([]string, len(e.URLs))
			for i, u := range e.URLs {
				urls[i] = u.AsStr()
			}
			translated = RunEventOpened{urls}
		case rt.RunEventReopen:
			translated = RunEventReopen{e.HasVisibleWindows}
		case rt.RunEventUserEvent:
			switch u := e.Event.(type) {
			case tauri.MenuEvent:
				translated = RunEventMenuEvent{u.ID}
			case tauri.TrayIconEvent:
				translated = RunEventTrayIconEvent{u}
			}
		}
		// Private task notifications have no counterpart in tauri::RunEvent.
		if translated != nil {
			fn(appHandle{app}, translated)
		}
	}
}
