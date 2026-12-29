package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"runtime"
	"sort"
	"strings"
)

const (
	DefaultVersion      = "0.1.0"
	DefaultFrontendDist = "./dist"
	DefaultWindowLabel  = "main"
	DefaultWindowWidth  = 1024
	DefaultWindowHeight = 768
)

// Config defines the application configuration loaded from gouri.conf.json.
type Config struct {
	Schema         string         `json:"$schema,omitempty"`
	ProductName    string         `json:"productName"`
	MainBinaryName string         `json:"mainBinaryName,omitempty"`
	Version        string         `json:"version"`
	Identifier     string         `json:"identifier"`
	Build          BuildConfig    `json:"build"`
	App            AppConfig      `json:"app"`
	Bundle         BundleConfig   `json:"bundle,omitempty"`
	Plugins        *PluginsConfig `json:"plugins,omitempty"`
	Assets         fs.FS          `json:"-"`
}

// PluginsConfig configures built-in Gouri plugins declared in gouri.conf.json.
type PluginsConfig struct {
	Updater *UpdaterPluginConfig `json:"updater,omitempty"`
	// Other holds plugins.<name> for plugins Gouri does not ship (an app's own plugins),
	// kept verbatim like Tauri's open plugins map. Read it with Config.PluginConfig.
	Other map[string]json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes the built-in plugin sections strictly and keeps the others as raw JSON.
func (p *PluginsConfig) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*p = PluginsConfig{}
	for name, value := range raw {
		switch name {
		case "updater":
			if err := json.Unmarshal(value, &p.Updater); err != nil {
				return fmt.Errorf("plugins.updater: %w", err)
			}
		default:
			if p.Other == nil {
				p.Other = map[string]json.RawMessage{}
			}
			p.Other[name] = append(json.RawMessage(nil), value...)
		}
	}
	return nil
}

// MarshalJSON writes the built-in plugin sections and the app-defined ones.
func (p PluginsConfig) MarshalJSON() ([]byte, error) {
	out := make(map[string]any, len(p.Other)+1)
	for name, value := range p.Other {
		out[name] = value
	}
	if p.Updater != nil {
		out["updater"] = p.Updater
	}
	return json.Marshal(out)
}

// PluginConfig returns the raw plugins.<name> object of an app-defined plugin, or nil.
func (c Config) PluginConfig(name string) json.RawMessage {
	if c.Plugins == nil {
		return nil
	}
	return c.Plugins.Other[name]
}

// UpdaterPluginConfig configures the built-in application auto-updater plugin.
type UpdaterPluginConfig struct {
	PubKey    string   `json:"pubkey,omitempty"`
	Endpoints []string `json:"endpoints,omitempty"`
	// RequireSignedVersion rejects update signatures that record no version.
	RequireSignedVersion bool `json:"requireSignedVersion,omitempty"`
	// AllowDowngrades accepts any update version other than the running one.
	AllowDowngrades bool `json:"allowDowngrades,omitempty"`
	// Windows configures the Windows installer run by the updater.
	Windows *UpdaterWindowsConfig `json:"windows,omitempty"`
	// The following three are for tauriplugin.Updater, which refuses an endpoint without HTTPS, an invalid certificate
	// and a wrong host name unless they are set. The updater of pkg/plugin does not read them.
	DangerousInsecureTransportProtocol bool `json:"dangerousInsecureTransportProtocol,omitempty"`
	DangerousAcceptInvalidCerts        bool `json:"dangerousAcceptInvalidCerts,omitempty"`
	DangerousAcceptInvalidHostnames    bool `json:"dangerousAcceptInvalidHostnames,omitempty"`
}

// UpdaterWindowsConfig mirrors tauri-plugin-updater's plugins.updater.windows.
type UpdaterWindowsConfig struct {
	// InstallMode is "passive" (default), "basicUi" or "quiet".
	InstallMode   string   `json:"installMode,omitempty"`
	InstallerArgs []string `json:"installerArgs,omitempty"`
}

// BundleConfig configures application bundle resources such as icons, native frameworks,
// extra resources, and platform-specific bundle metadata.
type BundleConfig struct {
	// The mobile CLI decodes these with tauri-utils at build time.
	IOS     json.RawMessage `json:"iOS,omitempty"`
	Android json.RawMessage `json:"android,omitempty"`
	// IOSPlistDir locates automatic Info.plist and Info.ios.plist inputs
	// when migration moved the configuration away from the source directory.
	IOSPlistDir string `json:"iOSPlistDir,omitempty"`
	// UseLocalToolsDir stores bundler downloads in target/.tauri. Migration
	// preserves the Cargo working directory and any non-default target
	// directory so a Go build can resolve the same paths without Cargo.
	UseLocalToolsDir bool   `json:"useLocalToolsDir,omitempty"`
	ToolsBaseDir     string `json:"toolsBaseDir,omitempty"`
	ToolsTargetDir   string `json:"toolsTargetDir,omitempty"`
	// FileAssociations preserves Tauri's document types, extensions and MIME
	// settings. The desktop adapter and bundlers share the Tauri decoder.
	FileAssociations json.RawMessage `json:"fileAssociations,omitempty"`
	// Category is the Tauri application category for the desktop menu and Info.plist.
	Category   string          `json:"category,omitempty"`
	Icon       []string        `json:"icon,omitempty"`
	Frameworks []string        `json:"frameworks,omitempty"`
	Resources  BundleResources `json:"resources,omitempty"`
	// PreserveResourceGlobPaths keeps subdirectories for a Tauri list that
	// migration rebased into a source-to-destination map. Explicit Tauri
	// glob maps place each file directly under its destination.
	PreserveResourceGlobPaths bool `json:"preserveResourceGlobPaths,omitempty"`
	// ExternalBin lists sidecar binaries like Tauri's bundle.externalBin: each entry is a
	// path without the target suffix; `gouri build` copies "<path>-<rust-target-triple>"
	// (plus ".exe" on Windows) next to the app executable as "<name>" (Contents/MacOS on macOS).
	ExternalBin []string `json:"externalBin,omitempty"`
	// CreateUpdaterArtifacts mirrors Tauri's bundle.createUpdaterArtifacts: true signs the
	// updater artifacts with minisign, "v1Compatible" also wraps installers the way the
	// Tauri v1 updater expects. It requires plugins.updater.pubkey.
	CreateUpdaterArtifacts UpdaterArtifacts   `json:"createUpdaterArtifacts,omitempty"`
	MacOS                  *MacOSBundleConfig `json:"macOS,omitempty"`
	// Active controls packaging for Tauri v2 projects. When unset in a
	// native Gouri project, configuring targets opts into packaging.
	Active *bool `json:"active,omitempty"`
	// Targets mirrors Tauri's bundle.targets: "all" or a list of installer formats to
	// build after the app (app, dmg, deb, rpm, appimage, pacman, nsis, msi). Formats for another OS are
	// ignored, like tauri-bundler. With active=true an omitted list means "all".
	// Keep an explicitly empty list through a config round trip.
	Targets BundleTargets `json:"targets,omitzero"`
	// Publisher, Homepage, Copyright, ShortDescription and LongDescription fill installer
	// metadata the way tauri-bundler does (deb Maintainer/Description, NSIS and MSI
	// publisher, Add/Remove Programs links).
	Publisher        string `json:"publisher,omitempty"`
	Homepage         string `json:"homepage,omitempty"`
	Copyright        string `json:"copyright,omitempty"`
	ShortDescription string `json:"shortDescription,omitempty"`
	LongDescription  string `json:"longDescription,omitempty"`
	// EmptyLongDescription preserves an explicit empty string. In an RPM it
	// suppresses the fallback to ShortDescription without changing its value.
	EmptyLongDescription bool `json:"-"`
	// License is bundle.license, the package's license identifier (the RPM License tag).
	License string `json:"license,omitempty"`
	// LicenseFile is bundle.licenseFile, shown on the Windows installers' license page.
	LicenseFile string               `json:"licenseFile,omitempty"`
	Linux       *LinuxBundleConfig   `json:"linux,omitempty"`
	Windows     *WindowsBundleConfig `json:"windows,omitempty"`
}

// Keep the public string field while distinguishing an explicit "" from an
// absent or null longDescription, including across platform overlays.
type bundleWire BundleConfig

func (b BundleConfig) MarshalJSON() ([]byte, error) {
	if b.LongDescription != "" || !b.EmptyLongDescription {
		return json.Marshal(bundleWire(b))
	}
	return json.Marshal(struct {
		bundleWire
		LongDescription string `json:"longDescription"`
	}{bundleWire: bundleWire(b)})
}

