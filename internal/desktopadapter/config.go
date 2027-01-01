package desktopadapter

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"runtime"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/buildmode"
	gouricsp "github.com/choism4/gouri/internal/csp"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	porturl "github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
)

// The address of the application page. Existing applications keep it, because the origin decides
// about storage, cookies and permissions. Tauri itself would use tauri://localhost/.
const appBaseURL = "gouri://localhost/"

// Settings is what the options of a constructor and the environment add to the configuration.
type Settings struct {
	GOOS      string // the system to convert for, as in runtime.GOOS
	DevMode   bool   // WithDevMode
	SmokeTest bool   // WithSmokeTest, which ignores the development server
	UserAgent string // WithUserAgent, for windows without one of their own

	// AppScheme says that something answers for gouri://. An application without a configuration
	// opens its page only then.
	AppScheme bool

	EnvDevURL string // GOURI_DEV_URL
	EnvDev    string // GOURI_DEV
}

// effective clears development signals when the binary carries the production
// mark from internal/buildmode.
func (s Settings) effective() Settings {
	if buildmode.Production() {
		s.DevMode = false
		s.EnvDev = ""
		s.EnvDevURL = ""
	}
	return s
}

// gouri dev supplies the development flags through the environment even
// when the application has no development server.
func (s Settings) development() bool {
	s = s.effective()
	return s.DevMode || strings.TrimSpace(s.EnvDevURL) != "" || !s.SmokeTest && isTruthy(s.EnvDev)
}

// readsDevURL says whether build.devUrl has an effect.
func (s Settings) readsDevURL() bool {
	s = s.effective()
	return strings.TrimSpace(s.EnvDevURL) == "" && !s.SmokeTest && (s.DevMode || isTruthy(s.EnvDev))
}

// Application is a configuration in the types of the port. Config.App.Windows has the configured
// windows in their order.
type Application struct {
	WindowIconData  []byte
	DevDockIconData []byte
	TrayIconData    []byte
	Config          tauriutils.Config
	Package         tauriutils.PackageInfo
	Assets          fs.FS // Config.Assets as given, nil if there are none

	// DisableIPC has the labels of configured windows without the bridge. Tauri has no such
	// setting for a window.
	DisableIPC map[string]bool

	// UseTauriOrigin mirrors core.AppConfig.UseTauriOrigin.
	UseTauriOrigin bool
	// TauriCrateVersion belongs to the imported application, not the CLI.
	TauriCrateVersion   string
	TauriPluginVersions map[string]string
	TauriDependencies   map[string]string
	TauriConfigSource   []byte
	TauriACL            *core.TauriACL
	features            struct {
		core.TauriFeatures
		disableTray bool
		source      bool
	}
	// PolicyOfTauri names the scripts and styles of the pages in their policy. See
	// core.SecurityConfig.DangerousDisableAssetCSPModification.
	PolicyOfTauri bool
	// GOOS is the target OS used during conversion (empty defaults to runtime.GOOS).
	GOOS string
	// FrontendURL is the configured production page base when active.
	FrontendURL string
	// DevURL is the active dev server URL, when development mode selects one.
	DevURL string
	// WindowHTTPS records per-window UseHTTPSScheme values for configured windows.
	WindowHTTPS map[string]bool
	// DeclaredCommands mirrors core.SecurityConfig.DeclaredCommands.
	DeclaredCommands []string
	// AppPermissions keeps the manifest snapshot used to build the IPC policy.
	AppPermissions []string
	// InlinedPlugins keeps plugin permissions independent of the app ACL.
	InlinedPlugins map[string]string
	// Isolation is a private, compiled page. It must never be exposed by the app asset protocol.
	Isolation *core.IsolationPage
}

func (a Application) effectiveGOOS() string {
	if a.GOOS != "" {
		return a.GOOS
	}
	return runtime.GOOS
}

func isWindowsOrAndroid(goos string) bool {
	if goos == "" {
		goos = runtime.GOOS
	}
	return goos == "windows" || goos == "android"
}

// TauriOrigin returns Tauri's single page origin for goos and the per-window
// useHttpsScheme flag (tauri://localhost on macOS/iOS/Linux;
// http(s)://tauri.localhost on Windows/Android).
func TauriOrigin(goos string, https bool) string {
	return protocol.Origin("tauri", https, isWindowsOrAndroid(goos))
}

