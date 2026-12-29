// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/lib.rs.

package tauri

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

type MissingSliceError struct{ Slice string }

func (e MissingSliceError) Error() string {
	return fmt.Sprintf("tauri: %s is not implemented", e.Slice)
}

// DesktopIPC is an optional host adapter. Message dispatch reaches it
// only after Protocol.Authorize has bound the request to the view.
type DesktopIPC interface {
	DocumentEnd(*Webview)
	Scheme(ipc.Protocol, rt.UriSchemeProtocolHandler) rt.UriSchemeProtocolHandler
	// Invoke answers a request, or says false. next gives it to the plugin of the manager that has its name, with other
	// arguments if they are not nil, and says false if that does not know the command. The answer goes to the resolver
	// of the call. next is nil if there is no plugin.
	Invoke(w *Webview, r ipc.InvokeRequest, resolver ipc.InvokeResolver, next func(args []byte, resolver ipc.InvokeResolver) bool) bool
	KeyScript(string, bool) (string, error)
}

type Context struct {
	DesktopIPC   DesktopIPC
	JSONCommands map[string]bool
	// HostCreatesWindows leaves startup to the desktop adapter. Keep the
	// declared Create values available to plugins and application commands.
	HostCreatesWindows bool
	// Schemes is that of wry.Extension, from desktop adoption, for the addresses of pages on Windows.
	Schemes []string
	// DocumentPolicy is supplied by desktop adoption before building the app.
	DocumentPolicy ipc.DocumentPolicy
	// ShouldTerminate is that of runtime.RuntimeInitArgs, also from desktop adoption.
	ShouldTerminate func() bool
	IOS             IOSBridge
	AppIcon         []byte
	SetAppIcon      func([]byte) error
	AssetProtocol   *protocol.AssetOptions

	AndroidSDK             func() int
	SupportsMultipleScenes func() bool
	TrayIcon               *rt.Icon
	BuildTray              func(*AppHandle, *tauriutils.TrayIconConfig) error
	TranslateAccelerator   func(msg, accelerator uintptr) bool
	DefaultMenu            func(*AppHandle) (*Menu, error)
	AllowDrop              DropHandler
	AndroidWebviewCreated  rt.OnWebviewCreatedHandler
	IOSWebviewCreated      func(any)
	Assets                 Assets
	MainThread             func() bool
	RestartProcess         func() error
	FinishActivity         func() error
	Config                 tauriutils.Config
	PackageInfo            tauriutils.PackageInfo
	TauriCrateVersion      string            // resolved compatibility target of an imported application
	TauriPluginVersions    map[string]string // direct imports in the source Cargo.lock
	TauriDependencies      map[string]string
	TauriConfigSource      []byte
	JSONConfigOrder        bool
	JSONFeatures           serdejson.Features
	ConfigParent           *string
	Authority              *ipc.RuntimeAuthority
	Pattern                Pattern
	Dev                    bool
	Unstable               bool // tauri/unstable in the source application
	WebviewDataURL         bool // tauri/webview-data-url
	URLPattern             bool // tauri/url-pattern
	Devtools               bool
	DisableTray            bool
	ImageDecoder           image.Decoder
	// DevRootCertificate is the PEM text of TAURI_DEV_ROOT_CERTIFICATE. The program embeds it, because a phone
	// does not have the variable at run time.
	DevRootCertificate []byte
	DefaultIcon        *rt.Icon
	GlobalScripts      []string
	SetupAssets        func(*App) error
	// RestartAndExit is the non-returning restart path for a standalone
	// desktop application. An embedded host can omit it and handle all
	// restarts through RestartProcess at the end of its event loop.
	RestartAndExit func(tauriutils.Env)
	// ExitReturns lets the host continue after the event loop, including
	// a queued RequestRestart. Without a RestartAndExit callback the
	// host also receives explicit restarts through that same queue.
	ExitReturns bool
}

type Manager interface {
	GetWebviewWindow(string) *WebviewWindow
	WebviewWindows() map[string]*WebviewWindow
	GetFocusedWindow() *Window
	PackageInfo() *tauriutils.PackageInfo
	manager() *AppManager
	AppHandle() *AppHandle
	ResourcesTable() *resources.ResourceTable
	Config() *tauriutils.Config
	GetWindow(string) *Window
	GetWebview(string) *Webview
	Windows() map[string]*Window
	Webviews() map[string]*Webview
}

type Listener interface {
	ListenAny(string, func(event.Event)) (event.EventId, error)
	OnceAny(string, func(event.Event)) (event.EventId, error)
	Listen(string, func(event.Event)) (event.EventId, error)
	Once(string, func(event.Event)) (event.EventId, error)
	Unlisten(event.EventId)
}