func (b *BundleConfig) UnmarshalJSON(data []byte) error {
	v := struct {
		*bundleWire
		LongDescription *string `json:"longDescription"`
	}{bundleWire: (*bundleWire)(b)}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	b.EmptyLongDescription = v.LongDescription != nil && *v.LongDescription == ""
	if v.LongDescription != nil {
		b.LongDescription = *v.LongDescription
	}
	return nil
}

// WindowsBundleConfig is bundle.windows.
type WindowsBundleConfig struct {
	// These settings apply only during packaging. A custom command takes
	// precedence over the default Windows SDK signing tool.
	DigestAlgorithm       *string         `json:"digestAlgorithm,omitempty"`
	CertificateThumbprint *string         `json:"certificateThumbprint,omitempty"`
	TimestampURL          *string         `json:"timestampUrl,omitempty"`
	TSP                   bool            `json:"tsp,omitempty"`
	SignCommand           json.RawMessage `json:"signCommand,omitempty"`
	// SignCommandDir retains the source project directory for relative paths.
	SignCommandDir string `json:"signCommandDir,omitempty"`
	// BundleVCRuntime adds the Visual C++ runtime DLLs for the target architecture to NSIS and MSI.
	BundleVCRuntime bool        `json:"bundleVCRuntime,omitempty"`
	Wix             *WixConfig  `json:"wix,omitempty"`
	NSIS            *NSISConfig `json:"nsis,omitempty"`
	// WebviewInstallMode is how the installers make sure the WebView2 runtime is
	// present; unset is {"type": "downloadBootstrapper", "silent": true}, like Tauri.
	WebviewInstallMode *WebviewInstallMode `json:"webviewInstallMode,omitempty"`
	// MinimumWebview2Version makes the installers update an older WebView2 runtime.
	MinimumWebview2Version string `json:"minimumWebview2Version,omitempty"`
	// AllowDowngrades lets an installer replace a newer installed version; unset is true.
	AllowDowngrades *bool `json:"allowDowngrades,omitempty"`
}

// WebviewInstallMode is tauri-utils' WebviewInstallMode: {"type": "skip"},
// {"type": "downloadBootstrapper"|"embedBootstrapper"|"offlineInstaller", "silent": b}.
// A fixedRuntime path names the WebView2 folder relative to the installed executable.
type WebviewInstallMode struct {
	Type   string `json:"type"`
	Silent *bool  `json:"silent,omitempty"`
	Path   string `json:"path,omitempty"`
	// Source is used only when migration moves the build configuration.
	// It locates the original folder without changing the installed path.
	Source string `json:"source,omitempty"`
}

// WebView2 install modes.
const (
	WebviewInstallSkip                 = "skip"
	WebviewInstallDownloadBootstrapper = "downloadBootstrapper"
	WebviewInstallEmbedBootstrapper    = "embedBootstrapper"
	WebviewInstallOfflineInstaller     = "offlineInstaller"
	WebviewInstallFixedRuntime         = "fixedRuntime"
)

// WixConfig is bundle.windows.wix. UpgradeCode replaces the GUID tauri-bundler derives
// from productName, so a renamed product still upgrades its earlier MSI installs.
type WixConfig struct {
	UpgradeCode string `json:"upgradeCode,omitempty"`
	// Version overrides the MSI ProductVersion (major.minor.patch[.build]).
	Version string `json:"version,omitempty"`
	// Language is the MSI language or languages; one MSI is built per language.
	Language WixLanguage `json:"language,omitzero"`
	// Template is a custom handlebars main.wxs using tauri-bundler's variables.
	Template string `json:"template,omitempty"`
	// FragmentPaths are extra .wxs sources compiled and linked into the MSI.
	FragmentPaths      []string `json:"fragmentPaths,omitempty"`
	ComponentGroupRefs []string `json:"componentGroupRefs,omitempty"`
	ComponentRefs      []string `json:"componentRefs,omitempty"`
	FeatureGroupRefs   []string `json:"featureGroupRefs,omitempty"`
	FeatureRefs        []string `json:"featureRefs,omitempty"`
	MergeRefs          []string `json:"mergeRefs,omitempty"`
	// EnableElevatedUpdateTask installs tauri-bundler's "Update <productName> - Skip UAC"
	// scheduled task.
	EnableElevatedUpdateTask bool `json:"enableElevatedUpdateTask,omitempty"`
	// BannerPath (493x58) and DialogImagePath (493x312) are WixUI bitmaps.
	BannerPath      string `json:"bannerPath,omitempty"`
	DialogImagePath string `json:"dialogImagePath,omitempty"`
	FipsCompliant   bool   `json:"fipsCompliant,omitempty"`
}

// WixLanguage is tauri-utils' WixLanguage: a language ("en-US", the default), a list of
// languages, or a map of language to {"localePath": "<.wxl file>"}.
type WixLanguage struct {
	entries []WixLanguageEntry
	form    int // 0 one, 1 list, 2 map
}

// WixLanguageEntry is one MSI language and its optional localization file.
type WixLanguageEntry struct {
	Language   string
	LocalePath string
}

// NewWixLanguage returns the list form of WixLanguage.
func NewWixLanguage(entries ...WixLanguageEntry) WixLanguage {
	form := 1
	for _, e := range entries {
		if e.LocalePath != "" {
			form = 2
		}
	}
	return WixLanguage{entries: entries, form: form}
}

// Entries returns the languages to build, en-US when none is set; the map form is sorted.
func (l WixLanguage) Entries() []WixLanguageEntry {
	if len(l.entries) == 0 {
		return []WixLanguageEntry{{Language: "en-US"}}
	}
	return append([]WixLanguageEntry(nil), l.entries...)
}

// IsZero reports an unset language, for omitempty.
func (l WixLanguage) IsZero() bool { return len(l.entries) == 0 }

