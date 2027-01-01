package migrate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

const (
	defaultSchemaURL     = "https://gouri.dev/schema/v1.json"
	defaultIdentifier    = "com.gouri.migrated"
	defaultProductPrefix = "GouriApp"
)

// Rust booleans with serde(default) accept an absent key but reject an
// explicit null. Go's json.Unmarshal into bool would silently accept both.
func decodeConfigBool(raw json.RawMessage, dst *bool, name string) error {
	if len(raw) == 0 {
		return nil
	}
	if bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, dst) != nil {
		return fmt.Errorf("%s: expected a boolean", name)
	}
	return nil
}

type tauriConfigRaw struct {
	MainBinaryName string `json:"mainBinaryName,omitempty"`
	ProductName    string `json:"productName"`
	Version        string `json:"version"`
	Identifier     string `json:"identifier"`
	Package        *struct {
		ProductName string `json:"productName"`
		Version     string `json:"version"`
	} `json:"package"`
	Build *struct {
		Runner                 json.RawMessage   `json:"runner"`
		Windows                json.RawMessage   `json:"windows"`
		Features               []string          `json:"features"`
		RemoveUnusedCommands   json.RawMessage   `json:"removeUnusedCommands"`
		DevURL                 string            `json:"devUrl"`
		DevPath                string            `json:"devPath"`
		FrontendDist           json.RawMessage   `json:"frontendDist"`
		DistDir                json.RawMessage   `json:"distDir"`
		AdditionalWatchFolders json.RawMessage   `json:"additionalWatchFolders"`
		BeforeDevCommand       *core.HookCommand `json:"beforeDevCommand"`
		BeforeBuildCommand     *core.HookCommand `json:"beforeBuildCommand"`
		BeforeBundleCommand    *core.HookCommand `json:"beforeBundleCommand"`
		// WithGlobalTauri is the Tauri v1 location of app.withGlobalTauri.
		WithGlobalTauri bool `json:"withGlobalTauri"`
	} `json:"build"`
	Bundle *struct {
		Active           *bool           `json:"active"`
		UseLocalToolsDir json.RawMessage `json:"useLocalToolsDir"`
		Category         string          `json:"category,omitempty"`
		FileAssociations json.RawMessage `json:"fileAssociations"`
		IOS              json.RawMessage `json:"iOS"`
		Android          json.RawMessage `json:"android"`
		Icon             []string        `json:"icon"`
		Resources        tauriResources  `json:"resources"`
		Frameworks       []string        `json:"frameworks"`
		ExternalBin      []string        `json:"externalBin"`
		// Tauri's Updater enum: a boolean or "v1Compatible"; the same JSON as core's type.
		CreateUpdaterArtifacts core.UpdaterArtifacts `json:"createUpdaterArtifacts"`
		MacOS                  *tauriMacOSBundleRaw  `json:"macOS"`
		// Tauri's BundleTarget: "all", one format, or a list; validated by core.
		Targets          core.BundleTargets      `json:"targets"`
		Publisher        string                  `json:"publisher"`
		Homepage         *string                 `json:"homepage"`
		Copyright        string                  `json:"copyright"`
		ShortDescription *string                 `json:"shortDescription"`
		LongDescription  *string                 `json:"longDescription"`
		License          *string                 `json:"license"`
		Linux            *core.LinuxBundleConfig `json:"linux"`
		LicenseFile      string                  `json:"licenseFile"`
		// The keys tauriConfigSpec lists are read; the spec reports the rest.
		Windows *struct {
			core.WindowsBundleConfig
			Mode              json.RawMessage `json:"webviewInstallMode"`
			TimestampProtocol json.RawMessage `json:"tsp"`
		} `json:"windows"`
	} `json:"bundle"`
	Plugins map[string]json.RawMessage `json:"plugins"`
	App     *struct {
		AppDirectoriesOverride       json.RawMessage      `json:"appDirectoriesOverride,omitempty"`
		EnableGTKAppID               bool                 `json:"enableGTKAppId,omitempty"`
		AndroidTauriProtocolHostname *string              `json:"androidTauriProtocolHostname,omitempty"`
		TrayIcon                     *core.TrayIconConfig `json:"trayIcon"`
		Windows                      json.RawMessage      `json:"windows"`
		WithGlobalTauri              bool                 `json:"withGlobalTauri"`
		MacOSPrivateApi              bool                 `json:"macOSPrivateApi"`
		Security                     *struct {
			FreezePrototype bool                      `json:"freezePrototype"`
			CSP             json.RawMessage           `json:"csp"`
			DevCSP          json.RawMessage           `json:"devCsp"`
			Pattern         json.RawMessage           `json:"pattern"`
			Headers         json.RawMessage           `json:"headers"`
			AssetProtocol   *core.AssetProtocolConfig `json:"assetProtocol"`
			// A boolean or a list. Tauri 1 has it too.
			DisabledCSP  *core.DisabledCSPModification `json:"dangerousDisableAssetCspModification"`
			Capabilities []json.RawMessage             `json:"capabilities"`
		} `json:"security"`
	} `json:"app"`
	Tauri *struct {
		Bundle *struct {
			Identifier string               `json:"identifier"`
			Icon       []string             `json:"icon"`
			Resources  core.BundleResources `json:"resources"`
			MacOS      *tauriMacOSBundleRaw `json:"macOS"`
		} `json:"bundle"`
		Updater  *tauriUpdaterRaw `json:"updater"`
		Windows  []tauriWindowRaw `json:"windows"`
		Security *struct {
			FreezePrototype bool                      `json:"freezePrototype"`
			CSP             json.RawMessage           `json:"csp"`
			AssetProtocol   *core.AssetProtocolConfig `json:"assetProtocol"`
			// A boolean or a list. Tauri 1 has it too.
			DisabledCSP *core.DisabledCSPModification `json:"dangerousDisableAssetCspModification"`
		} `json:"security"`
	} `json:"tauri"`
}

type tauriMacOSBundleRaw struct {
	DMG                  json.RawMessage       `json:"dmg"`
	Files                map[string]string     `json:"files"`
	ProviderShortName    *string               `json:"providerShortName"`
	Frameworks           []string              `json:"frameworks"`
	SigningIdentity      string                `json:"signingIdentity"`
	Entitlements         string                `json:"entitlements"`
	HardenedRuntime      *bool                 `json:"hardenedRuntime"`
	InfoPlist            *core.InfoPlistConfig `json:"infoPlist"`
	MinimumSystemVersion json.RawMessage       `json:"minimumSystemVersion"`
	BundleName           *string               `json:"bundleName"`
	BundleVersion        *string               `json:"bundleVersion"`
	ExceptionDomain      *string               `json:"exceptionDomain"`
}

type tauriUpdaterRaw struct {
	PubKey               string                     `json:"pubkey"`
	Endpoints            []string                   `json:"endpoints"`
	RequireSignedVersion bool                       `json:"requireSignedVersion"`
	AllowDowngrades      bool                       `json:"allowDowngrades"`
	Windows              *core.UpdaterWindowsConfig `json:"windows"`

	DangerousInsecureTransportProtocol bool `json:"dangerousInsecureTransportProtocol"`
	DangerousAcceptInvalidCerts        bool `json:"dangerousAcceptInvalidCerts"`
	DangerousAcceptInvalidHostnames    bool `json:"dangerousAcceptInvalidHostnames"`
}

// Validate the raw values before encoding/json can coalesce null, false and
// an absent key. Only check known Tauri settings here. The migration report
// handles unknown names and the v1 window structure has its own defaults.
func decodeTauriV2Windows(data []byte, schema tauriutils.WindowSchema) ([]tauriWindowRaw, error) {
	var objects []map[string]json.RawMessage
	if err := json.Unmarshal(data, &objects); err != nil {
		return nil, err
	}
	if objects == nil {
		return nil, fmt.Errorf("app.windows: expected array")
	}
	result := make([]tauriWindowRaw, len(objects))
	for i, obj := range objects {
		if obj == nil {
			return nil, fmt.Errorf("app.windows[%d]: expected window object", i)
		}
		// Ignore unknown keys here so the migration report can name them.
		// Gouri's two native extensions are handled by tauriWindowRaw.
		known := make(map[string]json.RawMessage, len(obj))
		for k, v := range obj {
			if tauriWindowSpec.Children[k] != nil && k != "disableIpc" && k != "vibrancy" {
				known[k] = v
			}
		}
		raw, err := json.Marshal(known)
		if err != nil {
			return nil, err
		}
		decoded, err := schema.DecodeWindowConfig(raw)
		if err != nil {
			return nil, fmt.Errorf("app.windows[%d]: %w", i, err)
		}
		// Tauri accepts RGB and RGBA tuples, objects and hex strings.
		// Gouri's native window option accepts hex strings.
		if c := decoded.BackgroundColor; c != nil {
			obj["backgroundColor"] = json.RawMessage(fmt.Sprintf(`"#%02x%02x%02x%02x"`, c.R, c.G, c.B, c.A))
		}
		// A legacy hex string may be invalid for the current config reader.
		// Persist its decoded bytes, leaving all other effect settings intact.
		if e := decoded.WindowEffects; schema.Color == tauriutils.RadixColor && e != nil && e.Color != nil {
			var effects map[string]json.RawMessage
			if err := json.Unmarshal(obj["windowEffects"], &effects); err != nil {
				return nil, err
			}
			c := e.Color
			effects["color"] = json.RawMessage(fmt.Sprintf("[%d,%d,%d,%d]", c.R, c.G, c.B, c.A))
			obj["windowEffects"], err = json.Marshal(effects)
			if err != nil {
				return nil, err
			}
		}
		raw, err = json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &result[i]); err != nil {
			return nil, fmt.Errorf("app.windows[%d]: %w", i, err)
		}
		// Defaults apply only to omitted fields. In particular, "" is
		// distinct from both the default label and the default app path.
		result[i].Label = decoded.Label
		result[i].URL = decoded.URL.Value
		if decoded.Theme != nil {
			result[i].Theme = decoded.Theme.String()
		}
		if _, ok := obj["titleBarStyle"]; ok {
			result[i].TitleBarStyle = decoded.TitleBarStyle.String()
		}
	}
	return result, nil
}