type Emitter interface {
	EmitStr(string, string) error
	EmitStrTo(event.EventTarget, string, string) error
	EmitStrFilter(string, string, func(event.EventTarget) bool) error
	Emit(string, any) error
	EmitTo(event.EventTarget, string, any) error
	EmitFilter(string, any, func(event.EventTarget) bool) error
}

type managerRef struct {
	app    *AppHandle
	table  *resources.ResourceTable
	target event.EventTarget
}

func (r managerRef) manager() *AppManager                     { return r.app.core }
func (r managerRef) AppHandle() *AppHandle                    { return r.app }
func (r managerRef) ResourcesTable() *resources.ResourceTable { return r.table }
func (r managerRef) Config() *tauriutils.Config               { return &r.manager().context.Config }
func (r managerRef) GetWindow(label string) *Window           { return r.manager().GetWindow(label) }
func (r managerRef) GetWebview(label string) *Webview         { return r.manager().GetWebview(label) }
func (r managerRef) Windows() map[string]*Window              { return r.manager().Windows() }
func (r managerRef) Webviews() map[string]*Webview            { return r.manager().Webviews() }
func Manage[T any](m Manager, value T) bool                   { return SetState(m.manager().state, value) }
func TryState[T any](m Manager) (State[T], bool)              { return TryGetState[T](m.manager().state) }
func ManagedState[T any](m Manager) State[T]                  { return GetState[T](m.manager().state) }
func (r managerRef) Listen(name string, cb func(event.Event)) (event.EventId, error) {
	n, e := event.NewEventName(name)
	if e != nil {
		return 0, e
	}
	return r.manager().listeners.Listen(n, r.target, cb), nil
}

func (r managerRef) Once(name string, cb func(event.Event)) (event.EventId, error) {
	n, e := event.NewEventName(name)
	if e != nil {
		return 0, e
	}
	return r.manager().listeners.Once(n, r.target, cb), nil
}

func (r managerRef) Unlisten(id event.EventId)           { r.manager().listeners.Unlisten(id) }
func (r managerRef) Emit(name string, payload any) error { return r.EmitFilter(name, payload, nil) }
func (r managerRef) EmitTo(target event.EventTarget, name string, payload any) error {
	if target.Kind == event.TargetAny {
		return r.Emit(name, payload)
	}
	return r.EmitFilter(name, payload, r.targetFilter(target))
}

func (r managerRef) targetFilter(target event.EventTarget) func(event.EventTarget) bool {
	if target.Kind == event.TargetAny {
		return nil
	}
	// In Tauri 2.0, an AnyLabel target selects the three concrete kinds,
	// but an AnyLabel listener only receives broadcasts. The listener
	// registry handles the unconditional Any subscription separately.
	legacy := r.manager().legacyEmit
	return func(c event.EventTarget) bool {
		if legacy && c.Kind == event.TargetAnyLabel {
			return false
		}
		if target.Kind == event.TargetApp || c.Kind == event.TargetApp || c.Kind == event.TargetAny {
			return target == c
		}
		return target.Label == c.Label && (target.Kind == event.TargetAnyLabel || c.Kind == event.TargetAnyLabel || target.Kind == c.Kind)
	}
}

func (r managerRef) EmitFilter(name string, payload any, filter func(event.EventTarget) bool) error {
	n, err := event.NewEventName(name)
	if err != nil {
		return err
	}
	args, err := event.NewEmitArgs(n, payload)
	if err != nil {
		return err
	}
	return r.manager().emit(args, filter)
}

var (
	_ Manager  = (*App)(nil)
	_ Manager  = (*AppHandle)(nil)
	_ Manager  = (*Window)(nil)
	_ Manager  = (*Webview)(nil)
	_ Manager  = (*WebviewWindow)(nil)
	_ Listener = (*AppHandle)(nil)
	_ Emitter  = (*AppHandle)(nil)
)

// Assets borrows the embedded asset store for the life of the app.
type Assets interface {
	Iter() []tauriutils.AssetEntry
	Get(tauriutils.AssetKey) ([]byte, bool)
	CspHashes(tauriutils.AssetKey) []tauriutils.CspHash
}

func (r managerRef) GetWebviewWindow(label string) *WebviewWindow {
	v := r.GetWebview(label)
	if v == nil {
		return nil
	}
	w := v.Window()
	for k, x := range r.Webviews() {
		if x.Window() == w && k != w.Label() {
			return nil
		}
	}
	return &WebviewWindow{managerRef: managerRef{app: r.app, table: v.table, target: event.TargetOfWebviewWindow(label)}, Window: w, Webview: v}
}

func (r managerRef) WebviewWindows() map[string]*WebviewWindow {
	out := map[string]*WebviewWindow{}
	for k := range r.Webviews() {
		if w := r.GetWebviewWindow(k); w != nil {
			out[k] = w
		}
	}
	return out
}