// UnmarshalJSON accepts the string, list and map forms.
func (l *WixLanguage) UnmarshalJSON(data []byte) error {
	var one string
	if err := json.Unmarshal(data, &one); err == nil {
		*l = WixLanguage{entries: []WixLanguageEntry{{Language: one}}}
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		*l = WixLanguage{form: 1}
		for _, s := range list {
			l.entries = append(l.entries, WixLanguageEntry{Language: s})
		}
		return nil
	}
	var m map[string]struct {
		LocalePath *string `json:"localePath"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return errors.New(`bundle.windows.wix.language must be a language, a list of languages or a map of language to {"localePath": ...}`)
	}
	*l = WixLanguage{form: 2}
	for lang, c := range m {
		e := WixLanguageEntry{Language: lang}
		if c.LocalePath != nil {
			e.LocalePath = *c.LocalePath
		}
		l.entries = append(l.entries, e)
	}
	sort.Slice(l.entries, func(i, j int) bool { return l.entries[i].Language < l.entries[j].Language })
	return nil
}

// MarshalJSON writes the form the language was given in.
func (l WixLanguage) MarshalJSON() ([]byte, error) {
	switch {
	case len(l.entries) == 0:
		return []byte(`null`), nil
	case l.form == 0 && len(l.entries) == 1:
		return json.Marshal(l.entries[0].Language)
	case l.form == 2:
		m := map[string]map[string]string{}
		for _, e := range l.entries {
			c := map[string]string{}
			if e.LocalePath != "" {
				c["localePath"] = e.LocalePath
			}
			m[e.Language] = c
		}
		return json.Marshal(m)
	}
	list := make([]string, len(l.entries))
	for i, e := range l.entries {
		list[i] = e.Language
	}
	return json.Marshal(list)
}

// WithLocalePaths returns l with each locale path mapped by f (gouri migrate rebases them).
func (l WixLanguage) WithLocalePaths(f func(string) string) WixLanguage {
	out := WixLanguage{form: l.form, entries: append([]WixLanguageEntry(nil), l.entries...)}
	for i := range out.entries {
		if out.entries[i].LocalePath != "" {
			out.entries[i].LocalePath = f(out.entries[i].LocalePath)
		}
	}
	return out
}

// NSISConfig is bundle.windows.nsis, with tauri-utils' NsisConfig fields. gouri build
// renders tauri-bundler's installer.nsi (or Template) with them; paths are relative to the
// app directory.
type NSISConfig struct {
	// Template is a custom handlebars .nsi template using tauri-bundler's variables.
	Template string `json:"template,omitempty"`
	// InstallerTarget is "x86-unicode" (the default), "x86-ansi" or "amd64-unicode".
	InstallerTarget        string `json:"installerTarget,omitempty"`
	HeaderImage            string `json:"headerImage,omitempty"`
	SidebarImage           string `json:"sidebarImage,omitempty"`
	InstallerIcon          string `json:"installerIcon,omitempty"`
	UninstallerIcon        string `json:"uninstallerIcon,omitempty"`
	UninstallerHeaderImage string `json:"uninstallerHeaderImage,omitempty"`
	// InstallMode is "currentUser" (the default), "perMachine" or "both" (the user picks
	// on an install-mode page; silent installs take /ALLUSERS or /CURRENTUSER).
	InstallMode string `json:"installMode,omitempty"`
	// Languages are NSIS language names; unset is ["English"].
	Languages []string `json:"languages,omitempty"`
	// CustomLanguageFiles maps a language to an .nsh file with tauri-bundler's messages.
	CustomLanguageFiles     map[string]string `json:"customLanguageFiles,omitempty"`
	DisplayLanguageSelector bool              `json:"displayLanguageSelector,omitempty"`
	// Compression is "lzma" (the default), "zlib", "bzip2" or "none".
	Compression     string `json:"compression,omitempty"`
	StartMenuFolder string `json:"startMenuFolder,omitempty"`
	// InstallerHooks is an .nsh file defining NSIS_HOOK_PREINSTALL, NSIS_HOOK_POSTINSTALL,
	// NSIS_HOOK_PREUNINSTALL, NSIS_HOOK_POSTUNINSTALL or NSIS_HOOK_PREFINISHPAGE macros.
	InstallerHooks string `json:"installerHooks,omitempty"`
	// MinimumWebview2Version is the deprecated spelling of
	// bundle.windows.minimumWebview2Version.
	MinimumWebview2Version string `json:"minimumWebview2Version,omitempty"`
}

// NSIS install modes.
const (
	NSISInstallCurrentUser = "currentUser"
	NSISInstallPerMachine  = "perMachine"
	NSISInstallBoth        = "both"
)

// LinuxBundleConfig is bundle.linux.
type LinuxBundleConfig struct {
	Deb      *DebConfig      `json:"deb,omitempty"`
	Rpm      *RpmConfig      `json:"rpm,omitempty"`
	Pacman   *PacmanConfig   `json:"pacman,omitempty"`
	AppImage *AppImageConfig `json:"appimage,omitempty"`
}

// PacmanConfig is bundle.linux.pacman in Tauri 2.13. An explicit empty
// package name or release is invalid, unlike an omitted one.
type PacmanConfig struct {
	Pkgname         *string           `json:"pkgname,omitempty"`
	Pkgrel          *string           `json:"pkgrel,omitempty"`
	Epoch           *uint32           `json:"epoch,omitempty"`
	Maintainer      *string           `json:"maintainer,omitempty"`
	Depends         []string          `json:"depends,omitempty"`
	Optdepends      []string          `json:"optdepends,omitempty"`
	Provides        []string          `json:"provides,omitempty"`
	Conflicts       []string          `json:"conflicts,omitempty"`
	Replaces        []string          `json:"replaces,omitempty"`
	Files           map[string]string `json:"files,omitempty"`
	DesktopTemplate string            `json:"desktopTemplate,omitempty"`
	Install         string            `json:"install,omitempty"`
	Changelog       string            `json:"changelog,omitempty"`
	Source          []string          `json:"source,omitempty"`
}

// AppImageConfig is bundle.linux.appimage. The AppImage always carries the build host's
// GTK 3 and WebKitGTK, like tauri-bundler.
type AppImageConfig struct {
	// BundleMediaFramework also bundles GStreamer and its plugins, for audio and video.
	BundleMediaFramework bool `json:"bundleMediaFramework,omitempty"`
	// Files maps a path inside the AppImage to a file or directory, relative to the app
	// directory, copied there.
	Files map[string]string `json:"files,omitempty"`
}

// RpmConfig is bundle.linux.rpm, with tauri-utils' RpmConfig fields. Paths are relative to
// the app directory. Depends, Recommends, Provides, Conflicts and Obsoletes entries are a
// package name, "name op version" (op is one of = < > <= >=) or an rpm rich dependency in
// parentheses.
type RpmConfig struct {
	Depends    []string `json:"depends,omitempty"`
	Recommends []string `json:"recommends,omitempty"`
	Provides   []string `json:"provides,omitempty"`
	Conflicts  []string `json:"conflicts,omitempty"`
	Obsoletes  []string `json:"obsoletes,omitempty"`
	// Release is the RPM release; empty means "1".
	Release string `json:"release,omitempty"`
	Epoch   uint32 `json:"epoch,omitempty"`
	// Files maps an absolute path in the package to a file or directory in the app; a
	// directory is copied recursively.
	Files map[string]string `json:"files,omitempty"`
	// DesktopTemplate is a handlebars template for the .desktop entry, rendered with
	// tauri-bundler's main.desktop variables (categories, comment, exec, exec_arg, icon,
	// name, mime_type, long_description).
	DesktopTemplate   string `json:"desktopTemplate,omitempty"`
	PreInstallScript  string `json:"preInstallScript,omitempty"`
	PostInstallScript string `json:"postInstallScript,omitempty"`
	PreRemoveScript   string `json:"preRemoveScript,omitempty"`
	PostRemoveScript  string `json:"postRemoveScript,omitempty"`
	// Compression of the payload; unset is gzip level 6, like tauri-bundler.
	Compression *RpmCompression `json:"compression,omitempty"`
}

// RpmCompression is tauri-utils' RpmCompression: {"type": "gzip"|"zstd"|"xz"|"bzip2",
// "level": n} or {"type": "none"}. A level outside the algorithm's range is clamped, like
// tauri-bundler; an omitted level uses the algorithm's default.
type RpmCompression struct {
	Type  string `json:"type"`
	Level *int   `json:"level,omitempty"`
}

// RPM payload compression types.
const (
	RpmCompressionGzip  = "gzip"
	RpmCompressionZstd  = "zstd"
	RpmCompressionXz    = "xz"
	RpmCompressionBzip2 = "bzip2"
	RpmCompressionNone  = "none"
)

// DebConfig is bundle.linux.deb. File and script sources are relative to the
// app directory. The builder packages maintainer scripts without running them.
type DebConfig struct {
	Compression *DebCompression `json:"compression,omitempty"`
	Depends     []string        `json:"depends,omitempty"`
	Recommends  []string        `json:"recommends,omitempty"`
	Provides    []string        `json:"provides,omitempty"`
	Conflicts   []string        `json:"conflicts,omitempty"`
	Replaces    []string        `json:"replaces,omitempty"`
	// Files maps an absolute or package-relative destination to a file or directory.
	Files             map[string]string `json:"files,omitempty"`
	Changelog         string            `json:"changelog,omitempty"`
	PreInstallScript  string            `json:"preInstallScript,omitempty"`
	PostInstallScript string            `json:"postInstallScript,omitempty"`
	PreRemoveScript   string            `json:"preRemoveScript,omitempty"`
	PostRemoveScript  string            `json:"postRemoveScript,omitempty"`
	Section           string            `json:"section,omitempty"`
	Priority          string            `json:"priority,omitempty"`
	// DesktopTemplate is a handlebars template for the .desktop entry of the .deb and the
	// AppImage, like tauri-bundler's (see RpmConfig.DesktopTemplate).
	DesktopTemplate string `json:"desktopTemplate,omitempty"`
}

// Bundle target names accepted in bundle.targets and gouri build --bundles.
const (
	BundleTargetApp      = "app"
	BundleTargetDMG      = "dmg"
	BundleTargetDeb      = "deb"
	BundleTargetRpm      = "rpm"
	BundleTargetAppImage = "appimage"
	BundleTargetPacman   = "pacman"
	BundleTargetNSIS     = "nsis"
	BundleTargetMSI      = "msi"
)

// BundleTargetsForOS lists the formats "all" means on goos, in tauri-bundler's order.
func BundleTargetsForOS(goos string) []string {
	switch goos {
	case "darwin":
		return []string{BundleTargetApp, BundleTargetDMG}
	case "windows":
		return []string{BundleTargetNSIS, BundleTargetMSI}
	case "linux":
		return []string{BundleTargetDeb, BundleTargetRpm, BundleTargetAppImage, BundleTargetPacman}
	}
	return nil
}

// BundleTargets is bundle.targets: "all", one format name, or a list of them.
type BundleTargets []string

// ParseBundleTargets validates a comma-separated or JSON-decoded list of target names.
func ParseBundleTargets(names []string) (BundleTargets, error) {
	var out BundleTargets
	seen := map[string]bool{}
	for _, raw := range names {
		name := strings.ToLower(strings.TrimSpace(raw))
		switch name {
		case "":
			continue
		case "all", BundleTargetApp, BundleTargetDMG, BundleTargetDeb, BundleTargetRpm, BundleTargetAppImage, BundleTargetPacman, BundleTargetNSIS, BundleTargetMSI:
		case "updater":
			return nil, errors.New("bundle target \"updater\" is Tauri v1 only; set bundle.createUpdaterArtifacts instead")
		default:
			return nil, fmt.Errorf("unknown bundle target %q (valid: all, app, dmg, deb, rpm, appimage, pacman, nsis, msi)", raw)
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out, nil
}

// UnmarshalJSON accepts "all", a single target name, or an array of names, like Tauri.
func (t *BundleTargets) UnmarshalJSON(data []byte) error {
	var one string
	if err := json.Unmarshal(data, &one); err == nil {
		parsed, err := ParseBundleTargets([]string{one})
		if err != nil {
			return fmt.Errorf("bundle.targets: %w", err)
		}
		*t = parsed
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("bundle.targets must be \"all\", a target name or a list of them: %w", err)
	}
	parsed, err := ParseBundleTargets(list)
	if err != nil {
		return fmt.Errorf("bundle.targets: %w", err)
	}
	if parsed == nil && list != nil {
		parsed = BundleTargets{}
	}
	*t = parsed
	return nil
}

// Resolve returns the formats to build on goos: "all" expands to BundleTargetsForOS, and
// formats that belong to another OS are dropped.
func (t BundleTargets) Resolve(goos string) []string {
	valid := BundleTargetsForOS(goos)
	want := map[string]bool{}
	for _, name := range t {
		if name == "all" {
			for _, v := range valid {
				want[v] = true
			}
			continue
		}
		want[name] = true
	}
	var out []string
	for _, v := range valid {
		if want[v] {
			out = append(out, v)
		}
	}
	return out
}

// UpdaterArtifacts is bundle.createUpdaterArtifacts: false, true, or "v1Compatible".
type UpdaterArtifacts uint8

const (
	// UpdaterArtifactsOff creates no updater artifacts (Tauri's default).
	UpdaterArtifactsOff UpdaterArtifacts = iota
	// UpdaterArtifactsOn creates and signs artifacts for the Tauri v2 updater.
	UpdaterArtifactsOn
	// UpdaterArtifactsV1Compatible also creates the archives the Tauri v1 updater installs.
	UpdaterArtifactsV1Compatible
)

// UnmarshalJSON accepts a boolean or the string "v1Compatible", like Tauri.
func (u *UpdaterArtifacts) UnmarshalJSON(data []byte) error {
	switch strings.TrimSpace(string(data)) {
	case "true":
		*u = UpdaterArtifactsOn
	case "false", "null":
		*u = UpdaterArtifactsOff
	case `"v1Compatible"`:
		*u = UpdaterArtifactsV1Compatible
	default:
		return fmt.Errorf("bundle.createUpdaterArtifacts must be true, false, or \"v1Compatible\", got %s", data)
	}
	return nil
}

// MarshalJSON writes the Tauri spelling.
func (u UpdaterArtifacts) MarshalJSON() ([]byte, error) {
	switch u {
	case UpdaterArtifactsOn:
		return []byte("true"), nil
	case UpdaterArtifactsV1Compatible:
		return []byte(`"v1Compatible"`), nil
	default:
		return []byte("false"), nil
	}
}

// BundleResource maps a source file, directory, or glob pattern to an optional destination
// path relative to Contents/Resources/.
type BundleResource struct {
	Source string `json:"source"`
	Dest   string `json:"dest,omitempty"`
}

// BundleResources parses bundle.resources from either a JSON array of source paths
// (e.g. ["assets/a.bin", "templates/*"]) or a JSON object mapping source -> dest
// (e.g. {"assets/a.bin": "data/a.bin"}).
type BundleResources []BundleResource

// UnmarshalJSON decodes bundle.resources from either a string array or a string->string map.
func (r *BundleResources) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*r = nil
		return nil
	}
	switch trimmed[0] {
	case '[':
		var list []string
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return fmt.Errorf("bundle.resources array: %w", err)
		}
		out := make(BundleResources, 0, len(list))
		for _, item := range list {
			out = append(out, BundleResource{Source: item})
		}
		*r = out
		return nil
	case '{':
		var mapping map[string]string
		if err := json.Unmarshal(trimmed, &mapping); err != nil {
			return fmt.Errorf("bundle.resources map: %w", err)
		}
		keys := make([]string, 0, len(mapping))
		for k := range mapping {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(BundleResources, 0, len(keys))
		for _, k := range keys {
			out = append(out, BundleResource{
				Source: k,
				Dest:   mapping[k],
			})
		}
		*r = out
		return nil
	default:
		return errors.New("bundle.resources must be a JSON array of strings or object mapping source to destination")
	}
}

// MarshalJSON encodes BundleResources as a JSON array when no explicit destinations are set,
// or as a JSON object map otherwise.
func (r BundleResources) MarshalJSON() ([]byte, error) {
	if len(r) == 0 {
		return []byte("null"), nil
	}
	hasDest := false
	for _, entry := range r {
		if entry.Dest != "" {
			hasDest = true
			break
		}
	}
	if !hasDest {
		list := make([]string, 0, len(r))
		for _, entry := range r {
			list = append(list, entry.Source)
		}
		return json.Marshal(list)
	}
	mapping := make(map[string]string, len(r))
	for _, entry := range r {
		mapping[entry.Source] = entry.Dest
	}
	return json.Marshal(mapping)
}

// MacOSBundleConfig configures macOS-specific .app bundle overrides, native frameworks,
// and code-signing settings.
type MacOSBundleConfig struct {
	// DMG contains Tauri's Finder layout and background for a disk image.
	DMG json.RawMessage `json:"dmg,omitempty"`
	// Files maps destinations under the app's Contents directory to source
	// files or directories relative to the configuration file.
	Files             map[string]string `json:"files,omitempty"`
	ProviderShortName *string           `json:"providerShortName,omitempty"`
	BundleName        *string           `json:"bundleName,omitempty"`
	BundleVersion     *string           `json:"bundleVersion,omitempty"`
	ExceptionDomain   *string           `json:"exceptionDomain,omitempty"`
	// Nil selects the bundler default. An empty string omits the key
	// (minimumSystemVersion set to null in the source Tauri config).
	MinimumSystemVersion *string `json:"minimumSystemVersion,omitempty"`
	// BaseInfoPlist is the automatic Info.plist when a project also
	// specifies a second file via bundle.macOS.infoPlist.
	BaseInfoPlist   string           `json:"baseInfoPlist,omitempty"`
	InfoPlist       *InfoPlistConfig `json:"infoPlist,omitempty"`
	Frameworks      []string         `json:"frameworks,omitempty"`
	SigningIdentity string           `json:"signingIdentity,omitempty"`
	Entitlements    string           `json:"entitlements,omitempty"`
	// Explicit false must survive a platform override of Tauri's true default.
	HardenedRuntime bool `json:"hardenedRuntime"`
}

// InfoPlistConfig represents custom Info.plist overrides specified either as a file path
// to an XML .plist file (Path) or as an inline JSON object map (Values).
type InfoPlistConfig struct {
	Path   string
	Values map[string]any
}

// UnmarshalJSON decodes bundle.macOS.infoPlist from either a string file path or a JSON object map.
func (p *InfoPlistConfig) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		p.Path = ""
		p.Values = nil
		return nil
	}
	switch trimmed[0] {
	case '"':
		var path string
		if err := json.Unmarshal(trimmed, &path); err != nil {
			return fmt.Errorf("bundle.macOS.infoPlist path: %w", err)
		}
		p.Path = strings.TrimSpace(path)
		p.Values = nil
		return nil
	case '{':
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		var vals map[string]any
		if err := dec.Decode(&vals); err != nil {
			return fmt.Errorf("bundle.macOS.infoPlist object: %w", err)
		}
		p.Path = ""
		p.Values = vals
		return nil
	default:
		return errors.New("bundle.macOS.infoPlist must be a plist file path string or JSON object map")
	}
}

// MarshalJSON encodes InfoPlistConfig as either a path string or JSON object map.
func (p InfoPlistConfig) MarshalJSON() ([]byte, error) {
	if p.Path != "" {
		return json.Marshal(p.Path)
	}
	if len(p.Values) > 0 {
		return json.Marshal(p.Values)
	}
	return []byte("null"), nil
}

// TauriFeatures describes the Tauri dependency selected by Cargo. A nil
// feature set keeps the defaults of projects created directly with Gouri.
// The tray feature also controls packaging and is stored in CargoTrayIcon.
type TauriFeatures struct {
	JSONPreserveOrder      bool `json:"jsonPreserveOrder,omitempty"`
	JSONConfigOrder        bool `json:"jsonConfigOrder,omitempty"`
	JSONFloatRoundtrip     bool `json:"jsonFloatRoundtrip,omitempty"`
	JSONArbitraryPrecision bool `json:"jsonArbitraryPrecision,omitempty"`
	Unstable               bool `json:"unstable,omitempty"`
	Devtools               bool `json:"devtools,omitempty"`
	ImagePNG               bool `json:"imagePng,omitempty"`
	ImageICO               bool `json:"imageIco,omitempty"`
	WebviewDataURL         bool `json:"webviewDataUrl,omitempty"`
	URLPattern             bool `json:"urlPattern,omitempty"`
	MacOSProxy             bool `json:"macOSProxy,omitempty"`
	ConfigJSON5            bool `json:"configJson5,omitempty"`
}

// TauriACL describes the permission manifests supplied to tauri-build.
// A nil ACL means the original build graph is unknown. A known build
// with no plugins still validates the core and application permissions.
type TauriACL struct {
	BuildVersion  string              `json:"buildVersion"`
	Plugins       []string            `json:"plugins,omitempty"`
	TargetPlugins map[string][]string `json:"targetPlugins,omitempty"`
}

// TauriTarget holds a complete selection when a Cargo dependency differs
// by architecture within one platform.
type TauriTarget struct {
	Features TauriFeatures `json:"features"`
	TrayIcon bool          `json:"trayIcon,omitempty"`
}

// TauriForArch uses the compiled app's GOARCH, or the requested packaging
// target when selecting libraries for an installer.
func (b *BuildConfig) TauriForArch(goarch string) (*TauriFeatures, bool) {
	if target, ok := b.TauriTargets[goarch]; ok {
		return &target.Features, target.TrayIcon
	}
	return b.TauriFeatures, b.CargoTrayIcon
}

// BuildConfig configures development server and static frontend asset paths, and the
// frontend hook commands `gouri dev` and `gouri build` run (Tauri v2 build.* semantics).
//
// build.frontendDist accepts either a directory path (FrontendDist) or, like Tauri's
// FrontendDist::Files, a JSON array of individual files (FrontendDistFiles) that are
// served from the asset root by file name. Remote URLs are rejected by ParseConfig
// because Gouri always embeds production assets.
//
// For an imported project CargoPackageName is the original CARGO_PKG_NAME,
// and CargoBinaryName is the selected executable before mainBinaryName
// overrides it. Neither sets the display name. CargoTrayIcon records the
// dependency on the tray library, including programmatically created trays.
type BuildConfig struct {
	// Runner retains Tauri's executable or {cmd, cwd, args} form. RunnerBaseDir
	// is where the source CLI resolves its relative working directory.
	Runner            json.RawMessage    `json:"runner,omitempty"`
	RunnerDevFeatures []string           `json:"runnerDevFeatures,omitempty"`
	RunnerBaseDir     string             `json:"runnerBaseDir,omitempty"`
	Windows           WindowsBuildConfig `json:"windows,omitzero"`
	// Features records the source feature selection for migration and Go builds.
	Features []string `json:"features,omitempty"`
	// RemoveUnusedCommands limits command registration to commands named by
	// the selected capabilities, as in tauri-macros' generate_handler!.
	RemoveUnusedCommands bool `json:"removeUnusedCommands,omitempty"`
	// TauriCrateVersion is the source app's compatibility version for
	// getTauriVersion. It is independent of the app version and the bundler.
	TauriCrateVersion string `json:"tauriCrateVersion,omitempty"`
	// TauriPluginVersions records unambiguous direct Cargo dependencies
	// keyed by the plugin name without the tauri-plugin- prefix.
	TauriPluginVersions map[string]string `json:"tauriPluginVersions,omitempty"`
	// TauriDependencies records behavior-affecting Cargo.lock edges
	// as "parent-crate/dependency". They do not register plugins or permissions.
	TauriDependencies map[string]string `json:"tauriDependencies,omitempty"`
	// TauriConfigSource records original paths and optional fields for
	// Manager::config results. It has no effect on runtime policy.
	TauriConfigSource json.RawMessage `json:"tauriConfigSource,omitempty"`
	TauriACL          *TauriACL       `json:"tauriAcl,omitempty"`
	// TauriCLIVersion records the resolved JS CLI behind the original bundles.
	TauriCLIVersion        string                 `json:"tauriCliVersion,omitempty"`
	CargoPackageName       string                 `json:"cargoPackageName,omitempty"`
	CargoBinaryName        string                 `json:"cargoBinaryName,omitempty"`
	CargoTrayIcon          bool                   `json:"cargoTrayIcon,omitempty"`
	TauriFeatures          *TauriFeatures         `json:"tauriFeatures,omitempty"`
	TauriTargets           map[string]TauriTarget `json:"tauriTargets,omitempty"`
	CargoAuthors           []string               `json:"cargoAuthors,omitempty"`
	CargoDescription       string                 `json:"cargoDescription,omitempty"`
	DevURL                 string                 `json:"devUrl,omitempty"`
	FrontendDist           string                 `json:"-"`
	FrontendDistFiles      []string               `json:"-"`
	AdditionalWatchFolders []string               `json:"additionalWatchFolders,omitempty"`
	BeforeDevCommand       *HookCommand           `json:"beforeDevCommand,omitempty"`
	BeforeBuildCommand     *HookCommand           `json:"beforeBuildCommand,omitempty"`
	BeforeBundleCommand    *HookCommand           `json:"beforeBundleCommand,omitempty"`
}

// WindowsBuildConfig retains the MSVC runtime preference exposed by Tauri.
// A Go build without cgo links no MSVC runtime. Installer DLL selection is
// a separate option under bundle.windows.bundleVCRuntime.
type WindowsBuildConfig struct {
	StaticVCRuntime *bool `json:"staticVCRuntime,omitempty"`
}

// buildConfigJSON is the wire shape of BuildConfig; frontendDist is decoded separately
// because it may be a string or an array of file paths.
type buildConfigJSON struct {
	Runner                 json.RawMessage        `json:"runner,omitempty"`
	RunnerDevFeatures      []string               `json:"runnerDevFeatures,omitempty"`
	RunnerBaseDir          string                 `json:"runnerBaseDir,omitempty"`
	Windows                WindowsBuildConfig     `json:"windows,omitzero"`
	Features               []string               `json:"features,omitempty"`
	RemoveUnusedCommands   bool                   `json:"removeUnusedCommands,omitempty"`
	TauriCrateVersion      string                 `json:"tauriCrateVersion,omitempty"`
	TauriPluginVersions    map[string]string      `json:"tauriPluginVersions,omitempty"`
	TauriDependencies      map[string]string      `json:"tauriDependencies,omitempty"`
	TauriConfigSource      json.RawMessage        `json:"tauriConfigSource,omitempty"`
	TauriACL               *TauriACL              `json:"tauriAcl,omitempty"`
	TauriCLIVersion        string                 `json:"tauriCliVersion,omitempty"`
	CargoPackageName       string                 `json:"cargoPackageName,omitempty"`
	CargoBinaryName        string                 `json:"cargoBinaryName,omitempty"`
	CargoTrayIcon          bool                   `json:"cargoTrayIcon,omitempty"`
	TauriFeatures          *TauriFeatures         `json:"tauriFeatures,omitempty"`
	TauriTargets           map[string]TauriTarget `json:"tauriTargets,omitempty"`
	CargoAuthors           []string               `json:"cargoAuthors,omitempty"`
	CargoDescription       string                 `json:"cargoDescription,omitempty"`
	DevURL                 string                 `json:"devUrl,omitempty"`
	FrontendDist           json.RawMessage        `json:"frontendDist,omitempty"`
	AdditionalWatchFolders []string               `json:"additionalWatchFolders,omitempty"`
	BeforeDevCommand       *HookCommand           `json:"beforeDevCommand,omitempty"`
	BeforeBuildCommand     *HookCommand           `json:"beforeBuildCommand,omitempty"`
	BeforeBundleCommand    *HookCommand           `json:"beforeBundleCommand,omitempty"`
}

// UnmarshalJSON decodes build.frontendDist from either a directory string or a file list.
func (b *BuildConfig) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var raw buildConfigJSON
	if err := dec.Decode(&raw); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	*b = BuildConfig{
		Windows:                raw.Windows,
		Runner:                 raw.Runner,
		RunnerDevFeatures:      raw.RunnerDevFeatures,
		RunnerBaseDir:          raw.RunnerBaseDir,
		Features:               raw.Features,
		RemoveUnusedCommands:   raw.RemoveUnusedCommands,
		TauriCrateVersion:      raw.TauriCrateVersion,
		TauriPluginVersions:    raw.TauriPluginVersions,
		TauriDependencies:      raw.TauriDependencies,
		TauriConfigSource:      raw.TauriConfigSource,
		TauriACL:               raw.TauriACL,
		TauriCLIVersion:        raw.TauriCLIVersion,
		CargoPackageName:       raw.CargoPackageName,
		CargoBinaryName:        raw.CargoBinaryName,
		CargoTrayIcon:          raw.CargoTrayIcon,
		TauriFeatures:          raw.TauriFeatures,
		TauriTargets:           raw.TauriTargets,
		CargoAuthors:           raw.CargoAuthors,
		CargoDescription:       raw.CargoDescription,
		DevURL:                 raw.DevURL,
		AdditionalWatchFolders: raw.AdditionalWatchFolders,
		BeforeDevCommand:       raw.BeforeDevCommand,
		BeforeBuildCommand:     raw.BeforeBuildCommand,
		BeforeBundleCommand:    raw.BeforeBundleCommand,
	}
	trimmed := bytes.TrimSpace(raw.FrontendDist)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	switch trimmed[0] {
	case '"':
		if err := json.Unmarshal(trimmed, &b.FrontendDist); err != nil {
			return fmt.Errorf("build.frontendDist: %w", err)
		}
	case '[':
		if err := json.Unmarshal(trimmed, &b.FrontendDistFiles); err != nil {
			return fmt.Errorf("build.frontendDist file list: %w", err)
		}
		if len(b.FrontendDistFiles) == 0 {
			return errors.New("build.frontendDist file list must not be empty")
		}
	default:
		return errors.New("build.frontendDist must be a directory path string or an array of file paths")
	}
	return nil
}

// MarshalJSON encodes frontendDist as a file list when FrontendDistFiles is set, else as a string.
func (b BuildConfig) MarshalJSON() ([]byte, error) {
	out := buildConfigJSON{
		Windows:                b.Windows,
		Runner:                 b.Runner,
		RunnerDevFeatures:      b.RunnerDevFeatures,
		RunnerBaseDir:          b.RunnerBaseDir,
		Features:               b.Features,
		RemoveUnusedCommands:   b.RemoveUnusedCommands,
		TauriCrateVersion:      b.TauriCrateVersion,
		TauriPluginVersions:    b.TauriPluginVersions,
		TauriDependencies:      b.TauriDependencies,
		TauriConfigSource:      b.TauriConfigSource,
		TauriACL:               b.TauriACL,
		TauriCLIVersion:        b.TauriCLIVersion,
		CargoPackageName:       b.CargoPackageName,
		CargoBinaryName:        b.CargoBinaryName,
		CargoTrayIcon:          b.CargoTrayIcon,
		TauriFeatures:          b.TauriFeatures,
		TauriTargets:           b.TauriTargets,
		CargoAuthors:           b.CargoAuthors,
		CargoDescription:       b.CargoDescription,
		DevURL:                 b.DevURL,
		AdditionalWatchFolders: b.AdditionalWatchFolders,
		BeforeDevCommand:       b.BeforeDevCommand,
		BeforeBuildCommand:     b.BeforeBuildCommand,
		BeforeBundleCommand:    b.BeforeBundleCommand,
	}
	var err error
	switch {
	case len(b.FrontendDistFiles) > 0:
		out.FrontendDist, err = json.Marshal(b.FrontendDistFiles)
	case b.FrontendDist != "":
		out.FrontendDist, err = json.Marshal(b.FrontendDist)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// HookCommand is a Tauri v2 development, build or packaging hook: either a plain shell
// script string or an object {"script", "cwd", "wait"}. Scripts run through `sh -c`
// (`cmd /S /C` on Windows). Cwd is relative to the directory holding gouri.conf.json
// and defaults to it. Wait only affects beforeDevCommand: when false (the default) the
// command keeps running in the background for the whole dev session.
type HookCommand struct {
	Script string `json:"script"`
	Cwd    string `json:"cwd,omitempty"`
	Wait   bool   `json:"wait,omitempty"`
}

type hookCommandObject HookCommand

// UnmarshalJSON decodes a hook command from a string or an options object.
func (h *HookCommand) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var script string
		if err := json.Unmarshal(trimmed, &script); err != nil {
			return err
		}
		*h = HookCommand{Script: script}
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	var obj hookCommandObject
	if err := dec.Decode(&obj); err != nil {
		return fmt.Errorf("hook command must be a script string or {\"script\", \"cwd\", \"wait\"}: %w", err)
	}
	*h = HookCommand(obj)
	return nil
}

// MarshalJSON encodes a hook command as a plain string when it carries no options.
func (h HookCommand) MarshalJSON() ([]byte, error) {
	if h.Cwd == "" && !h.Wait {
		return json.Marshal(h.Script)
	}
	return json.Marshal(hookCommandObject(h))
}

// IsEmpty reports whether the hook has no script to run (Tauri treats "" as no command).
func (h *HookCommand) IsEmpty() bool {
	return h == nil || strings.TrimSpace(h.Script) == ""
}

// TrayIconConfig describes the tray created before plugin initialization.
// IconData holds the PNG or ICO bytes so a packaged app needs no source tree.
type TrayIconConfig struct {
	ID                   *string `json:"id,omitempty"`
	IconPath             string  `json:"iconPath"`
	IconData             []byte  `json:"iconData,omitempty"`
	IconAsTemplate       bool    `json:"iconAsTemplate,omitempty"`
	IconIsTemplate       bool    `json:"iconIsTemplate,omitempty"`
	AutosaveName         *string `json:"autosaveName,omitempty"`
	ShowMenuOnRightClick *bool   `json:"showMenuOnRightClick,omitempty"`
	MenuOnLeftClick      *bool   `json:"menuOnLeftClick,omitempty"`
	ShowMenuOnLeftClick  *bool   `json:"showMenuOnLeftClick,omitempty"`
	Title                *string `json:"title,omitempty"`
	Tooltip              *string `json:"tooltip,omitempty"`
}

// AppConfig holds window declarations and security settings.
type AppConfig struct {
	// AndroidTauriProtocolHostname preserves the Android-only Tauri setting
	// in a shared project. It has no effect on desktop page origins.
	AndroidTauriProtocolHostname *string `json:"androidTauriProtocolHostname,omitempty"`
	// AppDirectoriesOverride is Tauri's shared root string or an object with
	// per-directory paths. Resolve variables on the machine running the app.
	AppDirectoriesOverride json.RawMessage `json:"appDirectoriesOverride,omitempty"`
	// WindowIconData embeds the PNG selected by Tauri codegen on Unix.
	// Windows reads the application icon from its executable resource.
	WindowIconData []byte `json:"windowIconData,omitempty"`
	// DevDockIconData carries the separate icon chosen by gouri dev on macOS.
	DevDockIconData []byte          `json:"devDockIconData,omitempty"`
	EnableGTKAppID  bool            `json:"enableGTKAppId,omitempty"`
	TrayIcon        *TrayIconConfig `json:"trayIcon,omitempty"`
	// TauriWindowDefaults preserves empty window lists and explicit blank titles
	// from migrated v2 projects. Title bar styles only affect macOS there.
	TauriWindowDefaults bool            `json:"tauriWindowDefaults,omitempty"`
	Windows             []WindowOptions `json:"windows"`
	Security            SecurityConfig  `json:"security"`
	// WithGlobalTauri mirrors Tauri's app.withGlobalTauri: every window's main
	// frame gets window.__TAURI__ (the @tauri-apps/api modules and the
	// plugins' APIs) at document start.
	WithGlobalTauri bool `json:"withGlobalTauri,omitempty"`
	// MacOSPrivateApi mirrors Tauri's app.macOSPrivateApi, opting into macOS
	// private AppKit/WebKit runtime hooks (such as webview background suppression
	// and display refresh-rate preferences) when available.
	MacOSPrivateApi bool `json:"macOSPrivateApi,omitempty"`
	// UseTauriOrigin opts into Tauri's page origin on each OS (tauri://localhost
	// on macOS, iOS and Linux; http://tauri.localhost or https://tauri.localhost
	// with useHttpsScheme on Windows and Android). Default false keeps existing
	// Gouri applications on gouri://localhost.
	UseTauriOrigin bool `json:"useTauriOrigin,omitempty"`
}

// IsolationPage holds the processed iframe and its CSP hashes for the desktop
// runtime. The CLI embeds it after the frontend build hook has run.
type IsolationPage struct {
	HTML    []byte   `json:"html"`
	Scripts []string `json:"scripts"`
	Styles  []string `json:"styles"`
}

// SecurityConfig defines webview content security settings.
type SecurityConfig struct {
	// Pattern selects Tauri's brownfield or isolation IPC pattern.
	Pattern   json.RawMessage `json:"pattern,omitempty"`
	Isolation *IsolationPage  `json:"isolationPage,omitempty"`
	// FreezePrototype freezes Object.prototype during webview initialization.
	FreezePrototype bool `json:"freezePrototype,omitempty"`
	// Headers contains the Tauri response headers for the application protocol.
	// A value can be a string, an array of strings or a string map.
	Headers json.RawMessage `json:"headers,omitempty"`
	CSP     string          `json:"csp,omitempty"`
	DevCSP  string          `json:"devCsp,omitempty"`
	// DangerousDisableAssetCSPModification is Tauri's app.security.dangerousDisableAssetCspModification. With false, or
	// with the names of the directives that stay as they are, the scripts and styles of the application's own pages are
	// named in its policy, as in Tauri: script-src gets a hash of each script, and style-src a nonce for each <style>. A
	// browser then ignores 'unsafe-inline' in that directive. Without the setting, or with true, the pages and the policy
	// stay as they are written. It needs app.useTauriOrigin.
	DangerousDisableAssetCSPModification *DisabledCSPModification `json:"dangerousDisableAssetCspModification,omitempty"`
	// AssetProtocol mirrors Tauri's app.security.assetProtocol: the asset://
	// protocol (convertFileSrc) is disabled unless Enable is true, and then
	// only serves files allowed by Scope.
	AssetProtocol *AssetProtocolConfig `json:"assetProtocol,omitempty"`
	// Capabilities mirrors Tauri's app.security.capabilities: each entry is
	// the identifier of a capability file or a complete capability object. When
	// the list is empty every file in capabilities/ is active, otherwise only
	// the listed ones. ipc.LoadCapabilities applies it.
	Capabilities []json.RawMessage `json:"capabilities,omitempty"`
	// DeclaredCommands lists the application's own commands when the project
	// declares them, like AppManifest::commands in a Tauri build script. The
	// commands then need a permission (allow-<command>) too.
	DeclaredCommands []string `json:"declaredCommands,omitempty"`
	// AppPermissions contains the application's own Tauri permission files
	// as JSON. IPC resolves them alongside autogenerated command permissions.
	AppPermissions []json.RawMessage `json:"appPermissions,omitempty"`
	// InlinedPlugins holds permission manifests from tauri-build Attributes
	// and project-local Cargo plugins, keyed by plugin name.
	InlinedPlugins map[string]json.RawMessage `json:"inlinedPlugins,omitempty"`
}

// DisabledCSPModification is a boolean, or a list of directives, in the configuration.
type DisabledCSPModification struct {
	All bool
	// Directives has script-src, style-src or both. All is false then.
	Directives []string
}

// MarshalJSON writes the list, or the boolean if there is none.
func (d DisabledCSPModification) MarshalJSON() ([]byte, error) {
	if d.Directives != nil {
		return json.Marshal(d.Directives)
	}
	return json.Marshal(d.All)
}

// UnmarshalJSON accepts a boolean and a list.
func (d *DisabledCSPModification) UnmarshalJSON(data []byte) error {
	*d = DisabledCSPModification{}
	if json.Unmarshal(data, &d.All) == nil {
		return nil
	}
	if err := json.Unmarshal(data, &d.Directives); err != nil {
		return fmt.Errorf("dangerousDisableAssetCspModification is neither a boolean nor a list of directives: %w", err)
	}
	return nil
}

// AssetProtocolConfig configures the asset:// protocol used by convertFileSrc.
type AssetProtocolConfig struct {
	Enable bool          `json:"enable"`
	Scope  FsScopeConfig `json:"scope"`
}

// FsScopeConfig is Tauri's FsScope: either a list of allowed path globs or an
// object with allow/deny lists and requireLiteralLeadingDot. Paths may start
// with base-directory variables such as $APPDATA or $HOME.
type FsScopeConfig struct {
	Allow                    []string `json:"allow,omitempty"`
	Deny                     []string `json:"deny,omitempty"`
	RequireLiteralLeadingDot *bool    `json:"requireLiteralLeadingDot,omitempty"`
}

// UnmarshalJSON accepts both FsScope shapes (array of paths or object).
func (s *FsScopeConfig) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*s = FsScopeConfig{}
		return nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var allow []string
		if err := json.Unmarshal(data, &allow); err != nil {
			return fmt.Errorf("fs scope array: %w", err)
		}
		*s = FsScopeConfig{Allow: allow}
		return nil
	}
	var obj struct {
		Allow                     []string `json:"allow"`
		Deny                      []string `json:"deny"`
		RequireLiteralLeadingDot  *bool    `json:"requireLiteralLeadingDot"`
		RequireLiteralLeadingDot2 *bool    `json:"require-literal-leading-dot"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("fs scope object: %w", err)
	}
	lead := obj.RequireLiteralLeadingDot
	if lead == nil {
		lead = obj.RequireLiteralLeadingDot2
	}
	*s = FsScopeConfig{Allow: obj.Allow, Deny: obj.Deny, RequireLiteralLeadingDot: lead}
	return nil
}