func activeFrontendURL(cfg *core.Config, s Settings) string {
	s = s.effective()
	if cfg == nil || s.SmokeTest || strings.TrimSpace(s.EnvDevURL) != "" || s.readsDevURL() {
		return ""
	}
	return cfg.Build.FrontendURL()
}

func activeDevURL(cfg *core.Config, s Settings) string {
	s = s.effective()
	if dev := strings.TrimSpace(s.EnvDevURL); dev != "" {
		return dev
	}
	if cfg != nil && !s.SmokeTest && (s.DevMode || isTruthy(s.EnvDev)) {
		if dev := strings.TrimSpace(cfg.Build.DevURL); dev != "" {
			return dev
		}
	}
	return ""
}

// Window is one window in the types of the port.
type Window struct {
	builder    WindowBuilder
	Config     tauriutils.WindowConfig
	DisableIPC bool

	// NoFirstPage says that the window must not load anything on its own, as nothing can answer
	// yet. Config.URL is about:blank then. The application loads a page itself later.
	NoFirstPage bool

	// What the configuration says at the time the window is made, for whoever makes it.
	GlobalTauri     bool // app.withGlobalTauri
	MacOSPrivateAPI bool // app.macOSPrivateApi
}

// InvalidLabelError is the refusal of a window label that the port does not know. The current
// backends take any label.
type InvalidLabelError struct{ Label string }

func (e InvalidLabelError) Error() string {
	return fmt.Sprintf("window label %q must include only alphanumeric characters, `-`, `/`, `:` and `_`", e.Label)
}

