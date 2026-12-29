//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// SchemeHandler answers the requests for a custom URL scheme. StartURLSchemeTask runs on the main thread and may answer
// later, from any goroutine. StopURLSchemeTask follows, on the main thread, if the window closes or WebKit
// stops the request before that.
type SchemeHandler interface {
	StartURLSchemeTask(task SchemeTask)
	StopURLSchemeTask(task SchemeTask)
}

// SchemeHandlerFunc is a SchemeHandler that does not care about a stop.
type SchemeHandlerFunc func(task SchemeTask)

// StartURLSchemeTask implements SchemeHandler.
func (f SchemeHandlerFunc) StartURLSchemeTask(task SchemeTask) { f(task) }

// StopURLSchemeTask implements SchemeHandler.
func (f SchemeHandlerFunc) StopURLSchemeTask(SchemeTask) {}

// scheme is what answers for a scheme: one of these.
type scheme struct {
	provider core.AssetProvider
	handler  SchemeHandler
	native   uintptr // an Objective-C object on macOS
}

// Content is what the application serves.
type Content struct {
	URISchemes map[string]tauri.AsyncProtocol
	DevMode    bool
	// Providers and Handlers are those of the options, by scheme.
	Providers map[string]core.AssetProvider
	Handlers  map[string]desktopadapter.AsyncSchemeHandler
	Order     []string // the schemes, in the order of the options
	// Binaries and LocalRoots belong to gouri://.
	Binaries       *ipc.BinaryRegistry
	LocalRoots     []string
	RequestContext func(webview string) (context.Context, error)
	Dispatch       func(fn func()) // on the main thread
	Logger         *slog.Logger
}

// Served is how a Content gets into the port.
type Served struct {
	Connect     func(*tauri.Builder, *tauri.Context, desktopadapter.Application) (*tauri.Builder, error)
	InitScripts []string // before those of the options
}

// Serve is internal/desktopadapter/publicassets.Serve.
type Serve func(Content, desktopadapter.Application) (Served, error)

// RegisterSchemeHandler sets the handler of a URL scheme, for example "gouri". Call it before the first CreateWindow
// and before Run: the webviews get the schemes when the application is built.
func (a *App) RegisterSchemeHandler(name string, handler SchemeHandler) {
	if name != "" && handler != nil {
		a.register(name, scheme{handler: handler})
	}
}

func (a *App) register(name string, s scheme) {
	name = strings.ToLower(strings.TrimSpace(name))
	a.mu.Lock()
	if _, known := a.schemes[name]; !known && !a.served {
		a.order = append(a.order, name)
	}
	native, late := a.native, a.served
	if !late {
		a.schemes[name] = s
	}
	a.mu.Unlock()
	if native && !late && name == "gouri" {
		a.platform.SetAppScheme()
	}
	if late {
		a.Logger().Error("scheme_handler_too_late", "scheme", name, "error", "register it before the first CreateWindow and before Run")
	}
}

// answersApp says whether there is anything of the application at gouri://.
func (a *App) answersApp() bool {
	_, ok := a.schemes["gouri"]
	return ok || a.set.binaries != nil || len(a.set.localRoots) > 0
}

func (a *App) content() Content {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.served = true
	c := Content{
		URISchemes: a.set.uriSchemes,
		DevMode:    a.set.settings.DevMode,
		Providers:  map[string]core.AssetProvider{},
		Handlers:   map[string]desktopadapter.AsyncSchemeHandler{},
		Order:      a.order,
		Binaries:   a.set.binaries,
		LocalRoots: a.set.localRoots,
		RequestContext: func(webview string) (context.Context, error) {
			return a.platform.RequestContext(webview)
		},
		Dispatch: a.DispatchMainAsync,
		Logger:   a.set.logger,
	}
	for name, s := range a.schemes {
		switch {
		case s.provider != nil:
			c.Providers[name] = s.provider
		case s.handler != nil:
			c.Handlers[name] = a.tasks(s.handler)
		}
	}
	return c
}

// tasks turns requests into tasks.
func (a *App) tasks(h SchemeHandler) desktopadapter.AsyncSchemeHandler {
	return a.tasksOn(h, a.DispatchMainAsync)
}

func (a *App) tasksOn(h SchemeHandler, dispatch func(func())) desktopadapter.AsyncSchemeHandler {
	return func(ctx context.Context, method, uri string, headers map[string]string, body []byte, respond func(int, map[string]string, []byte)) {
		t := &schemeTask{ctx: ctx, method: method, uri: uri, headers: headers, body: body, respond: respond, logger: a.Logger()}
		pending, ok := ctx.Value((*desktopadapter.AsyncSchemeHandler)(nil)).(context.Context)
		if !ok {
			pending = ctx
		}
		t.stop = context.AfterFunc(pending, func() {
			dispatch(func() {
				if t.finish() {
					defer a.recovered("scheme_stop_panic", "url", uri)
					h.StopURLSchemeTask(t)
				}
			})
		})
		defer func() {
			if r := recover(); r != nil {
				t.finish()
				a.Logger().Error("scheme_start_panic", "url", uri, "panic", fmt.Sprint(r))
				panic(r) // the answer is 500
			}
		}()
		h.StartURLSchemeTask(t)
	}
}

type schemeTask struct {
	ctx         context.Context
	method, uri string
	headers     map[string]string
	body        []byte
	respond     func(int, map[string]string, []byte)
	stop        func() bool
	logger      *slog.Logger

	mu   sync.Mutex
	done bool
}

var errTaskDone = errors.New("runtime: the request has its answer or was stopped")

// finish is true once.
func (t *schemeTask) finish() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	first := !t.done
	t.done = true
	return first
}

func (t *schemeTask) URL() string                { return t.uri }
func (t *schemeTask) Method() string             { return t.method }
func (t *schemeTask) Headers() map[string]string { return maps.Clone(t.headers) }
func (t *schemeTask) Body() []byte               { return t.body }
func (t *schemeTask) WindowLabel() string        { return ipc.NativeWindowLabelFromContext(t.ctx) }

func (t *schemeTask) Respond(status int, headers map[string]string, body []byte) error {
	// A stop already queued for the main thread owns the task.
	if !t.stop() || !t.finish() {
		return errTaskDone
	}
	if status == 0 {
		status = 200
	}
	t.respond(status, headers, body)
	return nil
}

// Fail answers with an error, whose text only the log gets.
func (t *schemeTask) Fail(err error) {
	if t.Respond(500, nil, nil) == nil {
		t.logger.Error("scheme_task_failed", "url", t.uri, "error", err)
	}
}

// SchemeTaskContext returns the context of a request: it ends with the window, and it knows the page that asked, for
// ipc.CheckAppResource and the functions like it.
func SchemeTaskContext(task SchemeTask) context.Context {
	if t, ok := task.(*schemeTask); ok && t.ctx != nil {
		return t.ctx
	}
	if task != nil { // one that a test of the application made
		return ipc.WithWindowLabel(context.Background(), task.WindowLabel())
	}
	return context.Background()
}

// InvokeKey is what the script of the application adds to its messages. For tests of pages that got hold of it.
func InvokeKey(a *App) string { return desktopadapter.InvokeKey(a.platform.App) }
