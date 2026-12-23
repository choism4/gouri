// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-build 2.7.6, src/lib.rs.
// AndroidPackageEnv, AndroidPackageEnvDirectives, and IOSDeploymentTargetDirective
// are preserved verbatim from PR #169 (slice C1 mobile hooks).
// Note: static_vcruntime::metabuild() is provided by the external crate
// static_vcruntime 3.0 (no static_vcruntime.rs exists in tauri-build 2.7.6)
// and is recorded as DirectiveStaticVCRuntimeMetabuild.

package tauribuild

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// AndroidPackageEnv translates tauri-build 2.7.6 src/lib.rs:701-716.
// For each dot-separated segment of identifier:
// - The last segment becomes TAURI_ANDROID_PACKAGE_NAME_APP_NAME with '-' replaced by '_'.
// - Preceding segments replace '_' and '-' with "_1", joined with '_'.
// For a single-segment identifier, prefix is "".
func AndroidPackageEnv(identifier string) (prefix, appName string) {
	parts := strings.Split(identifier, ".")
	last := len(parts) - 1
	var b strings.Builder
	for i, w := range parts {
		if i == last {
			appName = strings.ReplaceAll(w, "-", "_")
		} else {
			r := strings.NewReplacer("_", "_1", "-", "_1").Replace(w)
			b.WriteString(r)
			b.WriteByte('_')
		}
	}
	res := b.String()
	if len(res) > 0 {
		res = res[:len(res)-1]
	}
	return res, appName
}

// AndroidPackageEnvDirectives returns the cargo:rustc-env lines emitted by
// tauri-build 2.7.6 src/lib.rs:706-716.
func AndroidPackageEnvDirectives(identifier string) []string {
	prefix, appName := AndroidPackageEnv(identifier)
	return []string{
		"cargo:rustc-env=TAURI_ANDROID_PACKAGE_NAME_APP_NAME=" + appName,
		"cargo:rustc-env=TAURI_ANDROID_PACKAGE_NAME_PREFIX=" + prefix,
	}
}

// IOSDeploymentTargetDirective translates tauri-build 2.7.6 src/lib.rs:799-804.
// When targetTriple contains "ios", returns cargo:rustc-env=IPHONEOS_DEPLOYMENT_TARGET=<version>.
// An empty version defaults to nothing (caller supplies config.bundle.ios.minimum_system_version,
// which defaults to "15.0" in tauri-utils 2.10.4 src/config.rs:698-700).
func IOSDeploymentTargetDirective(targetTriple, minSystemVersion string) (string, bool) {
	if !strings.Contains(targetTriple, "ios") {
		return "", false
	}
	return "cargo:rustc-env=IPHONEOS_DEPLOYMENT_TARGET=" + minSystemVersion, true
}

// DefaultAppManifestXML holds tauri-build 2.7.6 src/windows-app-manifest.xml verbatim.
//
//go:embed windows-app-manifest.xml
var DefaultAppManifestXML string

// WindowsAttributes configures Windows resource embedding and VC runtime linking.
type WindowsAttributes struct {
	windowIconPath  string
	hasWindowIcon   bool
	staticVCRuntime *bool
	appManifest     *string
	appendRCContent []string
}

// NewWindowsAttributes creates the default WindowsAttributes including DefaultAppManifestXML.
func NewWindowsAttributes() WindowsAttributes {
	m := DefaultAppManifestXML
	return WindowsAttributes{appManifest: &m}
}

// NewWindowsAttributesWithoutAppManifest creates WindowsAttributes with no default app manifest.
func NewWindowsAttributesWithoutAppManifest() WindowsAttributes {
	return WindowsAttributes{}
}

// WindowIconPath sets the .ico icon path for the Windows executable and default window icon.
func (w WindowsAttributes) WindowIconPath(path string) WindowsAttributes {
	w.windowIconPath = path
	w.hasWindowIcon = true
	return w
}

// StaticVCRuntime overrides build.windows.staticVCRuntime on Windows MSVC targets.
func (w WindowsAttributes) StaticVCRuntime(enabled bool) WindowsAttributes {
	w.staticVCRuntime = &enabled
	return w
}

