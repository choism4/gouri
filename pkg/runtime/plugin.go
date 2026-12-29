//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/tauripluginref"
	"github.com/choism4/gouri/pkg/core"
)

// TauriPlugin is the same type returned by the official plugins in pkg/tauriplugin.
type TauriPlugin = tauripluginref.Plugin

// PluginBuilder is the desktop equivalent of tauri::plugin::Builder.
// Finish it with Build or TryBuild and pass the result to WithTauriPlugins.
// The application's capabilities must allow plugin:name|command just as in
// the original Tauri app. Registration does not grant any permissions.
type PluginBuilder struct {
	global   string
	inner    *tauri.PluginBuilder
	commands map[string]desktopadapter.PluginCommand
	err      error
}

// NewPluginBuilder uses the literal plugin name from the frontend and
// the plugins section of tauri.conf.json.
func NewPluginBuilder(name string) *PluginBuilder {
	b := &PluginBuilder{inner: tauri.NewPluginBuilder(name), commands: make(map[string]desktopadapter.PluginCommand)}
	if name == "" || strings.Contains(name, "|") {
		b.err = fmt.Errorf("invalid plugin name %q", name)
	}
	return b
}

func (b *PluginBuilder) set(p *tauri.PluginBuilder, err error) *PluginBuilder {
	if b.err == nil {
		b.inner, b.err = p, err
	}
	return b
}

// GlobalAPIScript supplies a Cargo plugin's api-iife.js. The desktop
// host loads it with the other guest APIs when app.withGlobalTauri is set.
// Use JSInitScript for code that runs regardless of that option.
func (b *PluginBuilder) GlobalAPIScript(script string) *PluginBuilder {
	b.global = script
	return b
}

// Bind installs a synchronous command by its unqualified name. A handler
// gets the same context, arguments and result types as a Tauri app command.
// Use ipc.CommandScopeFromContext to apply the plugin's resource policy.
func (b *PluginBuilder) Bind(name string, fn core.InvokeHandler) {
	b.bind(name, fn, false)
}

// BindAsync runs the command off the event loop, like an async fn.
func (b *PluginBuilder) BindAsync(name string, fn core.InvokeHandler) {
	b.bind(name, fn, true)
}

func (b *PluginBuilder) bind(name string, fn core.InvokeHandler, async bool) {
	if b.err != nil {
		return
	}
	if name == "" || strings.Contains(name, "|") || fn == nil {
		b.err = fmt.Errorf("invalid plugin command %q", name)
		return
	}
	b.commands[name] = desktopadapter.PluginCommand{Handler: fn, Async: async}
}

// Setup runs before application setup, with the plugin's raw config
// (JSON null if absent). Returning an error fails plugin initialization.
func (b *PluginBuilder) Setup(fn func(AppHandle, json.RawMessage) error) *PluginBuilder {
	if fn == nil || b.err != nil {
		return b
	}
	return b.set(b.inner.Setup(func(h *tauri.AppHandle, c json.RawMessage) (err error) {
		defer func() {
			if recover() != nil {
				err = fmt.Errorf("plugin setup panicked")
			}
		}()
		return fn(appHandle{h}, c)
	}))
}

// JSInitScript runs a script in the main frame before frontend code.
func (b *PluginBuilder) JSInitScript(script string) *PluginBuilder {
	if b.err != nil {
		return b
	}
	return b.set(b.inner.JSInitScript(script))
}

// JSInitScriptOnAllFrames also installs the script in child frames.
func (b *PluginBuilder) JSInitScriptOnAllFrames(script string) *PluginBuilder {
	if b.err != nil {
		return b
	}
	return b.set(b.inner.JSInitScriptOnAllFrames(script))
}

// OnWindowReady receives each native window created after registration.
func (b *PluginBuilder) OnWindowReady(fn func(Window)) *PluginBuilder {
	if fn == nil || b.err != nil {
		return b
	}
	return b.set(b.inner.OnWindowReady(func(w *tauri.Window) {
		defer desktopadapter.GuardViewCallback("plugin_window_ready")
		fn(windowHandle(w))
	}))
}

// OnWebviewReady also receives child views created without a new window.
func (b *PluginBuilder) OnWebviewReady(fn func(Webview)) *PluginBuilder {
	if fn == nil || b.err != nil {
		return b
	}
	return b.set(b.inner.OnWebviewReady(func(v *tauri.Webview) {
		defer desktopadapter.GuardViewCallback("plugin_webview_ready")
		fn(commandWebview{v})
	}))
}