// Position represents 2D coordinates (e.g. for trafficLightPosition).
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// WindowOptions configures a native application window at creation.
//
// Units follow Tauri: Width, Height, MinWidth and MinHeight are logical pixels
// (tauri.conf.json app.windows[]), scaled by the window's DPI when it is
// created. Every runtime geometry setter and getter after creation (SetSize,
// SetPosition, SetMinSize, InnerSize, OuterSize, InnerPosition, OuterPosition)
// and the resize/move event payloads are physical pixels with a top-left origin.
type WindowOptions struct {
	WindowBehavior
	// WindowEffects is the Tauri effect list and its platform-specific options.
	WindowEffects *json.RawMessage `json:"windowEffects,omitempty"`
	// Create controls automatic creation only. Nil defaults to true.
	Create *bool  `json:"create,omitempty"`
	Label  string `json:"label"`
	Title  string `json:"title"`
	Width  int    `json:"width"`  // logical inner width
	Height int    `json:"height"` // logical inner height
	// MinWidth/MinHeight are the logical minimum inner size.
	MinWidth  int `json:"minWidth,omitempty"`
	MinHeight int `json:"minHeight,omitempty"`
	// ExactSize keeps fractional logical pixels and explicit zeroes from a
	// config file. SetLogicalSize also populates the integer fields above.
	ExactSize     WindowDimensions `json:"-"`
	Resizable     bool             `json:"resizable"`
	Visible       *bool            `json:"visible,omitempty"`
	TitleBarStyle string           `json:"titleBarStyle,omitempty"`
	HiddenTitle   bool             `json:"hiddenTitle,omitempty"`
	Transparent   bool             `json:"transparent,omitempty"`
	// BackgroundColor sets an optional hex RGBA window/webview backdrop color
	// (e.g. "#111111" or "#111111ff"). When combined with Transparent=true on macOS,
	// the window stays non-opaque with a transparent webview while painting this
	// solid backdrop behind hosted native child views.
	BackgroundColor  string `json:"backgroundColor,omitempty"`
	Fullscreen       bool   `json:"fullscreen,omitempty"`
	AcceptFirstMouse bool   `json:"acceptFirstMouse,omitempty"`
	// BackgroundThrottling mirrors Tauri's backgroundThrottling policy:
	// "disabled", "suspend", or "throttle".
	BackgroundThrottling string    `json:"backgroundThrottling,omitempty"`
	Decorations          *bool     `json:"decorations,omitempty"`
	AlwaysOnTop          bool      `json:"alwaysOnTop,omitempty"`
	SkipTaskbar          bool      `json:"skipTaskbar,omitempty"`
	Shadow               *bool     `json:"shadow,omitempty"`
	Maximizable          *bool     `json:"maximizable,omitempty"`
	Minimizable          *bool     `json:"minimizable,omitempty"`
	Center               bool      `json:"center,omitempty"`
	Theme                string    `json:"theme,omitempty"`
	TrafficLightPosition *Position `json:"trafficLightPosition,omitempty"`
	Vibrancy             string    `json:"vibrancy,omitempty"`
	URL                  string    `json:"url,omitempty"`
	UserAgent            string    `json:"userAgent,omitempty"`
	// EmptyUserAgent preserves an explicit empty string through overlays.
	// A missing userAgent inherits the application's user agent.
	EmptyUserAgent bool `json:"-"`
	DisableIPC     bool `json:"disableIpc,omitempty"`
	// DragDropEnabled mirrors Tauri's dragDropEnabled (default true): the runtime
	// handles OS file drops and emits tauri://drag-* events. On Windows this
	// disables HTML5 drag and drop inside the page; set it to false to use that.
	DragDropEnabled *bool `json:"dragDropEnabled,omitempty"`
	// UseHTTPSScheme mirrors Tauri's per-window useHttpsScheme (default false).
	// On Windows and Android with app.useTauriOrigin enabled, true serves the
	// window from https://tauri.localhost instead of http://tauri.localhost.
	UseHTTPSScheme bool `json:"useHttpsScheme,omitempty"`
}