// AppManifest sets the Windows application manifest XML string.
func (w WindowsAttributes) AppManifest(manifest string) WindowsAttributes {
	w.appManifest = &manifest
	return w
}

// AppendRCContent appends additional .rc content to the generated resource file on Windows.
func (w WindowsAttributes) AppendRCContent(content string) WindowsAttributes {
	w.appendRCContent = append(w.appendRCContent, content)
	return w
}

// Attributes configures TryBuild.
type Attributes struct {
	windowsAttributes       WindowsAttributes
	hasWindowsAttributes    bool
	capabilitiesPathPattern string
	hasCapabilitiesPattern  bool
	configPath              string
	hasConfigPath           bool
	codegen                 *CodegenContext
	inlinedPlugins          map[string]InlinedPlugin
	appManifest             AppManifest
}

// NewAttributes creates the default Attributes.
func NewAttributes() Attributes {
	return Attributes{
		windowsAttributes: NewWindowsAttributes(),
	}
}

func (a Attributes) effectiveWindowsAttributes() WindowsAttributes {
	if a.hasWindowsAttributes {
		return a.windowsAttributes
	}
	return NewWindowsAttributes()
}

// WindowsAttributes sets the Windows-specific options.
func (a Attributes) WindowsAttributes(w WindowsAttributes) Attributes {
	a.windowsAttributes = w
	a.hasWindowsAttributes = true
	return a
}

// CapabilitiesPathPattern overrides the glob pattern used to find capabilities.
func (a Attributes) CapabilitiesPathPattern(pattern string) Attributes {
	a.capabilitiesPathPattern = pattern
	a.hasCapabilitiesPattern = true
	return a
}

// Plugin registers an inlined plugin by name.
func (a Attributes) Plugin(name string, plugin InlinedPlugin) Attributes {
	if a.inlinedPlugins == nil {
		a.inlinedPlugins = make(map[string]InlinedPlugin)
	}
	a.inlinedPlugins[name] = plugin
	return a
}

// Plugins registers multiple inlined plugins.
func (a Attributes) Plugins(plugins map[string]InlinedPlugin) Attributes {
	if a.inlinedPlugins == nil {
		a.inlinedPlugins = make(map[string]InlinedPlugin, len(plugins))
	}
	for k, v := range plugins {
		a.inlinedPlugins[k] = v
	}
	return a
}

// ConfigPath sets the path to tauri.conf.json relative to the crate directory.
func (a Attributes) ConfigPath(configPath string) Attributes {
	a.configPath = configPath
	a.hasConfigPath = true
	return a
}

// AppManifest sets the application ACL manifest.
func (a Attributes) AppManifest(manifest AppManifest) Attributes {
	a.appManifest = manifest
	return a
}

// Codegen enables build-time context code generation (Cargo feature `codegen`).
func (a Attributes) Codegen(ctx CodegenContext) Attributes {
	c := ctx
	a.codegen = &c
	return a
}

// IsDev reports whether DEP_TAURI_DEV equals "true".
// Returns an error matching the upstream panic message if DEP_TAURI_DEV is unset.
func IsDev(env Env) (bool, error) {
	if env == nil {
		env = osEnv{}
	}
	v, ok := env.LookupEnv("DEP_TAURI_DEV")
	if !ok {
		return false, errors.New("missing `cargo:dev` instruction, please update tauri to latest")
	}
	return v == "true", nil
}

// Build translates tauri_build::build() using default Attributes.
// Unlike upstream, it returns the formatted error (including the unknown-field
// hint) instead of calling os.Exit(1).
func Build(deps Deps) (BuildResult, error) {
	res, err := TryBuild(NewAttributes(), deps)
	if err != nil {
		msg := err.Error()
		if strings.HasPrefix(msg, "unknown field") {
			return res, fmt.Errorf("%s\nfound an unknown configuration field. This usually means that you are using a CLI version that is newer than `tauri-build` and is incompatible. Please try updating the Rust crates by running `cargo update` in the Tauri app folder.", msg)
		}
		return res, err
	}
	return res, nil
}

