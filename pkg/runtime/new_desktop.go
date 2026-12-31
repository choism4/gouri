//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
)

// newPlatformApp makes the App of pkg/runtime/darwin, linux or windows, which are the same type.
func newPlatformApp(opts func() AppOptions) (core.App, error) {
	app, err := newDesktopApp(opts)
	if err != nil {
		return nil, err
	}
	return app, nil
}

func newPlatformSlimApp(opts func() AppOptions) (SlimApp, error) {
	app, err := newDesktopApp(opts)
	if err != nil {
		return nil, err
	}
	return app, nil
}

func newDesktopApp(opts func() AppOptions) (*desktopapp.App, error) {
	app, err := desktopapp.New(publicassets.Serve, func(a *desktopapp.App) {
		// Here, because the options must see that the process is taken.
		for _, o := range platformOptions(opts()) {
			o(a)
		}
	})
	if err != nil {
		return nil, err
	}
	return app, nil
}

func windowByLabel(app SlimApp, label string) core.Window {
	if a, ok := app.(*desktopapp.App); ok {
		if w, ok := a.WindowByLabel(label); ok {
			return w
		}
	}
	return nil
}

func platformOptions(opts AppOptions) []desktopapp.Option {
	var out []desktopapp.Option
	if opts.Startup != (DesktopStartup{}) {
		out = append(out, desktopapp.WithStartup(opts.Startup))
	}
	for _, registration := range opts.States {
		if registration.option != nil {
			out = append(out, registration.option)
		}
	}
	if opts.RunEvent != nil {
		out = append(out, desktopapp.WithRunEvent(nativeRunHandler(opts.RunEvent)))
	}
	if opts.SlimSetup != nil {
		fn := opts.SlimSetup
		out = append(out, desktopapp.WithSetupApp(func(a *desktopapp.App) error { return fn(a) }))
	} else if opts.Setup != nil {
		out = append(out, desktopapp.WithSetup(opts.Setup))
	}
	if opts.Logger != nil {
		out = append(out, desktopapp.WithLogger(opts.Logger))
	}
	for _, js := range opts.InitScripts {
		out = append(out, desktopapp.WithInitScript(js))
	}
	if opts.Router != nil {
		out = append(out, desktopapp.WithRouter(opts.Router))
	}
	if len(opts.MainThreadCommands) > 0 {
		out = append(out, desktopapp.WithMainThreadCommands(opts.MainThreadCommands...))
	}
	if len(opts.TauriRequestCommands) > 0 {
		out = append(out, desktopapp.WithTauriRequestCommands(opts.TauriRequestCommands...))
	}
	if opts.DirectIPCHandler != nil {
		out = append(out, desktopapp.WithDirectIPCHandler(opts.DirectIPCHandler))
	}
	if opts.AssetProvider != nil {
		out = append(out, desktopapp.WithAssetProvider(opts.Scheme, opts.AssetProvider))
	}
	for scheme, fn := range opts.URISchemes {
		out = append(out, desktopapp.WithURISchemeProtocol(scheme, nativeURIScheme(fn)))
	}
	if opts.ProtocolHandler != nil {
		out = append(out, desktopapp.WithSchemeHandler(opts.Scheme, schemeAdapter(opts.ProtocolHandler, opts.DevMode)))
	}
	for scheme, fn := range opts.ExtraProtocolHandlers {
		out = append(out, desktopapp.WithSchemeHandler(scheme, schemeAdapter(fn, opts.DevMode)))
	}
	if opts.SmokeTest {
		out = append(out, desktopapp.WithSmokeTest(opts.SmokeTimeout))
	}
	if opts.DevMode {
		out = append(out, desktopapp.WithDevMode(true))
	}
	if m := opts.AppMenu; m != nil {
		out = append(out, desktopapp.WithAppMenu(*m))
	} else if len(opts.MenuItems) > 0 {
		out = append(out, desktopapp.WithMenu(opts.MenuItems))
	}
	if opts.MenuHandler != nil {
		out = append(out, desktopapp.WithMenuHandler(opts.MenuHandler))
	}
	for _, fn := range opts.MenuEvents {
		if fn != nil {
			out = append(out, desktopapp.WithOnMenuEvent(nativeMenuHandler(fn)))
		}
	}
	for _, fn := range opts.TrayIconEvents {
		if fn != nil {
			out = append(out, desktopapp.WithOnTrayIconEvent(nativeTrayHandler(fn)))
		}
	}
	for _, fn := range opts.WindowEvents {
		if fn != nil {
			out = append(out, desktopapp.WithOnWindowEvent(func(w *tauri.Window, e tauri.WindowEvent) { fn(w, e) }))
		}
	}
	if fn := opts.OnPermissionRequest; fn != nil {
		out = append(out, desktopapp.WithOnPermissionRequest(fn))
	}
	if fn := opts.ChannelInterceptor; fn != nil {
		out = append(out, desktopapp.WithChannelInterceptor(func(view *tauri.Webview, callback uint32, index int, body InvokeResponseBody) bool {
			return fn(commandWebview{view}, callback, index, body)
		}))
	}
	if fn := opts.OnWebviewProcessTerminate; fn != nil {
		out = append(out, desktopapp.WithOnWebviewProcessTerminate(func(v *tauri.Webview) { fn(commandWebview{v}) }))
	}
	if fn := opts.OnWebviewPageLoad; fn != nil {
		out = append(out, desktopapp.WithOnWebviewPageLoad(func(v *tauri.Webview, e core.PageLoadEvent) { fn(commandWebview{v}, e) }))
	}
	for _, fn := range opts.WebviewEvents {
		if fn != nil {
			out = append(out, desktopapp.WithOnWebviewEvent(func(v *tauri.Webview, e tauri.WebviewEvent) { fn(commandWebview{v}, e) }))
		}
	}
	if opts.OnWindowCloseRequested != nil {
		out = append(out, desktopapp.WithOnWindowCloseRequested(opts.OnWindowCloseRequested))
	}
	if opts.OnExitRequested != nil {
		out = append(out, desktopapp.WithOnExitRequested(opts.OnExitRequested))
	}
	if opts.OnOpenURLs != nil {
		out = append(out, desktopapp.WithOnOpenURLs(opts.OnOpenURLs))
	}
	if opts.OnReopen != nil {
		out = append(out, desktopapp.WithOnReopen(opts.OnReopen))
	}
	if opts.UserAgent != "" {
		out = append(out, desktopapp.WithUserAgent(opts.UserAgent))
	}
	if opts.OnNavigation != nil {
		out = append(out, desktopapp.WithOnNavigation(opts.OnNavigation))
	}
	if opts.OnPageLoad != nil {
		out = append(out, desktopapp.WithOnPageLoad(opts.OnPageLoad))
	}
	if opts.OnDownload != nil {
		out = append(out, desktopapp.WithOnDownload(opts.OnDownload))
	}
	if opts.OnWindowFocusChanged != nil {
		out = append(out, desktopapp.WithOnWindowFocusChanged(opts.OnWindowFocusChanged))
	}
	if opts.OnWindowResized != nil {
		out = append(out, desktopapp.WithOnWindowResized(opts.OnWindowResized))
	}
	if opts.OnWindowMoved != nil {
		out = append(out, desktopapp.WithOnWindowMoved(opts.OnWindowMoved))
	}
	if opts.OnWindowDestroyed != nil {
		out = append(out, desktopapp.WithOnWindowDestroyed(opts.OnWindowDestroyed))
	}
	if opts.OnWindowLiveResize != nil {
		out = append(out, desktopapp.WithOnWindowLiveResize(opts.OnWindowLiveResize))
	}
	if opts.OnWindowDPIChanged != nil {
		out = append(out, desktopapp.WithOnWindowDPIChanged(opts.OnWindowDPIChanged))
	}
	if opts.OnWebContentProcessTerminate != nil {
		out = append(out, desktopapp.WithOnWebContentProcessTerminate(opts.OnWebContentProcessTerminate))
	}
	if opts.DataDirectory != "" {
		out = append(out, desktopapp.WithDataDirectory(opts.DataDirectory))
	}
	if len(opts.LocalOrigins) > 0 {
		out = append(out, desktopapp.WithLocalOrigins(opts.LocalOrigins...))
	}
	if opts.CapabilityRouter != nil {
		out = append(out, desktopapp.WithCapabilityRouter(opts.CapabilityRouter))
	}
	if opts.IPCPolicy != nil {
		out = append(out, desktopapp.WithIPCPolicy(opts.IPCPolicy))
	}
	if len(opts.TauriPlugins) > 0 {
		out = append(out, desktopapp.WithTauriPlugins(opts.TauriPlugins...))
	}
	return append(out, onlyHere(opts)...)
}

