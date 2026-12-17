//go:build windows

package protocol

import (
	"context"
	"errors"

	"github.com/choism4/gouri/pkg/ipc"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

// AttachWindows registers r as the "gouri" custom scheme handler on app.
// Must be called before app.CreateWindow / app.Run.
func AttachWindows(app *winrt.App, r *Router) error {
	if app == nil {
		return errors.New("protocol: windows app must not be nil")
	}
	if r == nil {
		return errors.New("protocol: router must not be nil")
	}
	app.RegisterSchemeHandler("gouri", WindowsSchemeHandler(r))
	return nil
}

// WithWindowsRouter returns a windows.Option that registers r for the "gouri" custom URL scheme.
func WithWindowsRouter(r *Router) winrt.Option {
	if r == nil {
		return nil
	}
	return winrt.WithSchemeHandler("gouri", WindowsSchemeHandler(r))
}

// WindowsSchemeHandler adapts Router into a windows.SchemeHandler compatible with
// WebView2's WebResourceRequested interception.
func WindowsSchemeHandler(r *Router) winrt.SchemeHandler {
	return &windowsSchemeAdapter{router: r}
}

type windowsSchemeAdapter struct {
	router *Router
}

func (a *windowsSchemeAdapter) StartURLSchemeTask(task winrt.SchemeTask) {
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

	go func() {
		resp := a.router.Handle(baseCtx, method, rawURL, headers, body)
		_ = task.Respond(resp.StatusCode, resp.Headers, resp.Data)
	}()
}

func (a *windowsSchemeAdapter) StopURLSchemeTask(winrt.SchemeTask) {}