// TryBuild translates tauri_build::try_build().
// Directives are returned in BuildResult.Directives in exact upstream order
// rather than printed to stdout. All filesystem writes are constrained to
// deps.WriteRoot (defaulting to OUT_DIR).
func TryBuild(attrs Attributes, deps Deps) (BuildResult, error) {
	var res BuildResult
	env := deps.env()

	res.addRerunIfEnvChanged("TAURI_CONFIG")

	targetOS, ok := env.LookupEnv("CARGO_CFG_TARGET_OS")
	if !ok {
		return res, errors.New("CARGO_CFG_TARGET_OS is not set")
	}
	mobile := targetOS == "ios" || targetOS == "android"
	cfgAlias("desktop", !mobile, &res)
	cfgAlias("mobile", mobile, &res)

	targetTriple, ok := env.LookupEnv("TARGET")
	if !ok {
		return res, errors.New("TARGET is not set")
	}
	target := tauriutils.TargetFromTriple(targetTriple)

	var configRoot string
	if attrs.hasConfigPath {
		parent, ok := rustParent(attrs.configPath)
		if !ok {
			return res, fmt.Errorf("`config_path` '%s' doesn't have a parent directory", attrs.configPath)
		}
		configRoot = parent
	} else {
		cwd, err := env.Getwd()
		if err != nil {
			return res, err
		}
		configRoot = cwd
	}

	rawConfig, configPaths, err := tauriutils.ReadFromWithFormats(target, configRoot, deps.configFormats())
	if err != nil {
		return res, err
	}
	for _, p := range configPaths {
		res.addRerunIfChanged(p)
	}

	jsonCodec, err := deps.requireJSON()
	if err != nil {
		return res, err
	}
	if envCfg, ok := env.LookupEnv("TAURI_CONFIG"); ok {
		mergeVal, err := jsonCodec.ParseValue(envCfg)
		if err != nil {
			return res, err
		}
		tauriutils.Merge(&rawConfig, mergeVal)
	}
	config, err := jsonCodec.DecodeConfig(rawConfig)
	if err != nil {
		return res, err
	}

	staticVCRuntime := shouldStaticLinkVCRuntime(config, attrs, env, &res)
	res.StaticVCRuntime = staticVCRuntime

	parts := strings.Split(config.Identifier, ".")
	androidPrefix, androidAppName := AndroidPackageEnv(config.Identifier)
	res.addRustcEnv("TAURI_ANDROID_PACKAGE_NAME_APP_NAME", androidAppName)
	res.addRustcEnv("TAURI_ANDROID_PACKAGE_NAME_PREFIX", androidPrefix)

	outDir, ok := env.LookupEnv("OUT_DIR")
	if !ok {
		return res, errors.New("OUT_DIR is not set")
	}
	writeRoot := deps.WriteRoot
	if writeRoot == "" {
		writeRoot = outDir
	}

	if projectDir, ok := env.LookupEnv("TAURI_ANDROID_PROJECT_PATH"); ok {
		gradleSettingsPath := osJoinPath(projectDir, "tauri.settings.gradle")
		appBuildGradlePath := osJoinPath(osJoinPath(projectDir, "app"), "tauri.build.gradle.kts")
		if _, err := ensureWithinRoot(writeRoot, gradleSettingsPath); err != nil {
			return res, fmt.Errorf("failed to resolve tauri.settings.gradle: %w", err)
		}
		if _, err := ensureWithinRoot(writeRoot, appBuildGradlePath); err != nil {
			return res, fmt.Errorf("failed to resolve tauri.build.gradle.kts: %w", err)
		}
		sortedEnv := append([]string(nil), env.ListEnv()...)
		sort.Strings(sortedEnv)
		dirs, err := GenerateGradleFiles(projectDir, sortedEnv)
		if err != nil {
			return res, err
		}
		for _, d := range dirs {
			path := strings.TrimPrefix(d, "cargo:rerun-if-changed=")
			res.addRerunIfChanged(path)
		}
		if config.Bundle.FileAssociations != nil && len(*config.Bundle.FileAssociations) > 0 {
			converted := convertFileAssociations(*config.Bundle.FileAssociations)
			if deps.MobileHooks != nil {
				if err := deps.MobileHooks.UpdateAndroidManifest("tauri-file-associations", "activity", generateFileAssociationIntentFilters(converted)); err != nil {
					return res, err
				}
			} else if err := UpdateAndroidManifestFileAssociations(env.LookupEnv, converted); err != nil {
				return res, err
			}
		}
	}

	dev, err := IsDev(env)
	if err != nil {
		return res, err
	}
	cfgAlias("dev", dev, &res)

	var manifest CargoManifest
	if deps.ManifestParser != nil {
		cargoTomlPath, err := filepath.EvalSymlinks("Cargo.toml")
		if err != nil {
			cargoTomlPath = "Cargo.toml"
			// Fall back to Abs error if file missing, matching Path::new("Cargo.toml").canonicalize()?.
			if _, statErr := os.Stat(cargoTomlPath); statErr != nil {
				return res, statErr
			}
			cargoTomlPath, err = filepath.Abs(cargoTomlPath)
			if err != nil {
				return res, err
			}
		}
		manifest, err = deps.ManifestParser.ParseManifest(cargoTomlPath)
		if err != nil {
			return res, err
		}
		if err := CheckManifest(config, &manifest); err != nil {
			return res, err
		}
	}

	if err := BuildACL(outDir, target, config, attrs, deps, &res); err != nil {
		return res, err
	}

	if deps.GlobalAPIScriptsSaver != nil {
		if err := deps.GlobalAPIScriptsSaver.SaveGlobalAPIScriptsPaths(outDir, nil); err != nil {
			return res, err
		}
	}

	res.addRustcEnv("TAURI_ENV_TARGET_TRIPLE", targetTriple)
	if res.EnvUpdates == nil {
		res.EnvUpdates = make(map[string]string)
	}
	res.EnvUpdates["TAURI_ENV_TARGET_TRIPLE"] = targetTriple
	if err := env.SetEnv("TAURI_ENV_TARGET_TRIPLE", targetTriple); err != nil {
		return res, err
	}

	targetDir, ok := targetDirFromOutDir(outDir)
	if !ok {
		return res, fmt.Errorf("failed to resolve the target directory from %q", outDir)
	}

	if config.Bundle.ExternalBin != nil && len(*config.Bundle.ExternalBin) > 0 {
		if deps.ResourceResolver == nil {
			return res, errors.New("ResourceResolver is not configured for bundle.externalBin")
		}
		if _, err := ensureWithinRoot(writeRoot, targetDir); err != nil {
			return res, err
		}
		var pkgName *string
		if manifest.HasPackage {
			name := manifest.PackageName
			pkgName = &name
		}
		binPatterns := deps.ResourceResolver.ExternalBinaries(*config.Bundle.ExternalBin, targetTriple, target)
		resolved, err := deps.ResourceResolver.ResolvePaths(binPatterns, true)
		if err != nil {
			return res, err
		}
		if err := copyBinaries(resolved, targetTriple, targetDir, pkgName, writeRoot, &res); err != nil {
			return res, err
		}
	}

	var resources tauriutils.BundleResources
	if config.Bundle.Resources != nil {
		resources.IsMap = config.Bundle.Resources.IsMap
		if config.Bundle.Resources.IsMap {
			resources.Map = make(map[string]string, len(config.Bundle.Resources.Map))
			for k, v := range config.Bundle.Resources.Map {
				resources.Map[k] = v
			}
		} else {
			resources.List = append([]string(nil), config.Bundle.Resources.List...)
		}
	}
	if strings.Contains(targetTriple, "windows") && config.Bundle.Windows.WebviewInstallMode.Type == "fixedRuntime" {
		resources.Push(config.Bundle.Windows.WebviewInstallMode.Path)
	}
	hasResources := (resources.IsMap && len(resources.Map) > 0) || (!resources.IsMap && len(resources.List) > 0)
	if hasResources {
		if deps.ResourceResolver == nil {
			return res, errors.New("ResourceResolver is not configured for bundle.resources")
		}
		if _, err := ensureWithinRoot(writeRoot, targetDir); err != nil {
			return res, err
		}
		var resolved ResolvedResources
		if resources.IsMap {
			resolved, err = deps.ResourceResolver.ResolveMap(resources.Map, true)
		} else {
			resolved, err = deps.ResourceResolver.ResolvePaths(resources.List, true)
		}
		if err != nil {
			return res, err
		}
		if err := copyResources(resolved, targetDir, writeRoot, &res); err != nil {
			return res, err
		}
	}

	if strings.Contains(targetTriple, "darwin") {
		if config.Bundle.MacOS.Frameworks != nil && len(*config.Bundle.MacOS.Frameworks) > 0 {
			frameworksDir := filepath.Join(filepath.Dir(targetDir), "Frameworks")
			if _, err := ensureWithinRoot(writeRoot, frameworksDir); err != nil {
				return res, err
			}
			_ = os.RemoveAll(frameworksDir)
			if err := copyFrameworks(frameworksDir, *config.Bundle.MacOS.Frameworks, writeRoot, deps); err != nil {
				return res, err
			}
			res.addRustcLinkArg("-Wl,-rpath,@executable_path/../Frameworks")
		}

		if !dev && config.Bundle.MacOS.MinimumSystemVersion != nil {
			res.addRustcEnv("MACOSX_DEPLOYMENT_TARGET", *config.Bundle.MacOS.MinimumSystemVersion)
		}
	}

	if _, ok := IOSDeploymentTargetDirective(targetTriple, config.Bundle.Ios.MinimumSystemVersion); ok {
		res.addRustcEnv("IPHONEOS_DEPLOYMENT_TARGET", config.Bundle.Ios.MinimumSystemVersion)
	}

	if strings.Contains(targetTriple, "windows") {
		winAttrs := attrs.effectiveWindowsAttributes()
		var windowIconPath string
		if winAttrs.hasWindowIcon {
			windowIconPath = winAttrs.windowIconPath
		} else {
			iconRel := "icons/icon.ico"
			for _, i := range config.Bundle.Icon {
				if strings.HasSuffix(i, ".ico") {
					iconRel = i
					break
				}
			}
			windowIconPath = filepath.Join(configRoot, iconRel)
		}

		if deps.WindowsResource == nil {
			return res, errors.New("WindowsResourceCompiler is not configured for Windows target")
		}
		winRes := deps.WindowsResource()
		if winAttrs.appManifest != nil {
			winRes.SetManifest(*winAttrs.appManifest)
		}
		for _, content := range winAttrs.appendRCContent {
			winRes.AppendRCContent(content)
		}
		if config.Version != nil {
			if ver, ok := parseSemverToWinres(*config.Version); ok {
				winRes.SetVersionInfo(VersionInfoFileVersion, ver)
				winRes.SetVersionInfo(VersionInfoProductVersion, ver)
				winRes.Set("FileVersion", *config.Version)
				winRes.Set("ProductVersion", *config.Version)
			}
		}
		if config.ProductName != nil {
			winRes.Set("ProductName", *config.ProductName)
		}
		var companyName string
		if config.Bundle.Publisher != nil {
			companyName = *config.Bundle.Publisher
		} else if len(parts) >= 2 {
			companyName = parts[1]
		} else {
			companyName = config.Identifier
		}
		winRes.Set("CompanyName", companyName)

		var fileDescription string
		hasDesc := false
		if config.ProductName != nil {
			fileDescription = *config.ProductName
			hasDesc = true
		} else if manifest.HasPackage {
			fileDescription = manifest.PackageName
			hasDesc = true
		} else if pkgEnv, ok := env.LookupEnv("CARGO_PKG_NAME"); ok {
			fileDescription = pkgEnv
			hasDesc = true
		}
		if !hasDesc {
			return res, errors.New("missing FileDescription: none of config.productName, manifest.package.name, or CARGO_PKG_NAME is set")
		}
		winRes.Set("FileDescription", fileDescription)

		if config.Bundle.Copyright != nil {
			winRes.Set("LegalCopyright", *config.Bundle.Copyright)
		}

		if pathExists(windowIconPath) {
			winRes.SetIconWithID(windowIconPath, strconv.FormatUint(uint64(tauriutils.WindowsAppIconResourceID), 10))
		} else {
			return res, fmt.Errorf("`%s` not found; required for generating a Windows Resource file during tauri-build", windowIconPath)
		}

		if err := winRes.Compile(); err != nil {
			return res, fmt.Errorf("failed to compile `%s` into a Windows Resource file during tauri-build: %w", windowIconPath, err)
		}

		targetEnv, ok := env.LookupEnv("CARGO_CFG_TARGET_ENV")
		if !ok {
			return res, errors.New("CARGO_CFG_TARGET_ENV is not set")
		}
		switch targetEnv {
		case "gnu":
			archEnv, ok := env.LookupEnv("CARGO_CFG_TARGET_ARCH")
			if !ok {
				return res, errors.New("CARGO_CFG_TARGET_ARCH is not set")
			}
			var targetArch string
			switch archEnv {
			case "x86_64":
				targetArch = "x64"
			case "x86":
				targetArch = "x86"
			case "aarch64":
				targetArch = "arm64"
			}
			if targetArch != "" {
				buildDir := filepath.Join(targetDir, "build")
				wv2Dir := filepath.Join(buildDir, "webview2-com-sys")
				newLayout := pathExists(wv2Dir)
				if newLayout {
					buildDir = wv2Dir
				}
				entries, err := os.ReadDir(buildDir)
				if err != nil {
					return res, err
				}
				for _, entry := range entries {
					p := filepath.Join(buildDir, entry.Name())
					loader := filepath.Join(p, "out", targetArch, "WebView2Loader.dll")
					if pathExists(loader) && (newLayout || strings.Contains(p, "webview2-com-sys")) {
						dest := filepath.Join(targetDir, "WebView2Loader.dll")
						if _, err := ensureWithinRoot(writeRoot, dest); err != nil {
							return res, err
						}
						if err := copyFileRaw(loader, dest); err != nil {
							return res, err
						}
						break
					}
				}
			}
		case "msvc":
			if staticVCRuntime {
				res.addStaticVCRuntimeMetabuild()
			}
		}
	}

	if attrs.codegen != nil {
		cg := *attrs.codegen
		if !cg.hasCfgPath && attrs.hasConfigPath {
			cg.configPath = attrs.configPath
			cg.hasCfgPath = true
		}
		if _, err := cg.tryBuild(deps, &res); err != nil {
			return res, err
		}
	}

	return res, nil
}