// JSONFeatures selects the same Value representation for built-in commands
// and plugins as for generated application commands.
func (r managerRef) JSONFeatures() serdejson.Features { return r.manager().context.JSONFeatures }

// CommandConfig gives an independent snapshot of the configuration
// generated by the source application's tauri-utils release.
func (r managerRef) CommandConfig() (tauriutils.Config, tauriutils.ConfigSchema, error) {
	c := r.manager().context
	version := c.TauriDependencies["tauri/tauri-utils"]
	if version == "" && coreAtLeast13(c.TauriCrateVersion) {
		version = "2.11.0"
	}
	schema := tauriutils.ConfigSchemaForVersion(version)
	data, err := tauriutils.MarshalContextConfig(c.Config, version, c.TauriConfigSource, c.JSONConfigOrder)
	if err != nil {
		return tauriutils.Config{}, schema, err
	}
	// The command may change or retain any nested part of the result.
	raw, err := serdejson.Parse(data)
	if err != nil {
		return tauriutils.Config{}, schema, err
	}
	cfg, err := schema.DecodeCommandConfig(raw)
	return cfg, schema, err
}

// HasTauriConfig reports whether the application carries its original Tauri
// configuration. It also identifies projects migrated without a Cargo.lock.
func (r managerRef) HasTauriConfig() bool {
	return len(r.manager().context.TauriConfigSource) != 0
}

// DevtoolsEnabled reflects the source app's development mode and the
// devtools feature. The public desktop handles share the built-in plugin
// setting even when the native webview supports an inspector unconditionally.
func (r managerRef) DevtoolsEnabled() bool {
	return r.manager().context.Devtools
}

// PluginVersion returns the source crate's version, or "" for an unlocked plugin.
func (r managerRef) PluginVersion(name string) string {
	return r.manager().context.TauriPluginVersions[name]
}

// PluginDependencyVersion returns the version selected by this plugin's
// Cargo.lock entry, or an empty string if the dependency was ambiguous.
func (r managerRef) PluginDependencyVersion(plugin, crate string) string {
	return r.manager().context.TauriDependencies["tauri-plugin-"+plugin+"/"+crate]
}

func (r managerRef) PackageInfo() *tauriutils.PackageInfo { return &r.manager().context.PackageInfo }
func Unmanage[T any](m Manager) (*T, bool)                { return UnmanageState[T](m.manager().state) }
func (r managerRef) ListenAny(name string, f func(event.Event)) (event.EventId, error) {
	r.target = event.TargetOfAny()
	return r.Listen(name, f)
}

func (r managerRef) OnceAny(name string, f func(event.Event)) (event.EventId, error) {
	r.target = event.TargetOfAny()
	return r.Once(name, f)
}

func (r managerRef) EmitStr(name, payload string) error { return r.EmitStrFilter(name, payload, nil) }
func (r managerRef) EmitStrTo(t event.EventTarget, name, payload string) error {
	return r.EmitStrFilter(name, payload, r.targetFilter(t))
}

func (r managerRef) EmitStrFilter(name, payload string, filter func(event.EventTarget) bool) error {
	n, e := event.NewEventName(name)
	if e != nil {
		return e
	}
	return r.manager().emit(event.NewEmitArgsStr(n, payload), filter)
}

func (r managerRef) GetFocusedWindow() *Window {
	for _, w := range r.Windows() {
		if ok, e := w.Dispatcher().IsFocused(); e == nil && ok {
			return w
		}
	}
	return nil
}

func (r managerRef) Env() *tauriutils.Env {
	snapshot := ManagedState[tauriutils.Env](r.app).Get().Clone()
	return &snapshot
}
func (r managerRef) AddCapability(b interface {
	Build() (acl.CapabilityFile, error)
}) error {
	ctx := r.manager().context
	if ctx.Authority == nil {
		return MissingSliceError{"runtime authority"}
	}
	if gate, ok := ctx.DocumentPolicy.(interface {
		AddCapability(acl.CapabilityFile) error
	}); ok {
		file, err := b.Build()
		if err != nil {
			return err
		}
		return gate.AddCapability(file)
	}
	return ctx.Authority.AddCapability(b)
}

