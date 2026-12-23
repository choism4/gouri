//go:build darwin && !ios && !gouri_port

package runtime

import (
	"context"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/runtime/darwin"
)

func newPlatformApp(opts AppOptions) (core.App, error) {
	return darwin.NewApp(platformOptions(opts)...)
}

func platformOptions(opts AppOptions) []darwin.Option {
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
	if opts.DirectIPCHandler != nil {
		dOpts = append(dOpts, darwin.WithDirectIPCHandler(opts.DirectIPCHandler))
	}
	if opts.AssetProvider != nil {
		dOpts = append(dOpts, darwin.WithAssetProvider(opts.Scheme, opts.AssetProvider))
	}
	if opts.ProtocolHandler != nil {
		dOpts = append(dOpts, darwin.WithSchemeHandler(opts.Scheme, schemeAdapter(opts.ProtocolHandler, opts.DevMode)))
	}
	for scheme, fn := range opts.ExtraProtocolHandlers {
		dOpts = append(dOpts, darwin.WithSchemeHandler(scheme, schemeAdapter(fn, opts.DevMode)))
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
	if opts.UserAgent != "" {
		dOpts = append(dOpts, darwin.WithUserAgent(opts.UserAgent))
	}
	if opts.OnNavigation != nil {
		dOpts = append(dOpts, darwin.WithOnNavigation(opts.OnNavigation))
	}
	if opts.OnPageLoad != nil {
		dOpts = append(dOpts, darwin.WithOnPageLoad(opts.OnPageLoad))
	}
	if opts.OnDownload != nil {
		dOpts = append(dOpts, darwin.WithOnDownload(opts.OnDownload))
	}
	if opts.OnWindowFocusChanged != nil {
		dOpts = append(dOpts, darwin.WithOnWindowFocusChanged(opts.OnWindowFocusChanged))
	}
	if opts.OnWindowResized != nil {
		dOpts = append(dOpts, darwin.WithOnWindowResized(opts.OnWindowResized))
	}
	if opts.OnWindowDestroyed != nil {
		dOpts = append(dOpts, darwin.WithOnWindowDestroyed(opts.OnWindowDestroyed))
	}
	if opts.OnWindowLiveResize != nil {
		dOpts = append(dOpts, darwin.WithOnWindowLiveResize(opts.OnWindowLiveResize))
	}
	if opts.OnWindowDPIChanged != nil {
		dOpts = append(dOpts, darwin.WithOnWindowDPIChanged(opts.OnWindowDPIChanged))
	}
	if opts.OnWebContentProcessTerminate != nil {
		dOpts = append(dOpts, darwin.WithOnWebContentProcessTerminate(opts.OnWebContentProcessTerminate))
	}
	_ = opts.DirectComposition // Windows-only; no-op on darwin.
	if opts.IPCPolicy != nil {
		dOpts = append(dOpts, darwin.WithIPCPolicy(opts.IPCPolicy))
	}
	return dOpts
}

func schemeAdapter(handlerFn ProtocolHandlerFunc, asyncMode bool) darwin.SchemeHandlerFunc {
	return func(task darwin.SchemeTask) {
		if task == nil {
			return
		}
		run := func() {
			ctx := context.Background()
			if label := task.WindowLabel(); label != "" {
				ctx = ipc.WithWindowLabel(ctx, label)
			}
			status, headers, body := handlerFn(ctx, task.Method(), task.URL(), task.Headers(), task.Body())
			_ = task.Respond(status, headers, body)
		}
		if asyncMode {
			go run()
			return
		}
		run()
	}
}