// ConvertConfig translates the configuration of an application. It does not repeat the checks of
// core.ParseConfig: a Config made in code may leave out what the parser requires, as today.
//
// Settings that only the gouri command reads are not translated: bundle.frameworks, targets,
// createUpdaterArtifacts, macOS, windows and linux. notConverted in the tests is the exact list.
func ConvertConfig(cfg core.Config, s Settings) (Application, error) {
	app := Application{
		Assets:              cfg.Assets,
		DisableIPC:          map[string]bool{},
		UseTauriOrigin:      cfg.App.UseTauriOrigin,
		TauriCrateVersion:   cfg.Build.TauriCrateVersion,
		TauriPluginVersions: maps.Clone(cfg.Build.TauriPluginVersions),
		TauriDependencies:   maps.Clone(cfg.Build.TauriDependencies),
		TauriConfigSource:   slices.Clone(cfg.Build.TauriConfigSource),
		PolicyOfTauri:       cfg.App.Security.DangerousDisableAssetCSPModification != nil,
		GOOS:                s.GOOS,
		DevURL:              activeDevURL(&cfg, s),
		FrontendURL:         activeFrontendURL(&cfg, s),
		WindowHTTPS:         map[string]bool{},
		DeclaredCommands:    clone(cfg.App.Security.DeclaredCommands),
	}
	if acl := cfg.Build.TauriACL; acl != nil {
		app.TauriACL = &core.TauriACL{BuildVersion: acl.BuildVersion, Plugins: slices.Clone(acl.Plugins), TargetPlugins: maps.Clone(acl.TargetPlugins)}
		for arch, names := range acl.TargetPlugins {
			app.TauriACL.TargetPlugins[arch] = slices.Clone(names)
		}
	}
	if features, tray := cfg.Build.TauriForArch(runtime.GOARCH); features != nil {
		app.features.TauriFeatures = *features
		app.features.source = true
		app.features.disableTray = !tray && cfg.App.TrayIcon == nil
	}
	if len(cfg.App.Security.InlinedPlugins) != 0 {
		app.InlinedPlugins = make(map[string]string, len(cfg.App.Security.InlinedPlugins))
		for name, raw := range cfg.App.Security.InlinedPlugins {
			app.InlinedPlugins[name] = string(raw)
		}
	}
	for _, raw := range cfg.App.Security.AppPermissions {
		app.AppPermissions = append(app.AppPermissions, string(raw))
	}
	if page := cfg.App.Security.Isolation; page != nil {
		app.Isolation = &core.IsolationPage{HTML: slices.Clone(page.HTML), Scripts: clone(page.Scripts), Styles: clone(page.Styles)}
	}
	c := tauriutils.DefaultConfig()
	c.Schema = optional(cfg.Schema)
	c.ProductName = optional(cfg.ProductName)
	c.MainBinaryName = optional(cfg.MainBinaryName)
	version := cfg.Version
	if strings.TrimSpace(version) == "" {
		version = core.DefaultVersion
	}
	// Tauri takes only a semantic version or the path of a package.json. Gouri has always taken
	// the text as it is.
	c.Version = &version
	c.Identifier = strings.TrimSpace(cfg.Identifier)
	c.Build = convertBuild(cfg.Build)
	runner, err := tauriutils.UnmarshalRunnerConfigJSON(cfg.Build.Runner)
	if err != nil {
		return Application{}, fmt.Errorf("build.runner: %w", err)
	}
	c.Build.Runner = runner
	if d := c.Build.FrontendDist; d != nil && d.Kind == tauriutils.FrontendDistURL && app.FrontendURL == "" {
		// A development session must not select the release page, including
		// when GOURI_DEV selects dev mode without a dev server.
		c.Build.FrontendDist = nil
	}
	if c.App.Security, err = convertSecurity(cfg.App.Security); err != nil {
		return Application{}, err
	}
	// The public asset router and page rewriter both read Csp directly.
	if s.development() && c.App.Security.DevCsp != nil {
		c.App.Security.Csp = c.App.Security.DevCsp
	}
	if app.effectiveGOOS() != "windows" {
		app.WindowIconData = slices.Clone(cfg.App.WindowIconData)
	}
	if s.GOOS == "darwin" {
		app.DevDockIconData = slices.Clone(cfg.App.DevDockIconData)
	}
	if t := cfg.App.TrayIcon; t != nil {
		app.TrayIconData = append([]byte(nil), t.IconData...)
		c.App.TrayIcon = &tauriutils.TrayIconConfig{
			ID: t.ID, IconPath: t.IconPath, IconAsTemplate: t.IconAsTemplate,
			MenuOnLeftClick:      t.MenuOnLeftClick == nil || *t.MenuOnLeftClick,
			ShowMenuOnLeftClick:  t.ShowMenuOnLeftClick == nil || *t.ShowMenuOnLeftClick,
			ShowMenuOnRightClick: t.ShowMenuOnRightClick == nil || *t.ShowMenuOnRightClick,
			IconIsTemplate:       t.IconIsTemplate, AutosaveName: t.AutosaveName,
			Title: t.Title, Tooltip: t.Tooltip,
		}
	}
	c.App.WithGlobalTauri = cfg.App.WithGlobalTauri
	if c.App.AppDirectoriesOverride, err = tauriutils.UnmarshalAppDirectoriesOverrideJSON(cfg.App.AppDirectoriesOverride); err != nil {
		return Application{}, fmt.Errorf("config: app.appDirectoriesOverride: %w", err)
	}
	c.App.EnableGTKAppID = cfg.App.EnableGTKAppID
	if host := cfg.App.AndroidTauriProtocolHostname; host != nil {
		if err := tauriutils.ValidateAndroidTauriProtocolHostname(*host); err != nil {
			return Application{}, fmt.Errorf("config: %w", err)
		}
		c.App.AndroidTauriProtocolHostname = host
	}
	c.App.MacOSPrivateAPI = cfg.App.MacOSPrivateApi
	c.Bundle = convertBundle(cfg.Bundle)
	// Keep rebased paths in core.Config for the bundler and `gouri dev`, but expose
	// the original tauri.conf.json externalBin names to app.Config() and shell sidecar checks.
	if len(cfg.Build.TauriConfigSource) > 0 {
		var src struct {
			ExternalBin *[]string `json:"externalBin"`
		}
		if err := json.Unmarshal(cfg.Build.TauriConfigSource, &src); err == nil && src.ExternalBin != nil {
			c.Bundle.ExternalBin = pointer(clone(*src.ExternalBin))
		}
	}
	if mac := cfg.Bundle.MacOS; mac != nil && len(mac.DMG) > 0 {
		if c.Bundle.MacOS.Dmg, err = tauriutils.UnmarshalDmgConfigJSON(mac.DMG); err != nil {
			return Application{}, fmt.Errorf("config: bundle.macOS.dmg: %w", err)
		}
	}
	if c.Bundle.FileAssociations, err = tauriutils.UnmarshalFileAssociationsJSON(cfg.Bundle.FileAssociations); err != nil {
		return Application{}, fmt.Errorf("config: bundle.fileAssociations: %w", err)
	}

	if c.Plugins, err = convertPlugins(cfg.Plugins); err != nil {
		return Application{}, err
	}
	labels := make(map[string]bool, len(cfg.App.Windows))
	for i, options := range cfg.App.Windows {
		deferred := cfg.App.TauriWindowDefaults && !options.CreatesOnStartup()
		w, err := convertWindow(&cfg, options, s, deferred)
		if err != nil {
			return Application{}, fmt.Errorf("config: app.windows[%d]: %w", i, err)
		}
		w.Config.Create = options.CreatesOnStartup()
		c.App.Windows = append(c.App.Windows, w.Config)
		// A deferred Tauri declaration is not a live window. It reserves
		// neither the label nor that window's scheme and IPC settings.
		if deferred {
			continue
		}
		if labels[w.Config.Label] {
			return Application{}, fmt.Errorf("config: duplicate window label %q", w.Config.Label)
		}
		labels[w.Config.Label] = true
		if w.DisableIPC {
			app.DisableIPC[w.Config.Label] = true
		}
		if options.UseHTTPSScheme {
			app.WindowHTTPS[w.Config.Label] = true
		}
	}
	app.Config = c
	// tauri-codegen uses CARGO_PKG_NAME for the crate even when the
	// executable and display name differ. Keep native Gouri defaults.
	app.Package = tauriutils.PackageInfo{
		Name:        cfg.ProductName,
		Version:     version,
		Authors:     cfg.Bundle.Publisher,
		Description: cfg.Bundle.ShortDescription,
		CrateName:   cmp.Or(cfg.Build.CargoPackageName, cfg.MainBinaryName, cfg.ProductName),
	}
	if cfg.Build.CargoPackageName != "" || cfg.Build.CargoAuthors != nil || cfg.Build.CargoDescription != "" {
		// Cargo exposes authors joined by colons. The package description
		// is independent of bundle.shortDescription, even when empty.
		app.Package.Authors = strings.Join(cfg.Build.CargoAuthors, ":")
		app.Package.Description = cfg.Build.CargoDescription
	}
	return app, nil
}