type tauriWindowRaw struct {
	core.WindowBehavior
	WindowEffects *json.RawMessage `json:"windowEffects,omitempty"`

	Create *bool   `json:"create"`
	Label  string  `json:"label"`
	Title  *string `json:"title"`
	core.WindowDimensions
	Resizable            *bool          `json:"resizable"`
	Visible              *bool          `json:"visible"`
	TitleBarStyle        string         `json:"titleBarStyle"`
	HiddenTitle          *bool          `json:"hiddenTitle"`
	Transparent          *bool          `json:"transparent"`
	Decorations          *bool          `json:"decorations"`
	AlwaysOnTop          *bool          `json:"alwaysOnTop"`
	SkipTaskbar          *bool          `json:"skipTaskbar"`
	Shadow               *bool          `json:"shadow"`
	Maximizable          *bool          `json:"maximizable"`
	Minimizable          *bool          `json:"minimizable"`
	Center               *bool          `json:"center"`
	Theme                string         `json:"theme"`
	TrafficLightPosition *core.Position `json:"trafficLightPosition"`
	Vibrancy             string         `json:"vibrancy"`
	UserAgent            *string        `json:"userAgent"`
	DisableIPC           *bool          `json:"disableIpc"`
	URL                  string         `json:"url"`
	DragDropEnabled      *bool          `json:"dragDropEnabled"`
	UseHTTPSScheme       *bool          `json:"useHttpsScheme"`
	BackgroundColor      string         `json:"backgroundColor"`
	Fullscreen           *bool          `json:"fullscreen"`
	AcceptFirstMouse     *bool          `json:"acceptFirstMouse"`
	BackgroundThrottling string         `json:"backgroundThrottling"`
}

// TranslateConfig reads the Tauri config in srcTauriDir (supporting Tauri v2 and v1 fallback
// fields) and converts it into a validated core.Config plus non-fatal warnings.
func TranslateConfig(srcTauriDir string) (core.Config, []string, error) {
	cfg, _, warnings, err := TranslateConfigWithJSON(srcTauriDir)
	return cfg, warnings, err
}

// TranslateConfigWithJSON reads the Tauri config in srcTauriDir and returns both the
// validated core.Config and formatted gouri.conf.json bytes. Relative paths are kept
// relative to srcTauriDir; use TranslateProjectConfig to rebase them onto an output dir.
func TranslateConfigWithJSON(srcTauriDir string) (core.Config, []byte, []string, error) {
	res, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: srcTauriDir})
	if err != nil {
		return core.Config{}, nil, res.Warnings, err
	}
	return res.Config, res.ConfigJSON, res.Warnings, nil
}

// ProjectConfigOptions configures TranslateProjectConfig.
type ProjectConfigOptions struct {
	// SrcTauriDir is the directory holding tauri.conf.json (or tauri.conf.json5 / Tauri.toml).
	SrcTauriDir string
	// OutputDir is where gouri.conf.json will be written. When set, every relative path
	// in the Tauri config (resolved by Tauri against SrcTauriDir) is rebased onto it.
	OutputDir string
	// FrontendDir is the Tauri frontend directory (where package.json lives), the default
	// working directory of build hook.
	FrontendDir string
	// ProjectRoot bounds relative rebasing: paths stay relative only while both OutputDir
	// and the referenced file live under it; otherwise they are written as absolute paths.
	// Defaults to the parent of SrcTauriDir.
	ProjectRoot string
}

// ProjectConfigResult is the translated configuration of a Tauri project.
type ProjectConfigResult struct {
	Config     core.Config
	ConfigJSON []byte
	// PlatformOverlays maps gouri.<platform>.conf.json file names to RFC 7396 merge
	// patches translated from tauri.<platform>.conf.json overlays.
	PlatformOverlays map[string][]byte
	Warnings         []string
}

// TranslateProjectConfig translates the base Tauri config plus any tauri.<platform>.conf.json
// overlays (merged with RFC 7396 like Tauri does) into gouri.conf.json and per-platform
// gouri.<platform>.conf.json overlays.
func TranslateProjectConfig(opts ProjectConfigOptions) (ProjectConfigResult, error) {
	root := opts.ProjectRoot
	if root == "" {
		root = filepath.Dir(opts.SrcTauriDir)
	}
	return translateProjectConfig(opts, loadCargoMember(root, opts.SrcTauriDir), nil)
}

func translateProjectConfig(opts ProjectConfigOptions, member cargoMember, cli *targetOverride) (ProjectConfigResult, error) {
	var res ProjectConfigResult
	confPath, err := findTauriConfigFile(opts.SrcTauriDir)
	if err != nil {
		return res, err
	}
	base, err := readTauriConfigFile(confPath)
	if err != nil {
		return res, err
	}
	baseValue, err := normalizeTauriConfigKeys(filepath.Base(confPath), base.Value)
	if err != nil {
		return res, err
	}
	tctx := translateContext{
		fallbackName: filepath.Base(filepath.Dir(opts.SrcTauriDir)),
		srcTauriDir:  opts.SrcTauriDir,
		outDir:       opts.OutputDir,
		frontendDir:  opts.FrontendDir,
		projectRoot:  opts.ProjectRoot,
		fileName:     filepath.Base(confPath),
		baseConfig:   &base,
	}
	manifest, declaredWarnings, err := scanCargoAppManifest(opts.SrcTauriDir, member)
	if err != nil {
		return res, err
	}
	tctx.manifest = manifest
	if tctx.projectRoot == "" {
		tctx.projectRoot = filepath.Dir(opts.SrcTauriDir)
	}
	tctx.tauriCLI = tctx.cliVersion()
	tctx.cargo = member
	baseJSON, err := json.Marshal(baseValue)
	if err != nil {
		return res, err
	}
	cfg, confBytes, warnings, err := translateConfig(baseJSON, baseValue, tctx)
	warnings = append(warnings, declaredWarnings...)
	res.Warnings = warnings
	if err != nil {
		return res, err
	}
	res.Config, res.ConfigJSON = cfg, confBytes

	baseOut, err := decodeGenericObject(confBytes)
	if err != nil {
		return res, err
	}
	for _, platform := range tauriPlatforms {
		overlayPath := findTauriPlatformConfigFile(opts.SrcTauriDir, platform)
		octx := tctx
		octx.platform = platform
		selected := cli != nil && cli.platform == platform
		rawMerged := base.Value
		mergedJSON, overlayValue := baseJSON, baseValue
		if overlayPath == "" {
			if !mayHaveTargetFeatures(tctx.cargo.manifest) {
				if selected {
					if err := cli.translate(octx, rawMerged, baseOut); err != nil {
						return res, err
					}
				}
				continue
			}
		} else {
			octx.fileName = filepath.Base(overlayPath)
			overlay, err := readTauriConfigFile(overlayPath)
			if err != nil {
				return res, err
			}
			octx.overlayConfig = &overlay
			// Tauri merges the raw values, then resolves aliases while deserializing.
			rawMerged, _ = core.MergePatch(base.Value, overlay.Value).(map[string]any)
			merged, err := normalizeTauriConfigKeys(filepath.Base(overlayPath), rawMerged)
			if err != nil {
				return res, err
			}
			overlayValue, err = normalizeTauriConfigKeys(filepath.Base(overlayPath), overlay.Value)
			if err != nil {
				return res, err
			}
			mergedJSON, err = json.Marshal(merged)
			if err != nil {
				return res, err
			}
		}
		_, platBytes, platWarnings, err := translateConfig(mergedJSON, overlayValue, octx)
		if err != nil {
			return res, fmt.Errorf("%s: %w", octx.fileName, err)
		}
		res.Warnings = append(res.Warnings, filterOverlayWarnings(platWarnings, warnings)...)
		platOut, err := decodeGenericObject(platBytes)
		if err != nil {
			return res, err
		}
		if selected {
			if err := cli.translate(octx, rawMerged, platOut); err != nil {
				return res, err
			}
		}
		patch, changed := jsonMergeDiff(baseOut, platOut)
		if !changed {
			continue
		}
		patchBytes, err := json.MarshalIndent(patch, "", "  ")
		if err != nil {
			return res, err
		}
		if res.PlatformOverlays == nil {
			res.PlatformOverlays = map[string][]byte{}
		}
		res.PlatformOverlays[core.PlatformConfigFileName(platform)] = append(patchBytes, '\n')
	}
	return res, nil
}

// filterOverlayWarnings drops overlay warnings that the base translation already reported.
func filterOverlayWarnings(overlay, base []string) []string {
	seen := make(map[string]struct{}, len(base))
	for _, w := range base {
		seen[w] = struct{}{}
	}
	var out []string
	for _, w := range overlay {
		if _, dup := seen[w]; !dup {
			out = append(out, w)
		}
	}
	return out
}

// TranslateConfigBytes parses Tauri configuration JSON bytes into a validated core.Config.
func TranslateConfigBytes(data []byte, fallbackName string) (core.Config, []string, error) {
	cfg, _, warnings, err := TranslateConfigBytesWithJSON(data, fallbackName)
	return cfg, warnings, err
}

// TranslateConfigBytesWithJSON parses Tauri configuration JSON bytes into a validated
// core.Config and formatted gouri.conf.json bytes preserving optional window metadata.
func TranslateConfigBytesWithJSON(data []byte, fallbackName string) (core.Config, []byte, []string, error) {
	generic, err := decodeGenericObject(data)
	if err != nil {
		return core.Config{}, nil, nil, fmt.Errorf("parse tauri.conf.json: %w", err)
	}
	generic, err = normalizeTauriConfigKeys("tauri.conf.json", generic)
	if err != nil {
		return core.Config{}, nil, nil, err
	}
	data, err = json.Marshal(generic)
	if err != nil {
		return core.Config{}, nil, nil, err
	}
	return translateConfig(data, generic, translateContext{fallbackName: fallbackName, fileName: "tauri.conf.json"})
}

type translateContext struct {
	baseConfig, overlayConfig, cliConfig *tauriConfigFile
	cargo                                cargoMember
	platform                             string
	tauriCLI                             string
	fallbackName                         string
	srcTauriDir                          string
	outDir                               string
	frontendDir                          string
	projectRoot                          string
	fileName                             string
	// The app manifest is shared by the base and all platform overrides.
	manifest core.SecurityConfig
}

// rebase converts a path that Tauri resolves against srcTauriDir into one relative to the
// output directory holding gouri.conf.json. Absolute paths and no-op contexts are unchanged.
func (c translateContext) rebase(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || c.outDir == "" || c.srcTauriDir == "" || filepath.IsAbs(filepath.FromSlash(p)) {
		return p
	}
	target := filepath.Join(c.srcTauriDir, filepath.FromSlash(p))
	return c.relFromOut(target)
}

