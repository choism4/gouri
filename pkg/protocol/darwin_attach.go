//go:build darwin && !ios

package protocol

import (
	"context"
	"errors"
	"sync"

	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/runtime/darwin"
	pureobjc "github.com/ebitengine/purego/objc"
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
		cancels: make(map[pureobjc.ID]context.CancelFunc),
	}
}

type darwinSchemeAdapter struct {
	router  *Router
	mu      sync.Mutex
	cancels map[pureobjc.ID]context.CancelFunc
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
	baseCtx := context.Background()
	if label := task.WindowLabel(); label != "" {
		baseCtx = ipc.WithWindowLabel(baseCtx, label)
	}

	if !a.router.isAsyncAsset(rawURL) {
		resp := a.router.Handle(baseCtx, method, rawURL, headers, body)
		_ = task.Respond(resp.StatusCode, resp.Headers, resp.Data)
		return
	}

	ctx, cancel := context.WithCancel(baseCtx)
	rawID := task.Raw()
	a.mu.Lock()
	a.cancels[rawID] = cancel
	a.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			a.mu.Lock()
			delete(a.cancels, rawID)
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
	rawID := task.Raw()
	a.mu.Lock()
	cancel := a.cancels[rawID]
	delete(a.cancels, rawID)
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}