// ConvertWindow translates the options of one window, configured or given to CreateWindow. cfg is
// nil if the application was not configured.
//
// A value that the current backends ignore is ignored here too: a size or minimum size that is not
// positive (except Tauri dimensions), or an unknown theme, color or throttling policy. core.ParseConfig
// refuses some of them earlier.
func ConvertWindow(cfg *core.Config, o core.WindowOptions, s Settings) (Window, error) {
	return convertWindow(cfg, o, s, false)
}

func convertWindow(cfg *core.Config, o core.WindowOptions, s Settings, deferred bool) (Window, error) {
	w := tauriutils.DefaultWindowConfig()
	if o.WindowBehavior != (core.WindowBehavior{}) {
		data, err := json.Marshal(o.WindowBehavior)
		if err != nil {
			return Window{}, fmt.Errorf("window options: %w", err)
		}
		w, err = tauriutils.DecodeWindowConfig(data)
		if err == nil && w.OnNewWindow.URLs != nil {
			features, _ := cfg.Build.TauriForArch(runtime.GOARCH)
			_, err = w.OnNewWindow.URLMatcher(features != nil && features.URLPattern)
		}
		if err != nil {
			return Window{}, fmt.Errorf("window options: %w", err)
		}
	}

	tauriDefaults := cfg != nil && cfg.App.TauriWindowDefaults
	w.Label = o.Label
	if !tauriDefaults {
		w.Label = strings.TrimSpace(o.Label)
		if w.Label == "" {
			w.Label = core.DefaultWindowLabel
		}
	}
	if !deferred && !tauriruntime.IsLabelValid(w.Label) {
		return Window{}, InvalidLabelError{w.Label}
	}
	w.Title = o.Title
	if !tauriDefaults && w.Title == "" {
		w.Title = "Gouri"
		if cfg != nil && cfg.ProductName != "" {
			w.Title = cfg.ProductName
		}
	}

	address, page, err := windowURL(cfg, o.URL, s, o.UseHTTPSScheme)
	if err != nil {
		return Window{}, fmt.Errorf("window %q: %w", w.Label, err)
	}
	w.URL = address
	w.UseHTTPSScheme = o.UseHTTPSScheme

	w.Width, w.Height = core.DefaultWindowWidth, core.DefaultWindowHeight
	size := o.LogicalSize()
	if size.Width != nil && (tauriDefaults || *size.Width >= 0) {
		w.Width = *size.Width
	}
	if size.Height != nil && (tauriDefaults || *size.Height >= 0) {
		w.Height = *size.Height
	}
	if size.MinWidth != nil && (tauriDefaults || *size.MinWidth >= 0) {
		w.MinWidth = size.MinWidth
	}
	if size.MinHeight != nil && (tauriDefaults || *size.MinHeight >= 0) {
		w.MinHeight = size.MinHeight
	}
	// The Tauri builder applies center after the explicit position.
	w.Center = o.Center

	w.Resizable = o.Resizable
	w.Maximizable = o.IsMaximizable()
	w.Minimizable = o.IsMinimizable()
	w.Visible = o.IsVisible()
	w.Decorations = o.HasDecorations()
	w.Shadow = o.HasShadow()
	w.DragDropEnabled = o.IsDragDropEnabled()
	w.Fullscreen = o.Fullscreen
	w.AlwaysOnTop = o.AlwaysOnTop
	w.SkipTaskbar = o.SkipTaskbar
	w.AcceptFirstMouse = o.AcceptFirstMouse
	w.HiddenTitle = o.HiddenTitle
	w.Transparent = o.Transparent

	w.TitleBarStyle = tauriutils.ParseTitleBarStyle(strings.TrimSpace(o.TitleBarStyle))
	if p := o.TrafficLightPosition; p != nil {
		w.TrafficLightPosition = &tauriutils.LogicalPosition{X: p.X, Y: p.Y}
	}
	if !tauriDefaults && s.GOOS == "linux" && (w.HiddenTitle || w.TitleBarStyle != tauriutils.TitleBarStyleVisible) {
		// GTK cannot hide only the title or lay the page under it, so the current backend leaves
		// out the whole title bar. Tauri reads both options on macOS only.
		w.Decorations = false
	}
	switch theme := tauriutils.Theme(strings.ToLower(strings.TrimSpace(o.Theme))); theme {
	case tauriutils.ThemeLight, tauriutils.ThemeDark:
		w.Theme = &theme
	}
	if r, g, b, a, ok := core.ParseHexColor(o.BackgroundColor); ok && (tauriDefaults || !(s.GOOS == "linux" && o.Transparent)) {
		// Tauri passes the window color to Tao even when WebKitGTK makes the webview transparent.
		w.BackgroundColor = &tauriutils.Color{R: r, G: g, B: b, A: a}
	}
	switch policy := tauriutils.BackgroundThrottlingPolicy(strings.ToLower(strings.TrimSpace(o.BackgroundThrottling))); policy {
	case tauriutils.BackgroundThrottlingDisabled, tauriutils.BackgroundThrottlingSuspend, tauriutils.BackgroundThrottlingThrottle:
		w.BackgroundThrottling = &policy
	}
	if o.WindowEffects != nil {
		// Keep the order of fallbacks and use the port's own color and effect validators.
		data, err := json.Marshal(struct {
			Effects *json.RawMessage `json:"windowEffects"`
		}{o.WindowEffects})
		if err != nil {
			return Window{}, fmt.Errorf("windowEffects: %w", err)
		}
		decoded, err := tauriutils.DecodeWindowConfig(data)
		if err != nil {
			return Window{}, fmt.Errorf("windowEffects: %w", err)
		}
		w.WindowEffects = decoded.WindowEffects
	} else if s.GOOS == "darwin" {
		w.WindowEffects = vibrancy(o.Vibrancy)
	}

	if (tauriDefaults && o.UserAgent != "") || (o.EmptyUserAgent && o.UserAgent == "") {
		w.UserAgent = pointer(o.UserAgent)
	} else {
		agent := strings.TrimSpace(o.UserAgent)
		if agent == "" {
			agent = strings.TrimSpace(s.UserAgent)
		}
		w.UserAgent = optional(agent)
	}
	made := Window{Config: w, DisableIPC: o.DisableIPC, NoFirstPage: !page}
	if cfg != nil {
		made.GlobalTauri, made.MacOSPrivateAPI = cfg.App.WithGlobalTauri, cfg.App.MacOSPrivateApi
	}
	return made, nil
}

