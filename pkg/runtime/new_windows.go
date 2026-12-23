//go:build windows && !gouri_port

package runtime

import (
	"context"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

func newPlatformApp(opts AppOptions) (core.App, error) {
	return winrt.NewApp(platformOptions(opts)...)
}

func platformOptions(opts AppOptions) []winrt.Option {
	var wOpts []winrt.Option
	if opts.Logger != nil {
		wOpts = append(wOpts, winrt.WithLogger(opts.Logger))
	}
	for _, js := range opts.InitScripts {
		wOpts = append(wOpts, winrt.WithInitScript(js))
	}
	if opts.Router != nil {
		wOpts = append(wOpts, winrt.WithRouter(opts.Router))
	}
	if opts.DirectIPCHandler != nil {
		wOpts = append(wOpts, winrt.WithDirectIPCHandler(opts.DirectIPCHandler))
	}
	if opts.AssetProvider != nil {
		wOpts = append(wOpts, winrt.WithAssetProvider(opts.Scheme, opts.AssetProvider))
	}
	if opts.ProtocolHandler != nil {
		wOpts = append(wOpts, winrt.WithSchemeHandler(opts.Scheme, schemeAdapter(opts.ProtocolHandler, opts.DevMode)))
	}
	for scheme, fn := range opts.ExtraProtocolHandlers {
		wOpts = append(wOpts, winrt.WithSchemeHandler(scheme, schemeAdapter(fn, opts.DevMode)))
	}
	if opts.SmokeTest {
		wOpts = append(wOpts, winrt.WithSmokeTest(opts.SmokeTimeout))
	}
	if opts.DevMode {
		wOpts = append(wOpts, winrt.WithDevMode(true))
	}
	if len(opts.MenuItems) > 0 {
		wOpts = append(wOpts, winrt.WithMenu(opts.MenuItems))
	}
	if opts.MenuHandler != nil {
		wOpts = append(wOpts, winrt.WithMenuHandler(opts.MenuHandler))
	}
	if opts.OnWindowCloseRequested != nil {
		wOpts = append(wOpts, winrt.WithOnWindowCloseRequested(opts.OnWindowCloseRequested))
	}
	if opts.OnExitRequested != nil {
		wOpts = append(wOpts, winrt.WithOnExitRequested(opts.OnExitRequested))
	}
	if opts.OnOpenURLs != nil {
		wOpts = append(wOpts, winrt.WithOnOpenURLs(opts.OnOpenURLs))
	}
	if opts.OnReopen != nil {
		wOpts = append(wOpts, winrt.WithOnReopen(opts.OnReopen))
	}
	if opts.UserAgent != "" {
		wOpts = append(wOpts, winrt.WithUserAgent(opts.UserAgent))
	}
	if opts.OnNavigation != nil {
		wOpts = append(wOpts, winrt.WithOnNavigation(opts.OnNavigation))
	}
	if opts.OnPageLoad != nil {
		wOpts = append(wOpts, winrt.WithOnPageLoad(opts.OnPageLoad))
	}
	if opts.OnDownload != nil {
		wOpts = append(wOpts, winrt.WithOnDownload(opts.OnDownload))
	}
	if opts.OnWindowFocusChanged != nil {
		wOpts = append(wOpts, winrt.WithOnWindowFocusChanged(opts.OnWindowFocusChanged))
	}
	if opts.OnWindowResized != nil {
		wOpts = append(wOpts, winrt.WithOnWindowResized(opts.OnWindowResized))
	}
	if opts.OnWindowDestroyed != nil {
		wOpts = append(wOpts, winrt.WithOnWindowDestroyed(opts.OnWindowDestroyed))
	}
	if opts.OnWindowLiveResize != nil {
		wOpts = append(wOpts, winrt.WithOnWindowLiveResize(opts.OnWindowLiveResize))
	}
	if opts.OnWindowDPIChanged != nil {
		wOpts = append(wOpts, winrt.WithOnWindowDPIChanged(opts.OnWindowDPIChanged))
	}
	if opts.OnWebContentProcessTerminate != nil {
		wOpts = append(wOpts, winrt.WithOnWebContentProcessTerminate(opts.OnWebContentProcessTerminate))
	}
	if opts.DirectComposition {
		wOpts = append(wOpts, winrt.WithDirectComposition(true))
	}
	if opts.IPCPolicy != nil {
		wOpts = append(wOpts, winrt.WithIPCPolicy(opts.IPCPolicy))
	}
	return wOpts
}

func schemeAdapter(handlerFn ProtocolHandlerFunc, asyncMode bool) winrt.SchemeHandlerFunc {
	return func(task winrt.SchemeTask) {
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