// relFromOut expresses target relative to outDir when both live in the project, and as an
// absolute path otherwise (a relative path climbing out of an unrelated --out directory
// would break as soon as either tree moves).
func (c translateContext) relFromOut(target string) string {
	if c.projectRoot != "" && (!isSubpathOrSame(c.projectRoot, c.outDir) || !isSubpathOrSame(c.projectRoot, target)) {
		return filepath.ToSlash(target)
	}
	rel, err := filepath.Rel(c.outDir, target)
	if err != nil {
		return filepath.ToSlash(target)
	}
	return filepath.ToSlash(rel)
}

func translateConfig(data []byte, reportOn map[string]any, tctx translateContext) (core.Config, []byte, []string, error) {
	fallbackName, srcTauriDir := tctx.fallbackName, tctx.srcTauriDir
	var raw tauriConfigRaw
	if err := json.Unmarshal(data, &raw); err != nil {
		return core.Config{}, nil, nil, fmt.Errorf("parse %s: %w", tctx.fileName, err)
	}

	warnings := reportUntranslatedTauriKeys(tctx.fileName, reportOn)
	var directories json.RawMessage
	if raw.App != nil {
		override, err := tauriutils.UnmarshalAppDirectoriesOverrideJSON(raw.App.AppDirectoriesOverride)
		if err != nil {
			return core.Config{}, nil, warnings, fmt.Errorf("%s: app.appDirectoriesOverride: %w", tctx.fileName, err)
		}
		if override != nil {
			directories = raw.App.AppDirectoriesOverride
		}
	}

	var cargo cargoDefaults
	if raw.Tauri == nil && srcTauriDir != "" {
		var features []string
		if raw.Build != nil {
			features = raw.Build.Features
		}
		cargo = tctx.cargoDefaults(features)
		if cargo.ambiguous && raw.MainBinaryName == "" {
			warnings = append(warnings, "Cargo.toml: multiple binary targets without a main target or default-run; set mainBinaryName in the generated config")
		}
	}

	productName := strings.TrimSpace(raw.ProductName)
	if productName == "" && raw.Package != nil {
		productName = strings.TrimSpace(raw.Package.ProductName)
	}
	if productName == "" {
		productName = cargo.name
	}
	if productName == "" {
		if strings.TrimSpace(fallbackName) != "" && fallbackName != "." && fallbackName != string(filepath.Separator) {
			productName = fallbackName
		} else {
			productName = defaultProductPrefix
		}
		warnings = append(warnings, fmt.Sprintf("missing productName in tauri.conf.json; defaulted to %q", productName))
	}

	version := strings.TrimSpace(raw.Version)
	if version == "" && raw.Package != nil {
		version = strings.TrimSpace(raw.Package.Version)
	}
	if raw.Tauri == nil && srcTauriDir != "" {
		if version == "" {
			version = cargo.version
		} else if strings.HasSuffix(strings.ToLower(version), ".json") {
			resolved, err := tctx.versionFromJSON(version)
			if err != nil {
				return core.Config{}, nil, warnings, fmt.Errorf("%s: version %q: %w", tctx.fileName, version, err)
			}
			version = resolved
		}
	}
	if version == "" {
		version = core.DefaultVersion
		warnings = append(warnings, fmt.Sprintf("missing version in tauri.conf.json; defaulted to %q", version))
	}

	identifier := strings.TrimSpace(raw.Identifier)
	if identifier == "" && raw.Tauri != nil && raw.Tauri.Bundle != nil {
		identifier = strings.TrimSpace(raw.Tauri.Bundle.Identifier)
	}
	if identifier == "" {
		identifier = defaultIdentifier
		warnings = append(warnings, fmt.Sprintf("missing identifier in tauri.conf.json; defaulted to %q", identifier))
	}

	buildCfg := core.BuildConfig{
		TauriCrateVersion:   cargo.tauri,
		TauriPluginVersions: cargo.plugins,
		TauriDependencies:   cargo.dependencies,
		TauriACL:            cargo.acl,
		TauriCLIVersion:     tctx.tauriCLI,
		CargoPackageName:    cargo.name,
		CargoBinaryName:     cargo.binary,
		CargoTrayIcon:       cargo.trayIcon,
		TauriFeatures:       cargo.tauriFeatures,
		TauriTargets:        cargo.tauriTargets,
		CargoAuthors:        cargo.authors,
		CargoDescription:    cargo.description,
	}
	if raw.Build != nil {
		if err := decodeConfigBool(raw.Build.RemoveUnusedCommands, &buildCfg.RemoveUnusedCommands, "build.removeUnusedCommands"); err != nil {
			return core.Config{}, nil, warnings, err
		}
		runner, err := tauriutils.UnmarshalRunnerConfigJSON(raw.Build.Runner)
		if err != nil {
			return core.Config{}, nil, warnings, fmt.Errorf("build.runner: %w", err)
		}
		if runner != nil {
			buildCfg.RunnerDevFeatures = cargo.runnerDevFeatures
			buildCfg.Runner, err = runner.MarshalJSON()
			if err != nil {
				return core.Config{}, nil, warnings, err
			}
			if base := tctx.rebase("."); base != "." {
				buildCfg.RunnerBaseDir = base
			}
		}
		if len(raw.Build.Windows) != 0 {
			w, err := tauriutils.UnmarshalWindowsBuildConfigJSON(raw.Build.Windows)
			if err != nil {
				return core.Config{}, nil, warnings, fmt.Errorf("build.windows: %w", err)
			}
			buildCfg.Windows.StaticVCRuntime = &w.StaticVCRuntime
		}
		buildCfg.Features = raw.Build.Features
		buildCfg.DevURL = firstNonEmpty(raw.Build.DevURL, raw.Build.DevPath)
		distRaw := raw.Build.FrontendDist
		if len(bytes.TrimSpace(distRaw)) == 0 || bytes.Equal(bytes.TrimSpace(distRaw), []byte("null")) {
			distRaw = raw.Build.DistDir
		}
		if dir, files, err := parseTauriFrontendDist(distRaw); err != nil {
			return core.Config{}, nil, warnings, fmt.Errorf("%s: build.frontendDist: %w", tctx.fileName, err)
		} else if isRemoteURL(dir) {
			buildCfg.FrontendDist = dir
		} else if len(files) > 0 {
			for _, f := range files {
				buildCfg.FrontendDistFiles = append(buildCfg.FrontendDistFiles, tctx.rebase(f))
			}
		} else if dir != "" {
			buildCfg.FrontendDist = tctx.rebase(dir)
		}
		if len(raw.Build.AdditionalWatchFolders) != 0 {
			var folders []*string
			if err := json.Unmarshal(raw.Build.AdditionalWatchFolders, &folders); err != nil || folders == nil {
				return core.Config{}, nil, warnings, fmt.Errorf("%s: build.additionalWatchFolders must be an array of paths", tctx.fileName)
			}
			for i, path := range folders {
				if path == nil {
					return core.Config{}, nil, warnings, fmt.Errorf("%s: build.additionalWatchFolders[%d] must be a path", tctx.fileName, i)
				}
				buildCfg.AdditionalWatchFolders = append(buildCfg.AdditionalWatchFolders, tctx.rebase(*path))
			}
		}
		buildCfg.BeforeDevCommand = translateHookCommand(raw.Build.BeforeDevCommand, tctx)
		buildCfg.BeforeBuildCommand = translateHookCommand(raw.Build.BeforeBuildCommand, tctx)
		buildCfg.BeforeBundleCommand = translateHookCommand(raw.Build.BeforeBundleCommand, tctx)
	}
	if strings.TrimSpace(buildCfg.FrontendDist) == "" && len(buildCfg.FrontendDistFiles) == 0 {
		buildCfg.FrontendDist = core.DefaultFrontendDist
	}
	if identifier == "com.tauri.dev" {
		warnings = append(warnings, fmt.Sprintf("%s: identifier %q is Tauri's placeholder; gouri build rejects it like tauri build does, so set a unique reverse-domain identifier", tctx.fileName, identifier))
	}

	var rawWindows []tauriWindowRaw
	if raw.App != nil && len(raw.App.Windows) > 0 {
		schema, _ := tauriutils.WindowSchemaForVersion(cargo.dependencies["tauri/tauri-utils"])
		var err error
		rawWindows, err = decodeTauriV2Windows(raw.App.Windows, schema)
		if err != nil {
			return core.Config{}, nil, warnings, fmt.Errorf("parse %s: %w", tctx.fileName, err)
		}
	} else if raw.Tauri != nil && len(raw.Tauri.Windows) > 0 {
		rawWindows = raw.Tauri.Windows
	}

	tauriWindowDefaults := raw.Tauri == nil
	if tauriWindowDefaults && len(rawWindows) == 0 {
		warnings = append(warnings, fmt.Sprintf("%s: no startup windows declared. Check that your setup hook opens the expected windows", tctx.fileName))
	}
	windows := make([]core.WindowOptions, 0, len(rawWindows))
	for _, w := range rawWindows {
		// Tauri v2 WindowConfig defaults (tauri-utils config.rs): 800x600, title "Tauri App".
		if w.Width == nil || (!tauriWindowDefaults && *w.Width == 0) {
			width := float64(tauriDefaultWindowWidth)
			w.Width = &width
		}
		if w.Height == nil || (!tauriWindowDefaults && *w.Height == 0) {
			height := float64(tauriDefaultWindowHeight)
			w.Height = &height
		}
		title := tauriDefaultWindowTitle
		if w.Title != nil {
			if tauriWindowDefaults {
				title = *w.Title
			} else if t := strings.TrimSpace(*w.Title); t != "" {
				title = t
			}
		}
		resizable := true
		if w.Resizable != nil {
			resizable = *w.Resizable
		}
		if !tauriWindowDefaults {
			w.Label = strings.TrimSpace(w.Label)
			w.URL = strings.TrimSpace(w.URL)
		}
		var userAgent string
		if w.UserAgent != nil {
			userAgent = *w.UserAgent
			if !tauriWindowDefaults {
				userAgent = strings.TrimSpace(userAgent)
			}
		}
		var visible *bool
		if w.Visible != nil {
			v := *w.Visible
			visible = &v
		}
		win := core.WindowOptions{
			WindowBehavior:       w.WindowBehavior,
			WindowEffects:        w.WindowEffects,
			Create:               w.Create,
			Label:                w.Label,
			Title:                title,
			Resizable:            resizable,
			Visible:              visible,
			TitleBarStyle:        strings.TrimSpace(w.TitleBarStyle),
			HiddenTitle:          w.HiddenTitle != nil && *w.HiddenTitle,
			Transparent:          w.Transparent != nil && *w.Transparent,
			Decorations:          w.Decorations,
			AlwaysOnTop:          w.AlwaysOnTop != nil && *w.AlwaysOnTop,
			SkipTaskbar:          w.SkipTaskbar != nil && *w.SkipTaskbar,
			Shadow:               w.Shadow,
			Maximizable:          w.Maximizable,
			Minimizable:          w.Minimizable,
			Center:               w.Center != nil && *w.Center,
			Theme:                strings.TrimSpace(w.Theme),
			TrafficLightPosition: w.TrafficLightPosition,
			Vibrancy:             strings.TrimSpace(w.Vibrancy),
			UserAgent:            userAgent,
			EmptyUserAgent:       tauriWindowDefaults && w.UserAgent != nil && userAgent == "",
			DisableIPC:           w.DisableIPC != nil && *w.DisableIPC,
			URL:                  w.URL,
			DragDropEnabled:      w.DragDropEnabled,
			UseHTTPSScheme:       w.UseHTTPSScheme != nil && *w.UseHTTPSScheme,
			BackgroundColor:      strings.TrimSpace(w.BackgroundColor),
			Fullscreen:           w.Fullscreen != nil && *w.Fullscreen,
			AcceptFirstMouse:     w.AcceptFirstMouse != nil && *w.AcceptFirstMouse,
			BackgroundThrottling: strings.TrimSpace(w.BackgroundThrottling),
		}
		win.SetLogicalSize(w.WindowDimensions)
		windows = append(windows, win)
	}

	var rawCSP, rawDevCSP json.RawMessage
	if raw.App != nil && raw.App.Security != nil {
		rawDevCSP = raw.App.Security.DevCSP
	}
	if raw.App != nil && raw.App.Security != nil && len(raw.App.Security.CSP) > 0 {
		rawCSP = raw.App.Security.CSP
	} else if raw.Tauri != nil && raw.Tauri.Security != nil && len(raw.Tauri.Security.CSP) > 0 {
		rawCSP = raw.Tauri.Security.CSP
	}

	var assetProtocol *core.AssetProtocolConfig
	if raw.App != nil && raw.App.Security != nil && raw.App.Security.AssetProtocol != nil {
		assetProtocol = raw.App.Security.AssetProtocol
	} else if raw.Tauri != nil && raw.Tauri.Security != nil && raw.Tauri.Security.AssetProtocol != nil {
		assetProtocol = raw.Tauri.Security.AssetProtocol
	}

	// Tauri names the scripts and styles of the pages in the policy unless this says otherwise. Gouri does it only with
	// the setting.
	var disabledCSP *core.DisabledCSPModification
	if raw.App != nil && raw.App.Security != nil {
		disabledCSP = raw.App.Security.DisabledCSP
	} else if raw.Tauri != nil && raw.Tauri.Security != nil {
		disabledCSP = raw.Tauri.Security.DisabledCSP
	}
	if disabledCSP == nil && ((len(rawCSP) > 0 && string(rawCSP) != "null") || (len(rawDevCSP) > 0 && string(rawDevCSP) != "null")) {
		disabledCSP = &core.DisabledCSPModification{}
	}

	var capabilities []json.RawMessage
	var freezePrototype bool
	var headers, pattern json.RawMessage
	if raw.App != nil && raw.App.Security != nil {
		capabilities = raw.App.Security.Capabilities
		if data := raw.App.Security.Pattern; len(data) > 0 {
			p, err := tauriutils.UnmarshalPatternJSON(data)
			if err != nil {
				return core.Config{}, nil, warnings, fmt.Errorf("%s: app.security.pattern: %w", tctx.fileName, err)
			}
			if p.Use == "isolation" {
				if p.Dir == "" {
					p.Dir = "."
				}
				p.Dir = tctx.rebase(p.Dir)
			}
			pattern, err = p.MarshalJSON()
			if err != nil {
				return core.Config{}, nil, warnings, err
			}
		}
		freezePrototype = raw.App.Security.FreezePrototype
		parsed, err := tauriutils.UnmarshalHeadersJSON(raw.App.Security.Headers)
		if err != nil {
			return core.Config{}, nil, warnings, fmt.Errorf("%s: app.security.headers: %w", tctx.fileName, err)
		}
		if parsed != nil {
			headers = raw.App.Security.Headers
		}
	} else if raw.Tauri != nil && raw.Tauri.Security != nil {
		freezePrototype = raw.Tauri.Security.FreezePrototype
	}

	// The pages keep the origin that they had, and with it what they stored there and what servers know them by.
	useTauriOrigin := true
	csp, cspWarnings := normalizeCSP(rawCSP, useTauriOrigin)
	warnings = append(warnings, cspWarnings...)
	devCSP, devWarnings := normalizeCSP(rawDevCSP, useTauriOrigin)
	for _, warning := range devWarnings {
		warnings = append(warnings, strings.ReplaceAll(warning, "app.security.csp", "app.security.devCsp"))
	}
	// app.withGlobalTauri (build.withGlobalTauri in v1) carries over: Gouri
	// injects window.__TAURI__ the same way.
	withGlobalTauri := (raw.App != nil && raw.App.WithGlobalTauri) || (raw.Build != nil && raw.Build.WithGlobalTauri)
	macOSPrivateApi := raw.App != nil && raw.App.MacOSPrivateApi
	var androidHostname *string
	if raw.App != nil && raw.App.AndroidTauriProtocolHostname != nil {
		androidHostname = raw.App.AndroidTauriProtocolHostname
		if err := tauriutils.ValidateAndroidTauriProtocolHostname(*androidHostname); err != nil {
			return core.Config{}, nil, warnings, fmt.Errorf("%s: %w", tctx.fileName, err)
		}
	}

	var rawIcons []string
	var rawResources core.BundleResources
	var rawFrameworks []string
	var rawMacOS *tauriMacOSBundleRaw
	if raw.Bundle != nil {
		rawIcons = raw.Bundle.Icon
		rawResources = core.BundleResources(raw.Bundle.Resources)
		rawFrameworks = raw.Bundle.Frameworks
		rawMacOS = raw.Bundle.MacOS
	}
	if raw.Tauri != nil && raw.Tauri.Bundle != nil {
		if len(rawIcons) == 0 {
			rawIcons = raw.Tauri.Bundle.Icon
		}
		if len(rawResources) == 0 {
			rawResources = raw.Tauri.Bundle.Resources
		}
		if rawMacOS == nil {
			rawMacOS = raw.Tauri.Bundle.MacOS
		}
	}
	bundleIcons := tctx.rebaseList(normalizeBundleIcons(rawIcons))
	if !tauriWindowDefaults {
		rawResources = normalizeBundleResources(rawResources)
	}
	bundleResources, keepResourcePaths := tctx.rebaseResources(rawResources)
	bundleFrameworks := tctx.rebaseList(normalizeBundlePaths(rawFrameworks))
	var bundleExternalBin []string
	var updaterArtifacts core.UpdaterArtifacts
	var bundleMeta core.BundleConfig
	if raw.Bundle != nil {
		bundleExternalBin = tctx.rebaseList(normalizeBundlePaths(raw.Bundle.ExternalBin))
		updaterArtifacts = raw.Bundle.CreateUpdaterArtifacts
		if _, err := tauriutils.UnmarshalFileAssociationsJSON(raw.Bundle.FileAssociations); err != nil {
			return core.Config{}, nil, warnings, fmt.Errorf("bundle.fileAssociations: %w", err)
		}
		var windowsBundle *core.WindowsBundleConfig
		if w := raw.Bundle.Windows; w != nil {
			windowsBundle = &w.WindowsBundleConfig
			if err := decodeConfigBool(w.TimestampProtocol, &windowsBundle.TSP, "bundle.windows.tsp"); err != nil {
				return core.Config{}, nil, warnings, err
			}
			command, err := tauriutils.UnmarshalSignCommandJSON(w.SignCommand)
			if err != nil {
				return core.Config{}, nil, warnings, fmt.Errorf("bundle.windows.signCommand: %w", err)
			}
			if command == nil {
				windowsBundle.SignCommand = nil
			}
			if len(w.Mode) != 0 {
				m, err := tauriutils.UnmarshalWebviewInstallModeJSON(w.Mode)
				if err != nil {
					return core.Config{}, nil, warnings, fmt.Errorf("bundle.windows.webviewInstallMode: %w", err)
				}
				mode := &core.WebviewInstallMode{Type: m.Type, Path: m.Path}
				switch m.Type {
				case core.WebviewInstallDownloadBootstrapper, core.WebviewInstallEmbedBootstrapper, core.WebviewInstallOfflineInstaller:
					mode.Silent = &m.Silent
				}
				windowsBundle.WebviewInstallMode = mode
			}
		}
		bundleMeta = core.BundleConfig{
			FileAssociations: raw.Bundle.FileAssociations,
			Active:           raw.Bundle.Active,
			Category:         raw.Bundle.Category,
			Targets:          raw.Bundle.Targets,
			Publisher:        raw.Bundle.Publisher,
			Copyright:        raw.Bundle.Copyright,
			LicenseFile:      tctx.rebase(raw.Bundle.LicenseFile),
			Linux:            tctx.linuxBundleOrNil(raw.Bundle.Linux),
			Windows:          tctx.windowsBundleOrNil(windowsBundle),
		}
		if err := tctx.mobileBundles(&bundleMeta, raw.Bundle.IOS, raw.Bundle.Android); err != nil {
			return core.Config{}, nil, warnings, err
		}
		if err := decodeConfigBool(raw.Bundle.UseLocalToolsDir, &bundleMeta.UseLocalToolsDir, "bundle.useLocalToolsDir"); err != nil {
			return core.Config{}, nil, warnings, err
		}
		if bundleMeta.UseLocalToolsDir {
			if base := tctx.rebase("."); base != "." {
				bundleMeta.ToolsBaseDir = base
			}
			bundleMeta.ToolsTargetDir = tctx.cargoTargetDir(cargo.workspace)
		}
		// Tauri v2 defaults to inactive even if installer settings exist.
		// Record that distinction when Gouri would otherwise build a package.
		if raw.Tauri == nil && bundleMeta.Active == nil && (bundleMeta.Targets != nil || updaterArtifacts != core.UpdaterArtifactsOff) {
			bundleMeta.Active = new(bool)
		}
	}

	// tauri-bundler falls back to the package metadata only when an option
	// is absent. An explicit empty value clears even an inherited default.
	bundleMeta.ShortDescription = cargo.description
	bundleMeta.Homepage = cargo.homepage
	bundleMeta.License = cargo.license
	if b := raw.Bundle; b != nil {
		if b.ShortDescription != nil {
			bundleMeta.ShortDescription = *b.ShortDescription
		}
		if b.LongDescription != nil {
			bundleMeta.LongDescription = *b.LongDescription
			bundleMeta.EmptyLongDescription = *b.LongDescription == ""
		}
		if b.Homepage != nil {
			bundleMeta.Homepage = *b.Homepage
		}
		if b.License != nil {
			bundleMeta.License = *b.License
		}
	}

	var macOSCfg *core.MacOSBundleConfig
	ensureMacOS := func() *core.MacOSBundleConfig {
		if macOSCfg == nil {
			macOSCfg = &core.MacOSBundleConfig{HardenedRuntime: tauriWindowDefaults}
		}
		return macOSCfg
	}
	if rawMacOS != nil {
		if len(rawMacOS.DMG) != 0 {
			dmg, err := tauriutils.UnmarshalDmgConfigJSON(rawMacOS.DMG)
			if err != nil {
				return core.Config{}, nil, warnings, fmt.Errorf("bundle.macOS.dmg: %w", err)
			}
			if dmg.Background != nil {
				*dmg.Background = tctx.rebase(*dmg.Background)
			}
			ensureMacOS().DMG, err = dmg.MarshalJSON()
			if err != nil {
				return core.Config{}, nil, warnings, err
			}
		}
		if fws := tctx.rebaseList(normalizeBundlePaths(rawMacOS.Frameworks)); len(fws) > 0 {
			ensureMacOS().Frameworks = fws
		}
		if id := strings.TrimSpace(rawMacOS.SigningIdentity); id != "" {
			ensureMacOS().SigningIdentity = id
		}
		if ent := tctx.rebase(normalizeBundleSinglePath(rawMacOS.Entitlements)); ent != "" {
			ensureMacOS().Entitlements = ent
		}
		if rawMacOS.HardenedRuntime != nil {
			ensureMacOS().HardenedRuntime = *rawMacOS.HardenedRuntime
		} else if !tauriWindowDefaults && macOSCfg != nil && macOSCfg.SigningIdentity != "" && macOSCfg.SigningIdentity != "-" {
			macOSCfg.HardenedRuntime = true
		}
		if rawMacOS.InfoPlist != nil && (rawMacOS.InfoPlist.Path != "" || len(rawMacOS.InfoPlist.Values) > 0) {
			ip := &core.InfoPlistConfig{
				Path: tctx.rebase(normalizeBundleSinglePath(rawMacOS.InfoPlist.Path)),
			}
			if len(rawMacOS.InfoPlist.Values) > 0 {
				ip.Values = clonePlistMap(rawMacOS.InfoPlist.Values)
			}
			ensureMacOS().InfoPlist = ip
		}
		if len(rawMacOS.Files) != 0 {
			ensureMacOS().Files = tctx.rebaseFiles(rawMacOS.Files)
		}
		if rawMacOS.BundleName != nil || rawMacOS.BundleVersion != nil || rawMacOS.ExceptionDomain != nil || rawMacOS.ProviderShortName != nil {
			m := ensureMacOS()
			m.ProviderShortName = rawMacOS.ProviderShortName
			m.BundleName = rawMacOS.BundleName
			m.BundleVersion = rawMacOS.BundleVersion
			m.ExceptionDomain = rawMacOS.ExceptionDomain
		}
		if len(rawMacOS.MinimumSystemVersion) > 0 {
			// tauri-utils treats missing and empty as the default version,
			// while an explicit null suppresses LSMinimumSystemVersion.
			var version *string
			if err := json.Unmarshal(rawMacOS.MinimumSystemVersion, &version); err != nil {
				return core.Config{}, nil, warnings, fmt.Errorf("bundle.macOS.minimumSystemVersion: %w", err)
			}
			if version == nil {
				ensureMacOS().MinimumSystemVersion = new(string)
			} else if *version != "" {
				ensureMacOS().MinimumSystemVersion = version
			}
		}
	}

	// The iOS CLI also auto-discovers these files next to the original config.
	if srcTauriDir != "" && tctx.rebase(".") != "." {
		for _, name := range []string{"Info.plist", "Info.ios.plist"} {
			if info, err := os.Stat(filepath.Join(srcTauriDir, name)); err == nil && !info.IsDir() {
				bundleMeta.IOSPlistDir = tctx.rebase(".")
				break
			}
		}
	}
	// Tauri reads Info.plist first and then applies the configured file.
	if srcTauriDir != "" {
		if info, statErr := os.Stat(filepath.Join(srcTauriDir, "Info.plist")); statErr == nil && !info.IsDir() {
			m := ensureMacOS()
			path := tctx.rebase("Info.plist")
			if m.InfoPlist == nil {
				m.InfoPlist = &core.InfoPlistConfig{Path: path}
			} else if m.InfoPlist.Path != path {
				m.BaseInfoPlist = path
			}
		}
	}

	// Translate plugins.updater (Tauri v2 or v1 fallback) into plugins.updater.
	var pluginsCfg *core.PluginsConfig
	var rawUpdater *tauriUpdaterRaw
	updaterSource := raw.Plugins["updater"]
	if len(updaterSource) > 0 {
		if err := json.Unmarshal(updaterSource, &rawUpdater); err != nil {
			return core.Config{}, nil, nil, fmt.Errorf("parse %s: plugins.updater: %w", tctx.fileName, err)
		}
	}
	if rawUpdater == nil && raw.Tauri != nil && raw.Tauri.Updater != nil {
		rawUpdater = raw.Tauri.Updater
	}
	if rawUpdater != nil {
		pubKey := strings.TrimSpace(rawUpdater.PubKey)
		endpoints := normalizeStringList(rawUpdater.Endpoints)
		if pubKey != "" || len(endpoints) > 0 {
			pluginsCfg = &core.PluginsConfig{
				Updater: &core.UpdaterPluginConfig{
					PubKey:               pubKey,
					Endpoints:            endpoints,
					RequireSignedVersion: rawUpdater.RequireSignedVersion,
					AllowDowngrades:      rawUpdater.AllowDowngrades,
					Windows:              rawUpdater.Windows,

					DangerousInsecureTransportProtocol: rawUpdater.DangerousInsecureTransportProtocol,
					DangerousAcceptInvalidCerts:        rawUpdater.DangerousAcceptInvalidCerts,
					DangerousAcceptInvalidHostnames:    rawUpdater.DangerousAcceptInvalidHostnames,
				},
			}
		}
	}

	// Store the original updater data only when typed conversion changes
	// what a command returning app.config() would see.
	if len(updaterSource) != 0 && pluginsCfg != nil && pluginsCfg.Updater != nil {
		encoded, err := json.Marshal(pluginsCfg.Updater)
		if err != nil {
			return core.Config{}, nil, warnings, err
		}
		original, sourceErr := decodeGenericObject(updaterSource)
		converted, convertedErr := decodeGenericObject(encoded)
		if sourceErr == nil && convertedErr == nil && reflect.DeepEqual(original, converted) {
			updaterSource = nil
		}
	}

	// Plugin settings are an open map. Keeping the configuration does not
	// register the plugin or grant any commands. The updater is typed above.
	delete(raw.Plugins, "updater")
	if len(raw.Plugins) > 0 {
		if pluginsCfg == nil {
			pluginsCfg = &core.PluginsConfig{}
		}
		pluginsCfg.Other = raw.Plugins
	}

	windowIcon, iconErr := readWindowIcon(srcTauriDir, rawIcons)
	if iconErr != nil {
		warnings = append(warnings, fmt.Sprintf("%s: default window icon omitted: %v", tctx.fileName, iconErr))
	}
	var tray *core.TrayIconConfig
	if raw.App != nil && raw.App.TrayIcon != nil {
		t := raw.App.TrayIcon
		data, err := readProjectIcon(srcTauriDir, t.IconPath)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: app.trayIcon omitted: %v", tctx.fileName, err))
		} else {
			t.IconData = data
			tray = t
		}
	}
	bundleMeta.Icon = bundleIcons
	bundleMeta.Frameworks = bundleFrameworks
	bundleMeta.Resources = bundleResources
	bundleMeta.PreserveResourceGlobPaths = keepResourcePaths
	bundleMeta.ExternalBin = bundleExternalBin
	bundleMeta.CreateUpdaterArtifacts = updaterArtifacts
	bundleMeta.MacOS = macOSCfg
	if raw.Tauri == nil {
		source := tauriutils.ContextSource{
			NoProductName: raw.ProductName == "",
			NoVersion:     raw.Version == "",
			NoWindows:     raw.App == nil || len(raw.App.Windows) == 0,
			Updater:       updaterSource,
		}
		if raw.Build != nil {
			source.FrontendDist = raw.Build.FrontendDist
		}
		if raw.Bundle != nil {
			source.Icon = raw.Bundle.Icon
			source.LicenseFile = raw.Bundle.LicenseFile
			if raw.Bundle.ExternalBin != nil {
				source.ExternalBin = &raw.Bundle.ExternalBin
			}
		}
		if raw.App != nil && raw.App.Security != nil {
			source.Csp = raw.App.Security.CSP
			source.DevCsp = raw.App.Security.DevCSP
		}
		order, err := tctx.pluginKeyOrder(cargo)
		if err != nil {
			return core.Config{}, nil, warnings, err
		}
		source.PluginOrder = order
		sourceData, err := json.Marshal(source)
		if err != nil {
			return core.Config{}, nil, warnings, err
		}
		buildCfg.TauriConfigSource = sourceData
	}
	cfg := core.Config{
		Schema:         defaultSchemaURL,
		ProductName:    productName,
		Version:        version,
		Identifier:     identifier,
		Build:          buildCfg,
		MainBinaryName: raw.MainBinaryName,
		App: core.AppConfig{
			AppDirectoriesOverride:       directories,
			EnableGTKAppID:               raw.App != nil && raw.App.EnableGTKAppID,
			AndroidTauriProtocolHostname: androidHostname,
			WindowIconData:               windowIcon,
			TrayIcon:                     tray,
			TauriWindowDefaults:          tauriWindowDefaults,
			Windows:                      windows,
			WithGlobalTauri:              withGlobalTauri,
			MacOSPrivateApi:              macOSPrivateApi,
			UseTauriOrigin:               useTauriOrigin,
			Security: core.SecurityConfig{
				CSP: csp, DevCSP: devCSP,
				FreezePrototype: freezePrototype, Headers: headers, Pattern: pattern,

				DangerousDisableAssetCSPModification: disabledCSP,

				AssetProtocol: assetProtocol,
				Capabilities:  capabilities,
				// The commands build.rs declares need a permission.
				DeclaredCommands: tctx.manifest.DeclaredCommands,
				AppPermissions:   tctx.manifest.AppPermissions,
				InlinedPlugins:   tctx.manifest.InlinedPlugins,
			},
		},
		Bundle:  bundleMeta,
		Plugins: pluginsCfg,
	}

	// Validate and apply core defaults cleanly.
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return core.Config{}, nil, warnings, fmt.Errorf("marshal core config: %w", err)
	}
	validated, err := core.ParseConfig(encoded)
	if err != nil {
		return core.Config{}, nil, warnings, fmt.Errorf("validate core config: %w", err)
	}
	validated.Schema = defaultSchemaURL

	confBytes, err := marshalConfigWithWindowExtras(validated, rawWindows)
	if err != nil {
		return core.Config{}, nil, warnings, fmt.Errorf("marshal gouri.conf.json: %w", err)
	}
	if validated.App.UseTauriOrigin && hasGouriOriginReference(confBytes) {
		warnings = append(warnings, "migrated configuration or CSP references gouri:// or gouri.localhost while app.useTauriOrigin is true; update those references to Tauri origins or set app.useTauriOrigin to false")
	}
	return validated, confBytes, warnings, nil
}