// vibrancy translates WindowOptions.Vibrancy, which only macOS has. The current backend shows the
// standard material for every name. A name that Tauri knows as a macOS material gets that material,
// any other name still gets the standard one.
func vibrancy(name string) *tauriutils.WindowEffectsConfig {
	if name = strings.TrimSpace(name); name == "" {
		return nil
	}
	effect := tauriutils.WindowEffectAppearanceBased
	for _, known := range macOSMaterials {
		if strings.EqualFold(name, string(known)) {
			effect = known
		}
	}
	return &tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{effect}}
}

var macOSMaterials = []tauriutils.WindowEffect{
	tauriutils.WindowEffectAppearanceBased, tauriutils.WindowEffectLight, tauriutils.WindowEffectDark,
	tauriutils.WindowEffectMediumLight, tauriutils.WindowEffectUltraDark, tauriutils.WindowEffectTitlebar,
	tauriutils.WindowEffectSelection, tauriutils.WindowEffectMenu, tauriutils.WindowEffectPopover,
	tauriutils.WindowEffectSidebar, tauriutils.WindowEffectHeaderView, tauriutils.WindowEffectSheet,
	tauriutils.WindowEffectWindowBackground, tauriutils.WindowEffectHudWindow, tauriutils.WindowEffectFullScreenUI,
	tauriutils.WindowEffectTooltip, tauriutils.WindowEffectContentBackground,
	tauriutils.WindowEffectUnderWindowBackground, tauriutils.WindowEffectUnderPageBackground,
}

