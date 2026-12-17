//go:build linux

package protocol

import (
	"context"
	"errors"

	"github.com/choism4/gouri/pkg/ipc"
	linuxrt "github.com/choism4/gouri/pkg/runtime/linux"
)

// AttachLinux registers r as the "gouri" custom scheme handler on app.
// Must be called before app.CreateWindow / app.Run.
func AttachLinux(app *linuxrt.App, r *Router) error {
	if app == nil {
		return errors.New("protocol: linux app must not be nil")
	}
	if r == nil {
		return errors.New("protocol: router must not be nil")
	}
	app.RegisterSchemeHandler("gouri", LinuxSchemeHandler(r))
	return nil
}

// WithLinuxRouter returns a linux.Option that registers r for the "gouri" custom URL scheme.
func WithLinuxRouter(r *Router) linuxrt.Option {
	if r == nil {
		return nil
	}
	return linuxrt.WithSchemeHandler("gouri", LinuxSchemeHandler(r))
}

// LinuxSchemeHandler adapts Router into a linux.SchemeHandler compatible with
// WebKitGTK's custom URI scheme registration.
func LinuxSchemeHandler(r *Router) linuxrt.SchemeHandler {
	return &linuxSchemeAdapter{router: r}
}

type linuxSchemeAdapter struct {
	router *Router
}

func (a *linuxSchemeAdapter) StartURLSchemeTask(task linuxrt.SchemeTask) {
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

func (a *linuxSchemeAdapter) StopURLSchemeTask(linuxrt.SchemeTask) {}
