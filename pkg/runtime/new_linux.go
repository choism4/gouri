//go:build linux && !gouri_port

package runtime

import (
	"context"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	linuxrt "github.com/choism4/gouri/pkg/runtime/linux"
)

func newPlatformApp(opts AppOptions) (core.App, error) {
	return linuxrt.NewApp(platformOptions(opts)...)
}

func platformOptions(opts AppOptions) []linuxrt.Option {
	var lOpts []linuxrt.Option
	if opts.Logger != nil {
		lOpts = append(lOpts, linuxrt.WithLogger(opts.Logger))
	}
	for _, js := range opts.InitScripts {
		lOpts = append(lOpts, linuxrt.WithInitScript(js))
	}
	if opts.Router != nil {
		lOpts = append(lOpts, linuxrt.WithRouter(opts.Router))
	}
	if opts.DirectIPCHandler != nil {
		lOpts = append(lOpts, linuxrt.WithDirectIPCHandler(opts.DirectIPCHandler))
	}
	if opts.AssetProvider != nil {
		lOpts = append(lOpts, linuxrt.WithAssetProvider(opts.Scheme, opts.AssetProvider))
	}
	if opts.ProtocolHandler != nil {
		lOpts = append(lOpts, linuxrt.WithSchemeHandler(opts.Scheme, schemeAdapter(opts.ProtocolHandler, opts.DevMode)))
	}
	for scheme, fn := range opts.ExtraProtocolHandlers {
		lOpts = append(lOpts, linuxrt.WithSchemeHandler(scheme, schemeAdapter(fn, opts.DevMode)))
	}
	if opts.SmokeTest {
		lOpts = append(lOpts, linuxrt.WithSmokeTest(opts.SmokeTimeout))
	}
	if opts.DevMode {
		lOpts = append(lOpts, linuxrt.WithDevMode(true))
	}
	if len(opts.MenuItems) > 0 {
		lOpts = append(lOpts, linuxrt.WithMenu(opts.MenuItems))
	}
	if opts.MenuHandler != nil {
		lOpts = append(lOpts, linuxrt.WithMenuHandler(opts.MenuHandler))
	}
	if opts.OnWindowCloseRequested != nil {
		lOpts = append(lOpts, linuxrt.WithOnWindowCloseRequested(opts.OnWindowCloseRequested))
	}
	if opts.OnExitRequested != nil {
		lOpts = append(lOpts, linuxrt.WithOnExitRequested(opts.OnExitRequested))
	}
	if opts.OnOpenURLs != nil {
		lOpts = append(lOpts, linuxrt.WithOnOpenURLs(opts.OnOpenURLs))
	}
	if opts.OnReopen != nil {
		lOpts = append(lOpts, linuxrt.WithOnReopen(opts.OnReopen))
	}
	if opts.UserAgent != "" {
		lOpts = append(lOpts, linuxrt.WithUserAgent(opts.UserAgent))
	}
	if opts.OnNavigation != nil {
		lOpts = append(lOpts, linuxrt.WithOnNavigation(opts.OnNavigation))
	}
	if opts.OnPageLoad != nil {
		lOpts = append(lOpts, linuxrt.WithOnPageLoad(opts.OnPageLoad))
	}
	if opts.OnDownload != nil {
		lOpts = append(lOpts, linuxrt.WithOnDownload(opts.OnDownload))
	}
	if opts.OnWindowFocusChanged != nil {
		lOpts = append(lOpts, linuxrt.WithOnWindowFocusChanged(opts.OnWindowFocusChanged))
	}
	if opts.OnWindowResized != nil {
		lOpts = append(lOpts, linuxrt.WithOnWindowResized(opts.OnWindowResized))
	}
	if opts.OnWindowDestroyed != nil {
		lOpts = append(lOpts, linuxrt.WithOnWindowDestroyed(opts.OnWindowDestroyed))
	}
	if opts.OnWindowLiveResize != nil {
		lOpts = append(lOpts, linuxrt.WithOnWindowLiveResize(opts.OnWindowLiveResize))
	}
	if opts.OnWindowDPIChanged != nil {
		lOpts = append(lOpts, linuxrt.WithOnWindowDPIChanged(opts.OnWindowDPIChanged))
	}
	if opts.OnWebContentProcessTerminate != nil {
		lOpts = append(lOpts, linuxrt.WithOnWebContentProcessTerminate(opts.OnWebContentProcessTerminate))
	}
	_ = opts.DirectComposition // Windows-only; no-op on linux.
	if opts.IPCPolicy != nil {
		lOpts = append(lOpts, linuxrt.WithIPCPolicy(opts.IPCPolicy))
	}
	return lOpts
}

func schemeAdapter(handlerFn ProtocolHandlerFunc, asyncMode bool) linuxrt.SchemeHandlerFunc {
	return func(task linuxrt.SchemeTask) {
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