// OnNavigation may refuse a navigation. Panics refuse it as well.
func (b *PluginBuilder) OnNavigation(fn func(Webview, NavigationURL) bool) *PluginBuilder {
	if fn == nil || b.err != nil {
		return b
	}
	return b.set(b.inner.OnNavigation(func(v *tauri.Webview, u *url.URL) bool {
		defer desktopadapter.GuardViewCallback("plugin_navigation")
		if u == nil {
			return false
		}
		snapshot := *u
		return fn(commandWebview{v}, &snapshot)
	}))
}

// OnPageLoad observes the Started and Finished phases from the webview.
func (b *PluginBuilder) OnPageLoad(fn func(Webview, core.PageLoadEvent)) *PluginBuilder {
	if fn == nil || b.err != nil {
		return b
	}
	return b.set(b.inner.OnPageLoad(func(v *tauri.Webview, p tauri.PageLoadPayload) {
		defer desktopadapter.GuardViewCallback("plugin_page_load")
		fn(commandWebview{v}, desktopadapter.NativePageEvent(v.WindowLabel(), p))
	}))
}

// OnEvent runs before the corresponding application run callback.
func (b *PluginBuilder) OnEvent(fn RunEventHandler) *PluginBuilder {
	if fn == nil || b.err != nil {
		return b
	}
	run := nativeRunHandler(fn)
	return b.set(b.inner.OnEvent(func(h *tauri.AppHandle, e tauri.RunEvent) {
		defer desktopadapter.GuardViewCallback("plugin_run_event")
		run(h, e)
	}))
}

// OnDrop is called when the running app removes or replaces this plugin.
func (b *PluginBuilder) OnDrop(fn func(AppHandle)) *PluginBuilder {
	if fn == nil || b.err != nil {
		return b
	}
	return b.set(b.inner.OnDrop(func(h *tauri.AppHandle) {
		defer desktopadapter.GuardViewCallback("plugin_drop")
		fn(appHandle{h})
	}))
}

// RegisterURISchemeProtocol installs a scheme when the plugin initializes.
func (b *PluginBuilder) RegisterURISchemeProtocol(scheme string, fn func(URISchemeContext, URIRequest) URIResponse) *PluginBuilder {
	if fn == nil {
		return b
	}
	return b.RegisterAsynchronousURISchemeProtocol(scheme, func(c URISchemeContext, r URIRequest, reply URISchemeResponder) {
		_ = reply.Respond(fn(c, r))
	})
}

// RegisterAsynchronousURISchemeProtocol lets the plugin reply later.
func (b *PluginBuilder) RegisterAsynchronousURISchemeProtocol(scheme string, fn AsyncURIHandler) *PluginBuilder {
	if fn == nil || b.err != nil {
		return b
	}
	return b.set(b.inner.RegisterAsynchronousURISchemeProtocol(strings.ToLower(strings.TrimSpace(scheme)), nativeURIScheme(fn)))
}

// TryBuild consumes the builder. It rejects reserved plugin names.
func (b *PluginBuilder) TryBuild() (TauriPlugin, error) {
	if b.err != nil {
		return TauriPlugin{}, b.err
	}
	commands := maps.Clone(b.commands)
	p, err := b.inner.InvokeHandler(func(i port.Invoke) bool {
		c, found := commands[i.Message.Command()]
		if found {
			c.Invoke(i)
		}
		return found
	})
	if err != nil {
		return TauriPlugin{}, err
	}
	plugin, err := p.TryBuild()
	if err != nil {
		return TauriPlugin{}, err
	}
	plugin.GlobalAPI = b.global
	return TauriPlugin{Name: plugin.Name, Port: plugin}, nil
}

// Build is like TryBuild but panics on a builder error.
func (b *PluginBuilder) Build() TauriPlugin {
	p, err := b.TryBuild()
	if err != nil {
		panic(err)
	}
	return p
}

// RegisterPlugin initializes a plugin in a running app. Existing documents
// keep their scripts. The next navigation picks up the new scripts.
func RegisterPlugin(source any, p TauriPlugin) error {
	app, err := AppHandleFor(source)
	if err != nil {
		return err
	}
	native, ok := p.Port.(*tauri.Plugin)
	if !ok || native == nil || p.Name != native.Name {
		return fmt.Errorf("runtime: %q is not a Tauri backend plugin", p.Name)
	}
	return app.(appHandle).Plugin(native)
}

// RemovePlugin removes a running plugin by its Tauri name.
func RemovePlugin(source any, name string) bool {
	app, err := AppHandleFor(source)
	return err == nil && app.(appHandle).RemovePlugin(name)
}