type windowConfigOut struct {
	core.WindowBehavior
	WindowEffects *json.RawMessage `json:"windowEffects,omitempty"`

	Create *bool  `json:"create,omitempty"`
	Label  string `json:"label"`
	Title  string `json:"title"`
	core.WindowDimensions
	Resizable            bool           `json:"resizable"`
	Visible              *bool          `json:"visible,omitempty"`
	TitleBarStyle        string         `json:"titleBarStyle,omitempty"`
	HiddenTitle          *bool          `json:"hiddenTitle,omitempty"`
	Transparent          *bool          `json:"transparent,omitempty"`
	Decorations          *bool          `json:"decorations,omitempty"`
	AlwaysOnTop          *bool          `json:"alwaysOnTop,omitempty"`
	SkipTaskbar          *bool          `json:"skipTaskbar,omitempty"`
	Shadow               *bool          `json:"shadow,omitempty"`
	Maximizable          *bool          `json:"maximizable,omitempty"`
	Minimizable          *bool          `json:"minimizable,omitempty"`
	Center               *bool          `json:"center,omitempty"`
	Theme                string         `json:"theme,omitempty"`
	TrafficLightPosition *core.Position `json:"trafficLightPosition,omitempty"`
	Vibrancy             string         `json:"vibrancy,omitempty"`
	UserAgent            *string        `json:"userAgent,omitempty"`
	DisableIPC           *bool          `json:"disableIpc,omitempty"`
	URL                  string         `json:"url,omitempty"`
	DragDropEnabled      *bool          `json:"dragDropEnabled,omitempty"`
	UseHTTPSScheme       bool           `json:"useHttpsScheme,omitempty"`
	BackgroundColor      string         `json:"backgroundColor,omitempty"`
	Fullscreen           *bool          `json:"fullscreen,omitempty"`
	AcceptFirstMouse     *bool          `json:"acceptFirstMouse,omitempty"`
	BackgroundThrottling string         `json:"backgroundThrottling,omitempty"`
}

