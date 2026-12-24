//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	goruntime "runtime"
	"slices"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/port/tauri"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/pkg/core"
)

type portApp struct {
	platformApp
	bindings *desktopadapter.Bindings
}

var _ core.App = (*portApp)(nil)

var endProcess = os.Exit // a test replaces it

func (p *portApp) Bind(command string, handler core.InvokeHandler) {
	p.bindings.Bind(command, handler)
}

func (p *portApp) BindStruct(receiver any) error {
	return p.bindings.BindStruct(receiver)
}

// Run ends the process, as run of tao does with every code, if the application asked for one other than
// zero (plugin:process|exit). Everything is cleaned up by then, but deferred functions of the caller do
// not run. It returns in all other cases. An application that has to go on after an exit of its page
// gives the process plugin a backend of its own.
func (p *portApp) Run() error {
	err := p.platformApp.Run()
	var exit desktopadapter.ExitError
	if errors.As(err, &exit) {
		endProcess(int(exit.Code))
	}
	return err
}

func (p *portApp) CreateWindow(opts core.WindowOptions) (core.Window, error) {
	w, err := p.App.CreateWindow(opts)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// portRefuses names an option that the port cannot fulfil, instead of leaving it out without a word.
func portRefuses(goos string, o AppOptions) error {
	if goos == "windows" && o.DirectComposition { // documented to do nothing elsewhere
		return fmt.Errorf("%w: WithDirectComposition is not supported, the port hosts WebView2 in a window", ErrPortUnavailable)
	}
	return nil
}

// NewApp constructs the trial desktopadapter-backed application behind -tags gouri_port.
func NewApp(opts ...AppOption) (core.App, error) {
	var app *desktopadapter.App
	var bindings *desktopadapter.Bindings
	var err error
	app, err = desktopadapter.New(func() (desktopadapter.Options, error) {
		o := collectOptions(opts...)
		if err := portRefuses(goruntime.GOOS, o); err != nil {
			return desktopadapter.Options{}, err
		}
		sys := wryrt.NativeSystem()
		mainThread := sys.CurrentThread()
		bindings = desktopadapter.NewBindings(desktopadapter.BindingOptions{
			Router: o.Router,
			Direct: o.DirectIPCHandler,
		})
		var extra map[string]desktopadapter.SchemeHandler
		if len(o.ExtraProtocolHandlers) > 0 {
			extra = make(map[string]desktopadapter.SchemeHandler, len(o.ExtraProtocolHandlers))
			for k, h := range o.ExtraProtocolHandlers {
				extra[k] = desktopadapter.SchemeHandler(h)
			}
		}
		var handler desktopadapter.SchemeHandler
		if o.ProtocolHandler != nil {
			handler = desktopadapter.SchemeHandler(o.ProtocolHandler)
		}
		pub := publicassets.Options{
			DevMode:  o.DevMode,
			Scheme:   o.Scheme,
			Provider: o.AssetProvider,
			Handler:  handler,
			Extra:    extra,
			RequestContext: func(view string) (context.Context, error) {
				return app.RequestContext(view)
			},
		}
		hooks := desktopadapter.NewHooks(desktopadapter.Callbacks{
			WindowLifecycleHooks: core.WindowLifecycleHooks{
				OnResized:        o.OnWindowResized,
				OnFocused:        o.OnWindowFocusChanged,
				OnDPIChanged:     o.OnWindowDPIChanged,
				OnLiveResize:     o.OnWindowLiveResize,
				OnCloseRequested: o.OnWindowCloseRequested,
				OnDestroyed:      o.OnWindowDestroyed,
				OnExitRequested:  o.OnExitRequested,
				OnReopen:         o.OnReopen,
			},
			OnOpenURLs:                   o.OnOpenURLs,
			OnNavigation:                 o.OnNavigation,
			OnPageLoad:                   o.OnPageLoad,
			OnDownload:                   o.OnDownload,
			OnWebContentProcessTerminate: o.OnWebContentProcessTerminate,
		})
		initScripts := slices.Clone(o.InitScripts)
		ipcConnect := desktopadapter.ConnectIPC(desktopadapter.IPCOptions{
			Policy:      o.IPCPolicy,
			InitScripts: initScripts,
			DocumentContext: func(_, view string) context.Context {
				ctx, err := app.RequestContext(view)
				if err != nil {
					return nil
				}
				return ctx
			},
		})
		var converted desktopadapter.Application
		pubConnect := publicassets.Connect(pub)
		return desktopadapter.Options{
			Settings: desktopadapter.Settings{
				GOOS:      goruntime.GOOS,
				DevMode:   o.DevMode,
				SmokeTest: o.SmokeTest,
				AppScheme: pub.AppScheme(),
				UserAgent: o.UserAgent,
			},
			Logger:       o.Logger,
			SmokeTimeout: o.SmokeTimeout,
			Hooks:        hooks,
			Restart:      desktopadapter.Restart,
			Runtime:      wryrt.Type{System: sys},
			Thread: func() (uint64, bool) {
				id := sys.CurrentThread()
				return id, id == mainThread
			},
			Windows: desktopadapter.Factory{}.Build,
			Native:  desktopadapter.SystemNative(),
			Policy:  o.IPCPolicy,
			Connect: []func(*tauri.Builder, *tauri.Context, desktopadapter.Application) (*tauri.Builder, error){
				func(b *tauri.Builder, c *tauri.Context, appCfg desktopadapter.Application) (*tauri.Builder, error) {
					converted = appCfg
					return pubConnect(b, c, appCfg)
				},
			},
			IPC: func(b *tauri.Builder, c *tauri.Context, _ func(string) (desktopadapter.IPCAccess, error)) (*tauri.Builder, error) {
				var err error
				if b, err = ipcConnect(b, c, converted); err != nil {
					return nil, err
				}
				return bindings.Connect(b, c, converted)
			},
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return &portApp{platformApp: wrapPlatformApp(app), bindings: bindings}, nil
}