// CreatesOnStartup reports whether the app instantiates this declaration
// during setup. A hidden window still has a live label.
func (w WindowOptions) CreatesOnStartup() bool {
	return w.Create == nil || *w.Create
}

// IsVisible reports whether the window should be shown immediately upon creation.
// A nil Visible pointer defaults to true for backwards compatibility.
func (w WindowOptions) IsVisible() bool {
	if w.Visible == nil {
		return true
	}
	return *w.Visible
}

// HasDecorations reports whether native window decorations/titlebar are enabled (nil defaults true).
func (w WindowOptions) HasDecorations() bool {
	if w.Decorations == nil {
		return true
	}
	return *w.Decorations
}

// HasShadow reports whether the native window drop shadow is enabled (nil defaults true).
func (w WindowOptions) HasShadow() bool {
	if w.Shadow == nil {
		return true
	}
	return *w.Shadow
}

// IsMaximizable reports whether the window zoom/maximize control is enabled (nil defaults true).
func (w WindowOptions) IsMaximizable() bool {
	if w.Maximizable == nil {
		return true
	}
	return *w.Maximizable
}

// IsDragDropEnabled reports whether native file drag-and-drop handling is enabled
// (nil defaults true, as in Tauri).
func (w WindowOptions) IsDragDropEnabled() bool {
	if w.DragDropEnabled == nil {
		return true
	}
	return *w.DragDropEnabled
}