type configJSONOut struct {
	MainBinaryName string `json:"mainBinaryName,omitempty"`

	Schema      string           `json:"$schema,omitempty"`
	ProductName string           `json:"productName"`
	Version     string           `json:"version"`
	Identifier  string           `json:"identifier"`
	Build       core.BuildConfig `json:"build"`
	App         struct {
		AppDirectoriesOverride       json.RawMessage      `json:"appDirectoriesOverride,omitempty"`
		EnableGTKAppID               bool                 `json:"enableGTKAppId,omitempty"`
		AndroidTauriProtocolHostname *string              `json:"androidTauriProtocolHostname,omitempty"`
		WindowIconData               []byte               `json:"windowIconData,omitempty"`
		TrayIcon                     *core.TrayIconConfig `json:"trayIcon,omitempty"`
		TauriWindowDefaults          bool                 `json:"tauriWindowDefaults,omitempty"`
		Windows                      []windowConfigOut    `json:"windows"`
		Security                     core.SecurityConfig  `json:"security"`
		WithGlobalTauri              bool                 `json:"withGlobalTauri,omitempty"`
		MacOSPrivateApi              bool                 `json:"macOSPrivateApi,omitempty"`
		UseTauriOrigin               bool                 `json:"useTauriOrigin,omitempty"`
	} `json:"app"`
	Bundle  *core.BundleConfig  `json:"bundle,omitempty"`
	Plugins *core.PluginsConfig `json:"plugins,omitempty"`
}

