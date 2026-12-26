//go:build darwin && !ios

package protocol

import (
	"context"
	"errors"
	"sync"

	darwin "github.com/choism4/gouri/internal/desktopapp" // pkg/runtime/darwin has its types, and imports this package
)

// AttachDarwin registers r as the "gouri" WKURLSchemeHandler on app.
// Must be called before app.CreateWindow / app.Run.
func AttachDarwin(app *darwin.App, r *Router) error {
	if app == nil {
		return errors.New("protocol: darwin app must not be nil")
	}
	if r == nil {
		return errors.New("protocol: router must not be nil")
	}
	app.RegisterSchemeHandler("gouri", DarwinSchemeHandler(r))
	return nil
}

// WithDarwinRouter returns a darwin.Option that registers r for the "gouri" custom URL scheme.
func WithDarwinRouter(r *Router) darwin.Option {
	if r == nil {
		return nil
	}
	return darwin.WithSchemeHandler("gouri", DarwinSchemeHandler(r))
}

// DarwinSchemeHandler adapts Router into a darwin.SchemeHandler compatible with
// WKWebViewConfiguration's WKURLSchemeHandler registration.
func DarwinSchemeHandler(r *Router) darwin.SchemeHandler {
	return &darwinSchemeAdapter{
		router:  r,
		cancels: make(map[darwin.SchemeTask]context.CancelFunc),
	}
}

type darwinSchemeAdapter struct {
	router  *Router
	mu      sync.Mutex
	cancels map[darwin.SchemeTask]context.CancelFunc
}

func (a *darwinSchemeAdapter) StartURLSchemeTask(task darwin.SchemeTask) {
	if task == nil {
		return
	}
	if a.router == nil {
		_ = task.Respond(500, map[string]string{"Content-Type": "text/plain; charset=utf-8"}, []byte("protocol router is nil"))
		return
	}

	rawURL := task.URL()
	method := task.Method()
	headers := task.Headers()
	body := task.Body()
	baseCtx := darwin.SchemeTaskContext(task)

	if !a.router.isAsyncAsset(rawURL) {
		resp := a.router.Handle(baseCtx, method, rawURL, headers, body)
		_ = task.Respond(resp.StatusCode, resp.Headers, resp.Data)
		return
	}

	ctx, cancel := context.WithCancel(baseCtx)
	a.mu.Lock()
	a.cancels[task] = cancel
	a.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			a.mu.Lock()
			delete(a.cancels, task)
			a.mu.Unlock()
		}()

		resp := a.router.Handle(ctx, method, rawURL, headers, body)
		if ctx.Err() != nil {
			return
		}
		_ = task.Respond(resp.StatusCode, resp.Headers, resp.Data)
	}()
}

func (a *darwinSchemeAdapter) StopURLSchemeTask(task darwin.SchemeTask) {
	if task == nil {
		return
	}
	a.mu.Lock()
	cancel := a.cancels[task]
	delete(a.cancels, task)
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}
