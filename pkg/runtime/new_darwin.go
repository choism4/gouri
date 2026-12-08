//go:build darwin

package runtime

import (
	"context"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin"
)

func newPlatformApp(opts AppOptions) (core.App, error) {
	var dOpts []darwin.Option
	if opts.Logger != nil {
		dOpts = append(dOpts, darwin.WithLogger(opts.Logger))
	}
	for _, js := range opts.InitScripts {
		dOpts = append(dOpts, darwin.WithInitScript(js))
	}
	if opts.Router != nil {
		dOpts = append(dOpts, darwin.WithRouter(opts.Router))
	}
	if opts.AssetProvider != nil {
		dOpts = append(dOpts, darwin.WithAssetProvider(opts.Scheme, opts.AssetProvider))
	}
	if opts.ProtocolHandler != nil {
		handlerFn := opts.ProtocolHandler
		asyncMode := opts.DevMode
		dOpts = append(dOpts, darwin.WithSchemeHandler(opts.Scheme, darwin.SchemeHandlerFunc(func(task darwin.SchemeTask) {
			if task == nil {
				return
			}
			run := func() {
				status, headers, body := handlerFn(context.Background(), task.Method(), task.URL(), task.Headers(), task.Body())
				_ = task.Respond(status, headers, body)
			}
			if asyncMode {
				go run()
				return
			}
			run()
		})))
	}
	if opts.SmokeTest {
		dOpts = append(dOpts, darwin.WithSmokeTest(opts.SmokeTimeout))
	}
	if opts.DevMode {
		dOpts = append(dOpts, darwin.WithDevMode(true))
	}
	if len(opts.MenuItems) > 0 {
		dOpts = append(dOpts, darwin.WithMenu(opts.MenuItems))
	}
	if opts.MenuHandler != nil {
		dOpts = append(dOpts, darwin.WithMenuHandler(opts.MenuHandler))
	}
	if opts.OnWindowCloseRequested != nil {
		dOpts = append(dOpts, darwin.WithOnWindowCloseRequested(opts.OnWindowCloseRequested))
	}
	if opts.OnExitRequested != nil {
		dOpts = append(dOpts, darwin.WithOnExitRequested(opts.OnExitRequested))
	}
	if opts.OnOpenURLs != nil {
		dOpts = append(dOpts, darwin.WithOnOpenURLs(opts.OnOpenURLs))
	}
	if opts.OnReopen != nil {
		dOpts = append(dOpts, darwin.WithOnReopen(opts.OnReopen))
	}
	return darwin.NewApp(dOpts...)
}