func schemeAdapter(handlerFn ProtocolHandlerFunc, asyncMode bool) desktopapp.SchemeHandlerFunc {
	return func(task desktopapp.SchemeTask) {
		if task == nil {
			return
		}
		run := func() {
			ctx := desktopapp.SchemeTaskContext(task)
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

func onMenuEvent(app SlimApp, fn MenuEventHandler) error {
	if a, ok := app.(*desktopapp.App); ok && a != nil {
		if h, _ := a.TauriHandle().(*tauri.AppHandle); h != nil {
			h.OnMenuEvent(nativeMenuHandler(fn))
			return nil
		}
	}
	return errors.New("menu event: expected a running desktop application")
}

func nativeMenuHandler(fn MenuEventHandler) func(*tauri.AppHandle, tauri.MenuEvent) {
	return func(h *tauri.AppHandle, e tauri.MenuEvent) { fn(menuApp{h}, e.ID) }
}

type menuApp struct{ *tauri.AppHandle }

// The embedded field hides Manager.AppHandle. Keep the owner available
// to command, menu, state and tray helpers inside native callbacks.
func (a menuApp) TauriHandle() any { return a.AppHandle }

func (a menuApp) WebviewWindow(label string) EventWindow {
	w := a.GetWebviewWindow(label)
	if w == nil {
		return nil
	}
	return w.Window
}