func marshalConfigWithWindowExtras(cfg core.Config, rawWindows []tauriWindowRaw) ([]byte, error) {
	var out configJSONOut
	out.Schema = cfg.Schema
	out.ProductName = cfg.ProductName
	out.MainBinaryName = cfg.MainBinaryName
	out.App.AppDirectoriesOverride = cfg.App.AppDirectoriesOverride
	out.App.EnableGTKAppID = cfg.App.EnableGTKAppID
	out.App.AndroidTauriProtocolHostname = cfg.App.AndroidTauriProtocolHostname
	out.Version = cfg.Version
	out.Identifier = cfg.Identifier
	out.Build = cfg.Build
	out.App.WindowIconData = cfg.App.WindowIconData
	out.App.TrayIcon = cfg.App.TrayIcon
	out.App.TauriWindowDefaults = cfg.App.TauriWindowDefaults
	out.App.Security = cfg.App.Security
	out.App.WithGlobalTauri = cfg.App.WithGlobalTauri
	out.App.MacOSPrivateApi = cfg.App.MacOSPrivateApi
	out.App.UseTauriOrigin = cfg.App.UseTauriOrigin
	if len(cfg.Bundle.IOS) > 0 || len(cfg.Bundle.Android) > 0 || cfg.Bundle.IOSPlistDir != "" ||
		cfg.Bundle.UseLocalToolsDir || len(cfg.Bundle.Icon) > 0 || len(cfg.Bundle.Frameworks) > 0 || len(cfg.Bundle.Resources) > 0 || len(cfg.Bundle.ExternalBin) > 0 || cfg.Bundle.CreateUpdaterArtifacts != core.UpdaterArtifactsOff || cfg.Bundle.MacOS != nil ||
		len(cfg.Bundle.FileAssociations) > 0 || cfg.Bundle.Active != nil || cfg.Bundle.Category != "" || cfg.Bundle.Targets != nil || cfg.Bundle.Publisher != "" || cfg.Bundle.Homepage != "" || cfg.Bundle.Copyright != "" ||
		cfg.Bundle.ShortDescription != "" || cfg.Bundle.LongDescription != "" || cfg.Bundle.EmptyLongDescription || cfg.Bundle.License != "" || cfg.Bundle.LicenseFile != "" || cfg.Bundle.Linux != nil || cfg.Bundle.Windows != nil {
		b := cfg.Bundle
		out.Bundle = &b
	}
	if cfg.Plugins != nil {
		out.Plugins = cfg.Plugins
	}
	out.App.Windows = make([]windowConfigOut, len(cfg.App.Windows))
	for i, w := range cfg.App.Windows {
		win := windowConfigOut{
			WindowBehavior:       w.WindowBehavior,
			WindowEffects:        w.WindowEffects,
			Create:               w.Create,
			Label:                w.Label,
			Title:                w.Title,
			WindowDimensions:     w.LogicalSize(),
			Resizable:            w.Resizable,
			Visible:              w.Visible,
			TitleBarStyle:        w.TitleBarStyle,
			Decorations:          w.Decorations,
			Shadow:               w.Shadow,
			Maximizable:          w.Maximizable,
			Minimizable:          w.Minimizable,
			Theme:                w.Theme,
			TrafficLightPosition: w.TrafficLightPosition,
			Vibrancy:             w.Vibrancy,
			URL:                  w.URL,
			DragDropEnabled:      w.DragDropEnabled,
			UseHTTPSScheme:       w.UseHTTPSScheme,
			BackgroundColor:      w.BackgroundColor,
			BackgroundThrottling: w.BackgroundThrottling,
		}
		if w.UserAgent != "" || w.EmptyUserAgent {
			win.UserAgent = &w.UserAgent
		}
		if w.Fullscreen {
			v := true
			win.Fullscreen = &v
		}
		if w.AcceptFirstMouse {
			v := true
			win.AcceptFirstMouse = &v
		}
		if w.AlwaysOnTop {
			v := true
			win.AlwaysOnTop = &v
		}
		if w.SkipTaskbar {
			v := true
			win.SkipTaskbar = &v
		}
		if w.Center {
			v := true
			win.Center = &v
		}
		if w.HiddenTitle {
			v := true
			win.HiddenTitle = &v
		}
		if w.Transparent {
			v := true
			win.Transparent = &v
		}
		if w.DisableIPC {
			v := true
			win.DisableIPC = &v
		}
		if i < len(rawWindows) {
			rw := rawWindows[i]
			if rw.HiddenTitle != nil {
				win.HiddenTitle = rw.HiddenTitle
			}
			if rw.Transparent != nil {
				win.Transparent = rw.Transparent
			}
			if rw.DisableIPC != nil {
				win.DisableIPC = rw.DisableIPC
			}
		}
		out.App.Windows[i] = win
	}
	confBytes, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(confBytes, '\n'), nil
}