func cfgAlias(alias string, hasFeature bool, res *BuildResult) {
	res.addRustcCheckCfg(alias)
	if hasFeature {
		res.addRustcCfg(alias)
	}
}

func copyFile(from, to, writeRoot string) error {
	info, err := os.Stat(from)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%q does not exist", from)
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a file", from)
	}
	safeTo, err := ensureWithinRoot(writeRoot, to)
	if err != nil {
		return err
	}
	destDir := filepath.Dir(safeTo)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	return copyFileRaw(from, safeTo)
}

func copyFileRaw(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	return dst.Close()
}

func copyBinaries(binaries ResolvedResources, targetTriple, targetDir string, packageName *string, writeRoot string, res *BuildResult) error {
	suffix := "-" + targetTriple
	for _, entry := range binaries.Entries {
		src := entry.SourcePath
		res.addRerunIfChanged(src)
		fileName := strings.ReplaceAll(filepath.Base(src), suffix, "")
		if packageName != nil && *packageName == fileName {
			return fmt.Errorf("Cannot define a sidecar with the same name as the Cargo package name `%s`. Please change the sidecar name in the filesystem and the Tauri configuration.", fileName)
		}
		dest := filepath.Join(targetDir, fileName)
		safeDest, err := ensureWithinRoot(writeRoot, dest)
		if err != nil {
			return err
		}
		if pathExists(safeDest) {
			if err := os.Remove(safeDest); err != nil {
				return err
			}
		}
		if err := copyFile(src, safeDest, writeRoot); err != nil {
			return err
		}
	}
	return nil
}