// windowURL finds the first page of a window. When app.useTauriOrigin is false,
// the result is always a complete address rooted at gouri://localhost/ so
// existing applications keep their origin byte for byte. When true (and not
// running against a dev server), it uses Tauri's WebviewUrlApp or resolves
// relative URLs against Tauri's OS-specific origin.
func windowURL(cfg *core.Config, own string, s Settings, useHTTPSScheme bool) (address tauriutils.WebviewUrl, page bool, err error) {
	useTauri := cfg != nil && cfg.App.UseTauriOrigin
	base, page := appBaseURL, cfg != nil || s.AppScheme
	dev := activeDevURL(cfg, s)
	frontend := activeFrontendURL(cfg, s)
	switch {
	case dev != "":
		base = dev
		if strings.TrimSpace(s.EnvDevURL) != "" {
			page = true
		}
	case frontend != "":
		base = frontend
	case useTauri:
		base = TauriOrigin(s.GOOS, useHTTPSScheme) + "/"
	}

	if useTauri && (cfg.App.TauriWindowDefaults || frontend != "" && own != "") {
		// Keep app paths verbatim until the manager joins them to the
		// platform origin. Only the exact string "index.html" uses the base
		// unchanged. A dev server override is resolved here instead.
		u := tauriutils.ParseWebviewUrl(own)
		if dev == "" || u.Kind != tauriutils.WebviewUrlApp {
			return u, true, nil
		}
		root, err := porturl.Parse(dev)
		if err != nil {
			return tauriutils.WebviewUrl{}, false, err
		}
		if u.Value != "index.html" {
			root, err = root.Join(u.Value)
			if err != nil {
				return tauriutils.WebviewUrl{}, false, err
			}
		}
		return tauriutils.ParseWebviewUrl(root.AsStr()), true, nil
	}
	target := strings.TrimSpace(own)
	// Tauri's WebviewUrl::App("index.html") uses the app URL itself.
	// History routers observe the path. Keep /index.html and index.html?...
	// distinct, and preserve the full dev server URL for the exact match.
	if useTauri && target == "index.html" {
		target = ""
	}
	switch {
	case target == "" && !page:
		target = "about:blank"
	case target == "" && useTauri && dev == "":
		return tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlApp, Value: "index.html"}, true, nil
	case target == "" && !useTauri && strings.EqualFold(base, appBaseURL):
		target = appBaseURL // the port keeps the case of a host it does not know
	case target == "":
		target = base
	case strings.Contains(target, "://"), strings.HasPrefix(strings.ToLower(target), "about:"):
		page = true
	default:
		target, page = resolveRelativeURL(base, target), true
	}
	parsed, err := porturl.Parse(target)
	if err != nil {
		return tauriutils.WebviewUrl{}, false, fmt.Errorf("invalid URL %q: %w", target, err)
	}
	kind := tauriutils.WebviewUrlCustomProtocol
	if scheme := parsed.Scheme(); scheme == "http" || scheme == "https" {
		kind = tauriutils.WebviewUrlExternal
	}
	return tauriutils.WebviewUrl{Kind: kind, Value: parsed.AsStr()}, page, nil
}