func normalizeCSP(raw json.RawMessage, useTauriOrigin bool) (string, []string) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", nil
	}

	var warnings []string
	var csp string

	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		csp = strings.TrimSpace(asStr)
	} else {
		var asMap map[string]any
		if err := json.Unmarshal(raw, &asMap); err == nil {
			keys := make([]string, 0, len(asMap))
			for k := range asMap {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				val := formatCSPDirectiveValue(asMap[k])
				if val != "" {
					parts = append(parts, k+" "+val)
				} else {
					parts = append(parts, k)
				}
			}
			csp = strings.Join(parts, "; ")
		} else {
			warnings = append(warnings, "could not parse app.security.csp; leaving CSP empty")
			return "", warnings
		}
	}

	if csp == "" {
		return "", warnings
	}
	if useTauriOrigin {
		return csp, warnings
	}

	return ensureGouriSchemeInCSP(csp), warnings
}

func hasGouriOriginReference(confJSON []byte) bool {
	lower := strings.ToLower(string(confJSON))
	return strings.Contains(lower, "gouri://") || strings.Contains(lower, "gouri.localhost")
}

func formatCSPDirectiveValue(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case []any:
		items := make([]string, 0, len(val))
		for _, item := range val {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				items = append(items, strings.TrimSpace(s))
			}
		}
		return strings.Join(items, " ")
	default:
		return ""
	}
}

var cspCompatMediaConnectImgSources = []string{
	"gouri:",
	"asset:",
	"http://asset.localhost",
	"https://asset.localhost",
	"http://127.0.0.1:*",
	"blob:",
	"data:",
}

type cspDirective struct {
	name      string
	lowerName string
	tokens    []string
	seen      map[string]struct{}
}

func (d *cspDirective) addToken(tok string) {
	trimmed := strings.TrimSpace(tok)
	if trimmed == "" {
		return
	}
	key := cspTokenDedupKey(trimmed)
	if _, dup := d.seen[key]; dup {
		return
	}
	d.seen[key] = struct{}{}
	d.tokens = append(d.tokens, trimmed)
}

func ensureGouriSchemeInCSP(csp string) string {
	rawDirectives := strings.Split(csp, ";")
	directives := make([]*cspDirective, 0, len(rawDirectives)+3)
	byName := make(map[string]*cspDirective, len(rawDirectives)+3)
	hasGouri := false

	for _, raw := range rawDirectives {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		lowerName := strings.ToLower(name)
		dir, exists := byName[lowerName]
		if !exists {
			dir = &cspDirective{
				name:      name,
				lowerName: lowerName,
				seen:      make(map[string]struct{}, len(fields)),
			}
			directives = append(directives, dir)
			byName[lowerName] = dir
		}
		for _, tok := range fields[1:] {
			dir.addToken(tok)
			if strings.EqualFold(strings.TrimSpace(tok), "gouri:") {
				hasGouri = true
			}
		}
	}

	if len(directives) == 0 {
		return ""
	}

	defaultDir := byName["default-src"]
	hasActiveDefaultSrc := defaultDir != nil && !isCSPNoneOnly(defaultDir.tokens)
	if hasActiveDefaultSrc {
		if _, ok := defaultDir.seen["gouri:"]; !ok {
			defaultDir.addToken("gouri:")
		}
		hasGouri = true
	}

	for _, targetName := range []string{"img-src", "media-src", "connect-src"} {
		if dir, exists := byName[targetName]; exists {
			if !isCSPNoneOnly(dir.tokens) {
				for _, compat := range cspCompatMediaConnectImgSources {
					dir.addToken(compat)
				}
				hasGouri = true
			}
			continue
		}
		if hasActiveDefaultSrc {
			dir := &cspDirective{
				name:      targetName,
				lowerName: targetName,
				seen:      make(map[string]struct{}, len(defaultDir.tokens)+len(cspCompatMediaConnectImgSources)),
			}
			for _, tok := range defaultDir.tokens {
				dir.addToken(tok)
			}
			for _, compat := range cspCompatMediaConnectImgSources {
				dir.addToken(compat)
			}
			directives = append(directives, dir)
			byName[targetName] = dir
			hasGouri = true
		}
	}

	if !hasGouri {
		if scriptDir, exists := byName["script-src"]; exists && !isCSPNoneOnly(scriptDir.tokens) {
			scriptDir.addToken("gouri:")
			hasGouri = true
		}
	}
	if !hasGouri {
		defaultDir = &cspDirective{
			name:      "default-src",
			lowerName: "default-src",
			seen:      make(map[string]struct{}, 2),
		}
		defaultDir.addToken("'self'")
		defaultDir.addToken("gouri:")
		directives = append(directives, defaultDir)
		for _, targetName := range []string{"img-src", "media-src", "connect-src"} {
			if _, exists := byName[targetName]; exists {
				continue
			}
			dir := &cspDirective{
				name:      targetName,
				lowerName: targetName,
				seen:      make(map[string]struct{}, len(cspCompatMediaConnectImgSources)+1),
			}
			dir.addToken("'self'")
			for _, compat := range cspCompatMediaConnectImgSources {
				dir.addToken(compat)
			}
			directives = append(directives, dir)
		}
	}

	rendered := make([]string, 0, len(directives))
	for _, dir := range directives {
		if len(dir.tokens) == 0 {
			rendered = append(rendered, dir.name)
			continue
		}
		rendered = append(rendered, dir.name+" "+strings.Join(dir.tokens, " "))
	}
	return strings.Join(rendered, "; ")
}

func cspTokenDedupKey(tok string) string {
	lower := strings.ToLower(strings.TrimSpace(tok))
	switch lower {
	case "gouri:", "asset:", "ipc:", "tauri:", "data:", "blob:", "https:", "http:", "ws:", "wss:",
		"'self'", "'none'", "'unsafe-inline'", "'unsafe-eval'", "'strict-dynamic'",
		"http://asset.localhost", "https://asset.localhost",
		"http://ipc.localhost", "https://ipc.localhost",
		"http://tauri.localhost", "https://tauri.localhost",
		"http://127.0.0.1:*":
		return lower
	default:
		return strings.TrimSpace(tok)
	}
}

func isCSPNoneOnly(sources []string) bool {
	return len(sources) == 1 && strings.EqualFold(sources[0], "'none'")
}

func extractPermissionName(raw json.RawMessage) string {
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		return strings.TrimSpace(asStr)
	}
	var asObj struct {
		Identifier string `json:"identifier"`
	}
	if err := json.Unmarshal(raw, &asObj); err == nil {
		return strings.TrimSpace(asObj.Identifier)
	}
	return ""
}

func mapTauriPermission(perm string) (gouriPlugin string, supported bool, note string) {
	lower := strings.ToLower(strings.TrimSpace(perm))
	prefix, action, _ := strings.Cut(lower, ":")

	switch prefix {
	case "core":
		return "core", true, "Built-in Gouri core IPC/window runtime"
	case "dialog":
		switch {
		case strings.Contains(action, "save"):
			return "plugin:dialog|save", true, "Mapped from Tauri dialog permission"
		case strings.Contains(action, "message"), strings.Contains(action, "ask"), strings.Contains(action, "confirm"):
			return "plugin:dialog|message", true, "Mapped from Tauri dialog permission"
		default:
			return "plugin:dialog|open", true, "Mapped from Tauri dialog permission"
		}
	case "fs":
		switch {
		case strings.Contains(action, "write-text"):
			return "plugin:fs|writeTextFile", true, "Mapped from Tauri fs permission"
		case strings.Contains(action, "read-dir"):
			return "plugin:fs|readDir", true, "Mapped from Tauri fs permission"
		case strings.Contains(action, "write"):
			return "plugin:fs|writeFile", true, "Mapped from Tauri fs permission"
		default:
			return "plugin:fs|readTextFile", true, "Mapped from Tauri fs permission"
		}
	case "clipboard", "clipboard-manager":
		switch {
		case strings.Contains(action, "read"):
			return "plugin:clipboard|readText", true, "Mapped from Tauri clipboard permission"
		default:
			return "plugin:clipboard|writeText", true, "Mapped from Tauri clipboard permission"
		}
	case "shell":
		switch {
		case strings.Contains(action, "execute"):
			return "plugin:shell|execute", true, "Mapped from Tauri shell permission"
		case strings.Contains(action, "spawn"):
			return "plugin:shell|spawn", true, "Mapped from Tauri shell permission"
		case strings.Contains(action, "kill"):
			return "plugin:shell|kill", true, "Mapped from Tauri shell permission"
		case strings.Contains(action, "stdin-write"), strings.Contains(action, "stdin_write"):
			return "plugin:shell|stdin_write", true, "Mapped from Tauri shell permission"
		default:
			return "plugin:shell|open", true, "Mapped from Tauri shell permission"
		}
	case "opener":
		return "plugin:opener|*", true, "Mapped from Tauri opener permission"
	case "notification":
		return "plugin:notification|send", true, "Mapped from Tauri notification permission"
	case "os":
		return "plugin:os|platform", true, "Mapped from Tauri os permission"
	case "process":
		if strings.Contains(action, "exit") {
			return "plugin:process|exit", true, "Mapped from Tauri process permission"
		}
		return "plugin:process|relaunch", true, "Mapped from Tauri process permission"
	case "updater":
		return "plugin:updater|check", true, "Mapped from Tauri updater permission"
	case "window-state":
		return "plugin:window|*", true, "Mapped from Tauri window-state permission (window plugin commands)"
	case "tray":
		return "plugin:tray|*", true, "Mapped from Tauri tray permission"
	case "menu":
		return "plugin:menu|*", true, "Mapped from Tauri menu permission"
	case "global-shortcut":
		return "plugin:global-shortcut|*", true, "Mapped from Tauri global-shortcut permission"
	case "autostart":
		return "plugin:autostart|*", true, "Mapped from Tauri autostart permission"
	case "deep-link":
		return "plugin:deep-link|*", true, "Mapped from Tauri deep-link permission"
	default:
		return "", false, fmt.Sprintf("No built-in Gouri plugin mapping for %q; review manually", perm)
	}
}

func normalizeBundleIcons(icons []string) []string {
	return normalizeBundlePaths(icons)
}

func normalizeBundlePaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(paths))
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		p := normalizeBundleSinglePath(raw)
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeBundleSinglePath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "\\", "/")
	p = path.Clean(p)
	if p == "" || p == "." {
		return ""
	}
	return p
}

type tauriResources core.BundleResources