func copyResources(resources ResolvedResources, targetDir, writeRoot string, res *BuildResult) error {
	canonDir, err := filepath.EvalSymlinks(targetDir)
	if err != nil {
		return err
	}
	for _, entry := range resources.Entries {
		src, err := filepath.EvalSymlinks(entry.SourcePath)
		if err != nil {
			return err
		}
		target := filepath.Join(canonDir, entry.TargetPath)
		if src != target {
			if err := copyFile(src, target, writeRoot); err != nil {
				return err
			}
		}
	}
	for _, p := range resources.RerunIfChanged {
		res.addRerunIfChanged(p)
	}
	return nil
}

func copyDir(from, to, writeRoot string) error {
	safeTo, err := ensureWithinRoot(writeRoot, to)
	if err != nil {
		return err
	}
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		destPath := filepath.Join(safeTo, rel)
		if _, err := ensureWithinRoot(writeRoot, destPath); err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, destPath)
		}
		if d.IsDir() {
			return os.Mkdir(destPath, 0o755)
		}
		return copyFileRaw(path, destPath)
	})
}

func copyFrameworkFrom(srcDir, framework, destDir, writeRoot string) (bool, error) {
	srcName := framework + ".framework"
	srcPath := filepath.Join(srcDir, srcName)
	if pathExists(srcPath) {
		if err := copyDir(srcPath, filepath.Join(destDir, srcName), writeRoot); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func copyFrameworks(destDir string, frameworks []string, writeRoot string, deps Deps) error {
	safeDest, err := ensureWithinRoot(writeRoot, destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(safeDest, 0o755); err != nil {
		return fmt.Errorf("Failed to create frameworks output directory at %q: %w", safeDest, err)
	}
	homeDir := deps.HomeDir
	if homeDir == "" && !deps.DisableSystemFrameworks {
		homeDir, _ = os.UserHomeDir()
	}
	systemRoots := deps.FrameworkSearchRoots
	if len(systemRoots) == 0 && !deps.DisableSystemFrameworks {
		systemRoots = []string{"/Library/Frameworks/", "/Network/Library/Frameworks/"}
	}

	for _, framework := range frameworks {
		switch {
		case strings.HasSuffix(framework, ".framework"):
			srcName := filepath.Base(framework)
			if err := copyDir(framework, filepath.Join(safeDest, srcName), writeRoot); err != nil {
				return err
			}
		case strings.HasSuffix(framework, ".dylib"):
			if !pathExists(framework) {
				return fmt.Errorf("Library not found: %s", framework)
			}
			srcName := filepath.Base(framework)
			if err := copyFile(framework, filepath.Join(safeDest, srcName), writeRoot); err != nil {
				return err
			}
		case strings.Contains(framework, "/"):
			return fmt.Errorf("Framework path should have .framework extension: %s", framework)
		default:
			copied := false
			if homeDir != "" {
				ok, err := copyFrameworkFrom(filepath.Join(homeDir, "Library", "Frameworks"), framework, safeDest, writeRoot)
				if err != nil {
					return err
				}
				copied = ok
			}
			if !copied {
				for _, root := range systemRoots {
					ok, err := copyFrameworkFrom(root, framework, safeDest, writeRoot)
					if err != nil {
						return err
					}
					if ok {
						break
					}
				}
			}
		}
	}
	return nil
}

// targetDirFromOutDir mirrors src/lib.rs target_dir_from_out_dir.
// Works for both POSIX and Windows separators regardless of host OS.
func targetDirFromOutDir(outDir string) (string, bool) {
	sep := byte(0)
	if strings.Contains(outDir, `\`) && !strings.Contains(outDir, "/") {
		sep = '\\'
	} else if strings.Contains(outDir, "/") && !strings.Contains(outDir, `\`) {
		sep = '/'
	}
	if sep != 0 {
		s := string(sep)
		cur := strings.TrimRight(outDir, s)
		for cur != "" {
			idx := strings.LastIndexByte(cur, sep)
			var base, parent string
			if idx < 0 {
				base = cur
				parent = ""
			} else {
				base = cur[idx+1:]
				parent = cur[:idx]
			}
			if base == "build" {
				if parent == "" {
					return "", false
				}
				return parent, true
			}
			if idx < 0 {
				return "", false
			}
			cur = parent
		}
		return "", false
	}

	cur := filepath.Clean(outDir)
	for {
		if filepath.Base(cur) == "build" {
			parent := filepath.Dir(cur)
			if parent == cur {
				return "", false
			}
			return parent, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		cur = parent
	}
}

// rustParent mirrors std::path::Path::parent() for config_path validation:
// "tauri.conf.json" -> ("", true); "/" or "" -> ("", false); "dir/tauri.conf.json" -> ("dir", true).
func rustParent(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	clean := strings.TrimRight(p, `/\`)
	if clean == "" {
		return "", false
	}
	idx := strings.LastIndexAny(clean, `/\`)
	if idx < 0 {
		return "", true
	}
	if idx == 0 {
		return clean[:1], true
	}
	return clean[:idx], true
}

func toWinresVersion(major, minor, patch uint64, build string) uint64 {
	b, err := strconv.ParseUint(build, 10, 16)
	if err != nil {
		b = 0
	}
	return (major << 48) | (minor << 32) | (patch << 16) | b
}

// parseSemverToWinres parses a SemVer 2.0.0 string (matching semver::Version::parse)
// and packs it with toWinresVersion.
func parseSemverToWinres(s string) (uint64, bool) {
	mainPart := s
	var build string
	if idx := strings.IndexByte(mainPart, '+'); idx >= 0 {
		build = mainPart[idx+1:]
		mainPart = mainPart[:idx]
		if build == "" {
			return 0, false
		}
		for _, seg := range strings.Split(build, ".") {
			if seg == "" || !isSemverIdent(seg) {
				return 0, false
			}
		}
	}
	if idx := strings.IndexByte(mainPart, '-'); idx >= 0 {
		pre := mainPart[idx+1:]
		mainPart = mainPart[:idx]
		if pre == "" {
			return 0, false
		}
		for _, seg := range strings.Split(pre, ".") {
			if seg == "" || !isSemverIdent(seg) {
				return 0, false
			}
			if allASCIIDigits(seg) && len(seg) > 1 && seg[0] == '0' {
				return 0, false
			}
		}
	}
	nums := strings.Split(mainPart, ".")
	if len(nums) != 3 {
		return 0, false
	}
	var parsed [3]uint64
	for i, n := range nums {
		if n == "" || !allASCIIDigits(n) || (len(n) > 1 && n[0] == '0') {
			return 0, false
		}
		v, err := strconv.ParseUint(n, 10, 64)
		if err != nil {
			return 0, false
		}
		parsed[i] = v
	}
	return toWinresVersion(parsed[0], parsed[1], parsed[2], build), true
}

func isSemverIdent(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func allASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

func shouldStaticLinkVCRuntime(config tauriutils.Config, attrs Attributes, env Env, res *BuildResult) bool {
	if value, ok := env.LookupEnv("STATIC_VCRUNTIME"); ok {
		res.addWarning("STATIC_VCRUNTIME is deprecated; use build.windows.staticVCRuntime in tauri.conf.json or tauri_build::WindowsAttributes::static_vc_runtime instead.")
		return value != "false"
	}
	winAttrs := attrs.effectiveWindowsAttributes()
	if winAttrs.staticVCRuntime != nil {
		return *winAttrs.staticVCRuntime
	}
	return config.Build.Windows.StaticVCRuntime
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func convertFileAssociations(src []tauriutils.FileAssociation) []FileAssociation {
	out := make([]FileAssociation, len(src))
	for i, a := range src {
		ex := make([]string, len(a.Ext))
		for j, e := range a.Ext {
			ex[j] = string(e)
		}
		var acts *[]AndroidIntentAction
		if a.AndroidIntentActionFilters != nil {
			list := make([]AndroidIntentAction, len(*a.AndroidIntentActionFilters))
			for j, act := range *a.AndroidIntentActionFilters {
				switch act {
				case tauriutils.AndroidIntentActionSend:
					list[j] = IntentActionSend
				case tauriutils.AndroidIntentActionSendMultiple:
					list[j] = IntentActionSendMultiple
				case tauriutils.AndroidIntentActionView:
					list[j] = IntentActionView
				default:
					list[j] = AndroidIntentAction(-1)
				}
			}
			acts = &list
		}
		out[i] = FileAssociation{
			Ext:                        ex,
			MimeType:                   a.MimeType,
			AndroidIntentActionFilters: acts,
		}
	}
	return out
}