func resolveRelativeURL(base, relative string) string {
	b, baseErr := url.Parse(base)
	r, relativeErr := url.Parse(relative)
	if baseErr == nil && relativeErr == nil {
		if b.Path == "" {
			b.Path = "/"
		}
		return b.ResolveReference(r).String()
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(relative, "/")
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// convertBuild keeps the hook commands for whoever reads the configuration. Only the gouri command
// runs them. An address that is not valid is left out: a packaged application never opens it, and
// windowURL reports it in development.
func convertBuild(b core.BuildConfig) tauriutils.BuildConfig {
	out := tauriutils.DefaultBuildConfig()
	if value := b.Windows.StaticVCRuntime; value != nil {
		out.Windows.StaticVCRuntime = *value
	}
	if b.AdditionalWatchFolders != nil {
		out.AdditionalWatchFolders = clone(b.AdditionalWatchFolders)
	}
	if dev := strings.TrimSpace(b.DevURL); dev != "" {
		if u, err := porturl.Parse(dev); err == nil {
			out.DevURL = pointer(u.AsStr())
		}
	}
	if front := b.FrontendURL(); front != "" {
		out.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistURL, URL: front}
	} else if len(b.FrontendDistFiles) > 0 {
		out.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistFiles, Files: clone(b.FrontendDistFiles)}
	} else {
		dir := b.FrontendDist
		if strings.TrimSpace(dir) == "" {
			dir = core.DefaultFrontendDist
		}
		out.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistDirectory, Directory: dir}
	}
	if h := b.BeforeDevCommand; h != nil {
		out.BeforeDevCommand = &tauriutils.BeforeDevCommand{IsObject: h.Cwd != "" || h.Wait, Script: h.Script, Cwd: optional(h.Cwd), Wait: h.Wait}
	}
	if h := b.BeforeBuildCommand; h != nil {
		out.BeforeBuildCommand = &tauriutils.HookCommand{IsObject: h.Cwd != "", Script: h.Script, Cwd: optional(h.Cwd)}
	}
	if h := b.BeforeBundleCommand; h != nil {
		out.BeforeBundleCommand = &tauriutils.HookCommand{IsObject: h.Cwd != "", Script: h.Script, Cwd: optional(h.Cwd)}
	}
	return out
}

func convertSecurity(c core.SecurityConfig) (tauriutils.SecurityConfig, error) {
	out := tauriutils.DefaultSecurityConfig()
	out.FreezePrototype = c.FreezePrototype
	headers, err := tauriutils.UnmarshalHeadersJSON(c.Headers)
	if err != nil {
		return out, fmt.Errorf("config: app.security.headers: %w", err)
	}
	out.Headers = headers
	if len(c.Pattern) != 0 {
		out.Pattern, err = tauriutils.UnmarshalPatternJSON(c.Pattern)
		if err != nil {
			return out, fmt.Errorf("config: app.security.pattern: %w", err)
		}
	}
	if csp := strings.TrimSpace(c.CSP); csp != "" {
		out.Csp = &tauriutils.Csp{IsPolicy: true, Policy: gouricsp.AllowCommands(csp)}
	}
	if dev := strings.TrimSpace(c.DevCSP); dev != "" {
		out.DevCsp = &tauriutils.Csp{IsPolicy: true, Policy: gouricsp.AllowCommands(dev)}
	}
	if d := c.DangerousDisableAssetCSPModification; d != nil {
		out.DangerousDisableAssetCspModification = tauriutils.DisabledCspModificationKind{IsList: d.Directives != nil, Flag: d.All, List: clone(d.Directives)}
	}
	if p := c.AssetProtocol; p != nil {
		out.AssetProtocol.Enable = p.Enable
		if p.Scope.Deny == nil && p.Scope.RequireLiteralLeadingDot == nil {
			out.AssetProtocol.Scope.AllowedPaths = clone(p.Scope.Allow)
		} else {
			scope := tauriutils.FsScope{IsScope: true, Allow: clone(p.Scope.Allow), Deny: clone(p.Scope.Deny)}
			if dot := p.Scope.RequireLiteralLeadingDot; dot != nil {
				scope.RequireLiteralLeadingDot = pointer(*dot)
			}
			out.AssetProtocol.Scope = scope
		}
	}
	if len(c.Capabilities) > 0 {
		data, err := json.Marshal(c.Capabilities)
		if err != nil {
			return out, fmt.Errorf("config: app.security.capabilities: %w", err)
		}
		parsed, err := tauriutils.UnmarshalConfigJSON(`{"identifier":"","app":{"security":{"capabilities":` + string(data) + `}}}`)
		if err != nil {
			return out, fmt.Errorf("config: app.security.capabilities: %w", err)
		}
		out.Capabilities = parsed.App.Security.Capabilities
	}
	return out, nil
}