func generateInvokeKey() string { var data [16]byte; rand.Read(data[:]); return z85(data[:]) }
func z85(data []byte) string {
	if len(data)%4 != 0 {
		panic("Z85 input length is not a multiple of four")
	}
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ.-:+=^!/*?&<>()[]{}@%$#"
	out := make([]byte, len(data)/4*5)
	for i := 0; i < len(data)/4; i++ {
		v := binary.BigEndian.Uint32(data[i*4:])
		for j := 4; j >= 0; j-- {
			out[5*i+j] = alphabet[v%85]
			v /= 85
		}
	}
	return string(out)
}

// DropHandler mirrors allow_file and allow_directory. Only a directory
// dropped on the window grants recursive access.
type DropHandler func(path string, directory, recursive bool)
type Scopes struct{ AllowDrop DropHandler }

func (c *Context) SetAssets(a Assets) Assets               { old := c.Assets; c.Assets = a; return old }
func (c *Context) WithConfigParent(parent string) *Context { c.ConfigParent = &parent; return c }
func (r managerRef) DefaultWindowIcon() *rt.Icon           { return r.manager().context.DefaultIcon }
func (r managerRef) IsDev() bool                           { return r.manager().context.Dev }

func (r managerRef) Path() *path.PathResolver {
	if state, ok := TryState[*path.PathResolver](r.app); ok {
		return *state.Get()
	}
	cfg := r.Config()
	product := ""
	if cfg.ProductName != nil {
		product = *cfg.ProductName
	}
	resolver := ConfiguredPathResolver(cfg, product)
	resolver.Android = PluginHandle{"path", r.app}
	return resolver
}

// ConfiguredPathResolver is the resolver before the path plugin installs its
// managed state. Use the same overrides for early asset scopes, plugin setup
// and requests from a running app.
func ConfiguredPathResolver(cfg *tauriutils.Config, product string) *path.PathResolver {
	resolver := path.NewPathResolver(cfg.Identifier, product)
	resolver.Env.CurrentBinary = tauriutils.CurrentExe
	if o := cfg.App.AppDirectoriesOverride; o != nil {
		if o.IsDirectories {
			v := o.Directories
			resolver.Override = &path.AppDirectoriesOverride{Directories: &path.AppDirectoryOverrides{Config: v.Config, Data: v.Data, LocalData: v.LocalData, Cache: v.Cache, Log: v.Log}}
		} else {
			resolver.Override = &path.AppDirectoriesOverride{Root: &o.Root}
		}
	}
	return resolver
}

func (c *Context) SetDefaultWindowIcon(icon *rt.Icon) { c.DefaultIcon = icon }
func (m *AppManager) ConfigParent() *string           { return m.context.ConfigParent }
func (c *Context) SetTrayIcon(v *rt.Icon)             { c.TrayIcon = v }
func NewContext(config tauriutils.Config, assets Assets, icon *rt.Icon, appIcon []byte, info tauriutils.PackageInfo, pattern Pattern, authority *ipc.RuntimeAuthority, scripts []string) *Context {
	return &Context{Config: config, Assets: assets, DefaultIcon: icon, AppIcon: slices.Clone(appIcon), PackageInfo: info, Pattern: pattern, Authority: authority, GlobalScripts: slices.Clone(scripts)}
}

func (r managerRef) AssetProtocolScope() protocol.AssetScope {
	if opt := r.manager().context.AssetProtocol; opt != nil {
		return opt.Scope
	}
	return nil
}

// runtimeOrDispatch mirrors the three variants used by ManagerBase. App
// relinquishes its Runtime before running setup inside Run or RunReturn.
type runtimeOrDispatch struct {
	loop       rt.Runtime
	handle     rt.RuntimeHandle
	dispatcher rt.WindowDispatch
}

func managerRuntime(m Manager) runtimeOrDispatch {
	switch v := m.(type) {
	case *App:
		if v.runtime != nil {
			return runtimeOrDispatch{loop: v.runtime}
		}
	case *Window:
		return runtimeOrDispatch{dispatcher: v.Dispatcher()}
	case *WebviewWindow:
		return runtimeOrDispatch{dispatcher: v.Window.Dispatcher()}
	}
	return runtimeOrDispatch{handle: m.AppHandle().RuntimeHandle()}
}

// A webview follows its current parent for mobile identifiers even though
// its runtime is the application handle. App and AppHandle have no parent.
func managerWindow(m Manager) *Window {
	switch v := m.(type) {
	case *Window:
		return v
	case *Webview:
		return v.Window()
	case *WebviewWindow:
		return v.Window
	default:
		return nil
	}
}

func managerActivityName(m Manager) (string, bool, error) {
	if w := managerWindow(m); w != nil {
		name, err := w.Dispatcher().ActivityName()
		return name, true, err
	}
	return "", false, nil
}
func managerSceneIdentifier(m Manager) (string, bool, error) {
	if w := managerWindow(m); w != nil {
		name, err := w.Dispatcher().SceneIdentifier()
		return name, true, err
	}
	return "", false, nil
}

// IOSPluginBinding is the generated Swift initializer. The returned object
// follows the initializer's ownership convention, as in ios_plugin_binding!.
type IOSPluginBinding func() uintptr

func LogStdout() error {
	if defaultIOSBridge() == nil {
		return MissingSliceError{"iOS log_stdout"}
	}
	return defaultIOSBridge().LogStdout()
}