// IsMinimizable reports whether the window minimize control is enabled (nil defaults true).
func (w WindowOptions) IsMinimizable() bool {
	if w.Minimizable == nil {
		return true
	}
	return *w.Minimizable
}

// LoadConfig reads gouri.conf.json from disk and applies the platform overlay
// (gouri.<platform>.conf.json next to it) for the host OS. See LoadConfigForTarget.
func LoadConfig(path string) (Config, error) {
	return LoadConfigForTarget(path, runtime.GOOS)
}

// ParseConfig unmarshals JSON configuration data, applies defaults, and validates fields.
// Unknown keys are rejected with their JSON path instead of being silently ignored.
func ParseConfig(data []byte) (Config, error) {
	if err := checkUnknownConfigKeys(data); err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config JSON: %w", err)
	}

	cfg.ProductName = strings.TrimSpace(cfg.ProductName)
	if cfg.ProductName == "" {
		return Config{}, errors.New("config: productName is required")
	}
	cfg.MainBinaryName = strings.TrimSpace(cfg.MainBinaryName)

	cfg.Identifier = strings.TrimSpace(cfg.Identifier)
	if cfg.Identifier == "" {
		return Config{}, errors.New("config: identifier is required")
	}
	if err := ValidateIdentifier(cfg.Identifier); err != nil {
		return Config{}, err
	}

	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = DefaultVersion
	}

	if err := validateFrontendDist(&cfg.Build); err != nil {
		return Config{}, err
	}
	if cfg.Build.BeforeBundleCommand != nil && cfg.Build.BeforeBundleCommand.Wait {
		return Config{}, errors.New("config: build.beforeBundleCommand does not accept \"wait\" (it always runs to completion)")
	}
	if cfg.Build.BeforeBuildCommand != nil && cfg.Build.BeforeBuildCommand.Wait {
		return Config{}, errors.New("config: build.beforeBuildCommand does not accept \"wait\" (it always runs to completion); remove the key")
	}
	if strings.TrimSpace(cfg.Build.FrontendDist) == "" && len(cfg.Build.FrontendDistFiles) == 0 {
		cfg.Build.FrontendDist = DefaultFrontendDist
	}

	if len(cfg.App.Windows) == 0 && !cfg.App.TauriWindowDefaults {
		cfg.App.Windows = []WindowOptions{
			{
				Label:     DefaultWindowLabel,
				Title:     cfg.ProductName,
				Width:     DefaultWindowWidth,
				Height:    DefaultWindowHeight,
				Resizable: true,
			},
		}
	}

	if !cfg.App.TauriWindowDefaults {
		// Tauri resource paths can contain leading or trailing spaces.
		resources := cfg.Bundle.Resources[:0]
		for _, r := range cfg.Bundle.Resources {
			r.Source, r.Dest = strings.TrimSpace(r.Source), strings.TrimSpace(r.Dest)
			if r.Source != "" {
				resources = append(resources, r)
			}
		}
		cfg.Bundle.Resources = resources
	}
	seenLabels := make(map[string]struct{}, len(cfg.App.Windows))
	for i := range cfg.App.Windows {
		w := &cfg.App.Windows[i]
		if !cfg.App.TauriWindowDefaults {
			w.Label = strings.TrimSpace(w.Label)
			if w.Label == "" {
				if i == 0 {
					w.Label = DefaultWindowLabel
				} else {
					w.Label = fmt.Sprintf("window-%d", i)
				}
			}
		}
		if !cfg.App.TauriWindowDefaults || w.CreatesOnStartup() {
			if _, dup := seenLabels[w.Label]; dup {
				return Config{}, fmt.Errorf("config: duplicate window label %q", w.Label)
			}
			seenLabels[w.Label] = struct{}{}
		}

		if !cfg.App.TauriWindowDefaults && strings.TrimSpace(w.Title) == "" {
			w.Title = cfg.ProductName
		}

		if !cfg.App.TauriWindowDefaults {
			// Native Gouri sizes use zero for an unspecified dimension.
			w.ExactSize.dropZeroes()
		}
		size := w.LogicalSize()
		for _, field := range []struct {
			name  string
			value *float64
		}{
			{"width", size.Width}, {"height", size.Height},
			{"minWidth", size.MinWidth}, {"minHeight", size.MinHeight},
		} {
			// Tauri hands logical sizes to the platform unchanged.
			if !cfg.App.TauriWindowDefaults && field.value != nil && *field.value < 0 {
				return Config{}, fmt.Errorf("config: window %q %s must be non-negative, got %g", w.Label, field.name, *field.value)
			}
		}
		if size.Width == nil {
			w.Width = DefaultWindowWidth
		}
		if size.Height == nil {
			w.Height = DefaultWindowHeight
		}
		if bc := strings.TrimSpace(w.BackgroundColor); bc != "" {
			if _, _, _, _, ok := ParseHexColor(bc); !ok {
				return Config{}, fmt.Errorf("config: window %q backgroundColor %q must be #RGB, #RGBA, #RRGGBB, or #RRGGBBAA", w.Label, w.BackgroundColor)
			}
			w.BackgroundColor = bc
		}
		if bt := strings.ToLower(strings.TrimSpace(w.BackgroundThrottling)); bt != "" {
			switch bt {
			case "disabled", "suspend", "throttle":
				w.BackgroundThrottling = bt
			default:
				return Config{}, fmt.Errorf("config: window %q backgroundThrottling %q must be \"disabled\", \"suspend\", or \"throttle\"", w.Label, w.BackgroundThrottling)
			}
		}
	}

	return cfg, nil
}