func copyString(s *string) *string {
	if s == nil {
		return nil
	}
	return pointer(*s)
}

func convertBundle(b core.BundleConfig) tauriutils.BundleConfig {
	out := tauriutils.DefaultBundleConfig()
	out.UseLocalToolsDir = b.UseLocalToolsDir
	if b.Active != nil {
		out.Active = *b.Active
	}
	if b.Targets != nil && !slices.Contains(b.Targets, "all") {
		out.Targets = tauriutils.BundleTarget{Kind: tauriutils.BundleTargetList, List: make([]tauriutils.BundleType, len(b.Targets))}
		for i, name := range b.Targets {
			out.Targets.List[i] = tauriutils.BundleType(name)
		}
	}
	out.Icon = clone(b.Icon)
	if b.Resources != nil {
		r := &tauriutils.BundleResources{List: []string{}, Map: map[string]string{}}
		for _, entry := range b.Resources {
			r.IsMap = r.IsMap || entry.Dest != ""
			r.List = append(r.List, entry.Source)
			r.Map[entry.Source] = entry.Dest
		}
		if r.IsMap {
			r.List = nil
		} else {
			r.Map = nil
		}
		out.Resources = r
	}
	if b.ExternalBin != nil {
		out.ExternalBin = pointer(clone(b.ExternalBin))
	}
	if win := b.Windows; win != nil {
		out.Windows.BundleVCRuntime = win.BundleVCRuntime
		out.Windows.MinimumWebview2Version = optional(win.MinimumWebview2Version)
		if win.AllowDowngrades != nil {
			out.Windows.AllowDowngrades = *win.AllowDowngrades
		}
		if mode := win.WebviewInstallMode; mode != nil {
			m := tauriutils.WebviewInstallMode{Type: mode.Type}
			switch mode.Type {
			case core.WebviewInstallFixedRuntime:
				m.Path = mode.Path
			case core.WebviewInstallDownloadBootstrapper, core.WebviewInstallEmbedBootstrapper, core.WebviewInstallOfflineInstaller:
				m.Silent = mode.Silent == nil || *mode.Silent
			}
			out.Windows.WebviewInstallMode = m
		}
	}
	if mac := b.MacOS; mac != nil {
		out.MacOS.HardenedRuntime = mac.HardenedRuntime
		if mac.Files != nil {
			out.MacOS.Files = maps.Clone(mac.Files)
		}
		out.MacOS.BundleName = copyString(mac.BundleName)
		out.MacOS.BundleVersion = copyString(mac.BundleVersion)
		out.MacOS.ExceptionDomain = copyString(mac.ExceptionDomain)
		out.MacOS.ProviderShortName = copyString(mac.ProviderShortName)
		if mac.MinimumSystemVersion != nil {
			out.MacOS.MinimumSystemVersion = optional(*mac.MinimumSystemVersion)
		}
	}
	out.Category = optional(b.Category)
	out.Publisher = optional(b.Publisher)
	out.Homepage = optional(b.Homepage)
	out.Copyright = optional(b.Copyright)
	out.License = optional(b.License)
	out.LicenseFile = optional(b.LicenseFile)
	out.ShortDescription = optional(b.ShortDescription)
	out.LongDescription = optional(b.LongDescription)
	if b.EmptyLongDescription {
		out.LongDescription = pointer(b.LongDescription)
	}
	return out
}

func convertPlugins(p *core.PluginsConfig) (tauriutils.PluginConfig, error) {
	if p == nil {
		return tauriutils.PluginConfig{}, nil
	}
	// The JSON form of core has the names of Tauri. The decoder of the port reads numbers as Rust does.
	data, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("config: plugins: %w", err)
	}
	c, err := tauriutils.UnmarshalConfigJSON(`{"identifier":"","plugins":` + string(data) + `}`)
	if err != nil {
		return nil, fmt.Errorf("config: plugins: %w", err)
	}
	return c.Plugins, nil
}

func pointer[T any](v T) *T { return &v }

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// clone never returns nil, as the lists of the port are never nil after decoding.
func clone(list []string) []string { return append([]string{}, list...) }