func (r *tauriResources) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, (*core.BundleResources)(r)); err != nil {
		return fmt.Errorf("bundle.resources: %w", err)
	}
	mapped := bytes.HasPrefix(bytes.TrimSpace(data), []byte("{"))
	for i := range *r {
		entry := &(*r)[i]
		entry.Source = strings.ReplaceAll(entry.Source, "\\", "/")
		entry.Dest = strings.ReplaceAll(entry.Dest, "\\", "/")
		// "" in a Tauri map targets the resource root. An array entry
		// without a destination instead retains its source path.
		if mapped && entry.Dest == "" {
			entry.Dest = "."
		}
	}
	return nil
}

func normalizeBundleResources(resources core.BundleResources) core.BundleResources {
	if len(resources) == 0 {
		return nil
	}
	out := make(core.BundleResources, 0, len(resources))
	for _, r := range resources {
		src := normalizeBundleSinglePath(r.Source)
		if src == "" {
			continue
		}
		dest := strings.TrimSpace(strings.ReplaceAll(r.Dest, "\\", "/"))
		out = append(out, core.BundleResource{
			Source: src,
			Dest:   dest,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeStringList(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func clonePlistMap(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// Tauri v2 WindowConfig defaults applied when tauri.conf.json omits a field.
const (
	tauriDefaultWindowWidth  = 800
	tauriDefaultWindowHeight = 600
	tauriDefaultWindowTitle  = "Tauri App"
)

// parseTauriFrontendDist decodes Tauri's FrontendDist (a directory or URL string, or a list
// of files served by file name).
func parseTauriFrontendDist(raw json.RawMessage) (dir string, files []string, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil, nil
	}
	switch trimmed[0] {
	case '"':
		if err := json.Unmarshal(trimmed, &dir); err != nil {
			return "", nil, err
		}
		return strings.TrimSpace(dir), nil, nil
	case '[':
		var list []string
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return "", nil, err
		}
		for _, f := range list {
			if f = strings.TrimSpace(f); f != "" {
				files = append(files, f)
			}
		}
		if len(files) == 0 {
			return "", nil, fmt.Errorf("file list is empty")
		}
		return "", files, nil
	default:
		return "", nil, fmt.Errorf("must be a directory, URL, or list of files")
	}
}

func isRemoteURL(s string) bool {
	return strings.Contains(strings.ToLower(s), "://")
}

// translateHookCommand rebases a build hook onto the output dir.
// Tauri runs hooks in the frontend dir by default and resolves an explicit cwd against
// the src-tauri dir; Gouri resolves cwd against the gouri.conf.json dir, so the cwd is
// always written explicitly.
func translateHookCommand(h *core.HookCommand, tctx translateContext) *core.HookCommand {
	if h.IsEmpty() {
		return nil
	}
	out := *h
	switch {
	case strings.TrimSpace(h.Cwd) != "":
		out.Cwd = tctx.rebase(h.Cwd)
	case tctx.outDir != "" && tctx.frontendDir != "":
		out.Cwd = tctx.relFromOut(tctx.frontendDir)
	}
	if out.Cwd == "." {
		out.Cwd = ""
	}
	return &out
}

func (c translateContext) rebaseList(paths []string) []string {
	if len(paths) == 0 {
		return paths
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = c.rebase(p)
	}
	return out
}

// rebaseResources rebases resource sources and pins Tauri's destination layout: a list
// entry keeps its source-relative path under Resources/ (with ".." mapped to "_up_",
// exactly like the Tauri bundler), so resolveResource("assets/a.txt") keeps working.
func (c translateContext) rebaseResources(resources core.BundleResources) (core.BundleResources, bool) {
	if len(resources) == 0 || c.outDir == "" || c.srcTauriDir == "" {
		return resources, false
	}
	var keepPaths bool
	out := make(core.BundleResources, len(resources))
	for i, r := range resources {
		// An empty or dot-only path is invalid in ResourcePaths. Do not
		// turn it into the entire project directory by rebasing it.
		if tauriutils.ResourceRelPath(filepath.FromSlash(r.Source)) == "" {
			out[i] = r
			continue
		}
		dest := r.Dest
		if dest == "" && !filepath.IsAbs(filepath.FromSlash(r.Source)) {
			dest = tauriResourceDest(r.Source)
			if strings.Contains(r.Source, "*") && strings.ContainsAny(path.Dir(r.Source), "*?[") {
				keepPaths = true
			}
		}
		source := r.Source
		if !filepath.IsAbs(filepath.FromSlash(source)) {
			// Rebase the directory only. Cleaning components inside the
			// pattern changes both symlink traversal and Tauri's _up_ paths.
			dir := c.srcTauriDir
			for strings.HasPrefix(source, "../") {
				dir = filepath.Dir(dir)
				source = source[3:]
			}
			if rel := c.relFromOut(dir); rel != "." {
				source = strings.TrimSuffix(rel, "/") + "/" + source
			}
		}
		out[i] = core.BundleResource{Source: source, Dest: dest}
	}
	return out, keepPaths
}

func tauriResourceDest(src string) string {
	src = strings.ReplaceAll(src, "\\", "/")
	var parts []string
	glob := strings.Contains(src, "*")
	for _, part := range strings.Split(src, "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			part = "_up_"
		}
		if glob && strings.ContainsAny(part, "*?[") {
			if len(parts) == 0 {
				return "./"
			}
			return strings.Join(parts, "/") + "/"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "/")
}

// Rebase only the sources. Destination keys are literal package paths.
func (c translateContext) rebaseFiles(input map[string]string) map[string]string {
	if len(input) == 0 {
		return nil
	}
	files := make(map[string]string, len(input))
	for dest, src := range input {
		files[dest] = c.rebase(src)
	}
	return files
}

// linuxBundleOrNil rebases the paths of bundle.linux.deb, rpm, pacman and appimage (Tauri
// resolves them against src-tauri) onto the gouri.conf.json directory, and drops a
// bundle.linux that sets none of the keys Gouri translates.
func (c translateContext) linuxBundleOrNil(l *core.LinuxBundleConfig) *core.LinuxBundleConfig {
	if l == nil {
		return nil
	}
	out := &core.LinuxBundleConfig{}

	if l.Deb != nil {
		deb := *l.Deb
		for _, p := range []*string{&deb.DesktopTemplate, &deb.Changelog, &deb.PreInstallScript, &deb.PostInstallScript, &deb.PreRemoveScript, &deb.PostRemoveScript} {
			*p = c.rebase(*p)
		}
		deb.Files = c.rebaseFiles(deb.Files)
		if !reflect.DeepEqual(deb, core.DebConfig{}) {
			out.Deb = &deb
		}
	}
	if l.Rpm != nil {
		rpm := *l.Rpm
		for _, p := range []*string{&rpm.DesktopTemplate, &rpm.PreInstallScript, &rpm.PostInstallScript, &rpm.PreRemoveScript, &rpm.PostRemoveScript} {
			*p = c.rebase(*p)
		}
		rpm.Files = c.rebaseFiles(rpm.Files)
		if !reflect.DeepEqual(rpm, core.RpmConfig{}) {
			out.Rpm = &rpm
		}
	}
	if l.AppImage != nil {
		appImage := *l.AppImage
		appImage.Files = c.rebaseFiles(appImage.Files)
		if appImage.BundleMediaFramework || len(appImage.Files) > 0 {
			out.AppImage = &appImage
		}
	}
	if l.Pacman != nil {
		pacman := *l.Pacman
		for _, p := range []*string{&pacman.DesktopTemplate, &pacman.Install, &pacman.Changelog} {
			*p = c.rebase(*p)
		}
		pacman.Files = c.rebaseFiles(pacman.Files)
		out.Pacman = &pacman
	}
	if out.Deb == nil && out.Rpm == nil && out.AppImage == nil && out.Pacman == nil {
		return nil
	}
	return out
}

// windowsBundleOrNil translates bundle.windows, rebasing its paths, and drops it when it
// sets none of the keys Gouri translates, so a Tauri config with only (reported)
// untranslated Windows keys adds nothing to gouri.conf.json.
func (c translateContext) windowsBundleOrNil(w *core.WindowsBundleConfig) *core.WindowsBundleConfig {
	if w == nil {
		return nil
	}
	out := &core.WindowsBundleConfig{
		DigestAlgorithm: w.DigestAlgorithm, CertificateThumbprint: w.CertificateThumbprint,
		TimestampURL: w.TimestampURL, TSP: w.TSP,
		BundleVCRuntime:        w.BundleVCRuntime,
		MinimumWebview2Version: w.MinimumWebview2Version,
		AllowDowngrades:        w.AllowDowngrades,
	}
	if len(w.SignCommand) > 0 {
		out.SignCommand = w.SignCommand
		if dir := c.rebase("."); dir != "." {
			out.SignCommandDir = dir
		}
	}
	if m := w.WebviewInstallMode; m != nil {
		cp := *m
		cp.Source = ""
		if cp.Type == core.WebviewInstallFixedRuntime && cp.Path != "" {
			if src := c.rebase(strings.ReplaceAll(cp.Path, "\\", "/")); src != cp.Path {
				cp.Source = src
			}
		}
		out.WebviewInstallMode = &cp
	}
	if w.Wix != nil {
		x := *w.Wix
		for _, p := range []*string{&x.Template, &x.BannerPath, &x.DialogImagePath} {
			*p = c.rebase(*p)
		}
		if len(x.FragmentPaths) > 0 {
			x.FragmentPaths = c.rebaseList(x.FragmentPaths)
		}
		x.Language = x.Language.WithLocalePaths(c.rebase)
		if !reflect.ValueOf(x).IsZero() {
			out.Wix = &x
		}
	}
	if w.NSIS != nil {
		n := *w.NSIS
		for _, p := range []*string{&n.Template, &n.HeaderImage, &n.SidebarImage, &n.InstallerIcon, &n.UninstallerIcon, &n.UninstallerHeaderImage, &n.InstallerHooks} {
			*p = c.rebase(*p)
		}
		if len(n.CustomLanguageFiles) > 0 {
			n.CustomLanguageFiles = make(map[string]string, len(w.NSIS.CustomLanguageFiles))
			for lang, p := range w.NSIS.CustomLanguageFiles {
				n.CustomLanguageFiles[lang] = c.rebase(p)
			}
		}
		if !reflect.ValueOf(n).IsZero() {
			out.NSIS = &n
		}
	}
	if reflect.ValueOf(*out).IsZero() {
		return nil
	}
	return out
}
