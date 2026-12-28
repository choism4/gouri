// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/path/mod.rs.
// Also includes resource_dir_from rules from tauri-utils 2.10.4, src/platform.rs.

// Package path implements Tauri's BaseDirectory enum, SafePathBuf, PathResolver,
// dirs 7.0.0 / dirs-sys 0.5.0 platform resolution, and path plugin commands.
package path

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/serdejson"
)

// Exact error texts mirroring tauri 2.12.7 src/error.rs.
var (
	ErrNoParent     = errors.New("path does not have a parent")
	ErrNoExtension  = errors.New("path does not have an extension")
	ErrNoBasename   = errors.New("path does not have a basename")
	ErrUnknownPath  = errors.New("unknown path")
	ErrPathTraverse = errors.New("cannot traverse directory, rewrite the path without the use of `../`")
)

// CurrentDirError mirrors tauri::Error::CurrentDir.
type CurrentDirError struct{ Err error }

func (e *CurrentDirError) Error() string { return fmt.Sprintf("failed to read current dir: %v", e.Err) }
func (e *CurrentDirError) Unwrap() error { return e.Err }

// InvalidAppDirectoriesOverrideError mirrors tauri::Error::InvalidAppDirectoriesOverride.
type InvalidAppDirectoriesOverrideError struct {
	Path   string
	Reason string
}

func (e *InvalidAppDirectoriesOverrideError) Error() string {
	return fmt.Sprintf("invalid `app > appDirectoriesOverride` path `%s`: %s", e.Path, e.Reason)
}

// SafePathBuf mirrors tauri::path::SafePathBuf.
type SafePathBuf struct {
	path string
}

// NewSafePathBuf validates that p contains no `..` parent-dir component for runtime.GOOS.
func NewSafePathBuf(p string) (SafePathBuf, error) {
	return NewSafePathBufForOS(p, runtime.GOOS)
}

// NewSafePathBufForOS validates that p contains no `..` parent-dir component
// using Rust path component rules for the specified OS.
func NewSafePathBufForOS(p, goos string) (SafePathBuf, error) {
	if hasParentDirComponent(p, goos) {
		return SafePathBuf{}, ErrPathTraverse
	}
	return SafePathBuf{path: p}, nil
}

// String returns the validated path string.
func (s SafePathBuf) String() string { return s.path }

// MarshalJSON encodes SafePathBuf as a JSON string.
func (s SafePathBuf) MarshalJSON() ([]byte, error) { return json.Marshal(s.path) }

// UnmarshalJSON decodes a JSON string into SafePathBuf, rejecting `..` traversal.
func (s *SafePathBuf) UnmarshalJSON(data []byte) error {
	val, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	raw, err := serdejson.String(val)
	if err != nil {
		return err
	}
	validated, err := NewSafePathBuf(raw)
	if err != nil {
		return err
	}
	*s = validated
	return nil
}

func hasParentDirComponent(p, goos string) bool {
	it := rustSystem(goos).Components(p)
	for {
		c, ok := it.Next()
		if !ok {
			return false
		}
		if c.Kind == rustpath.ParentDir {
			return true
		}
	}
}

// BaseDirectory mirrors tauri::path::BaseDirectory (repr(u16), values 1..23).
type BaseDirectory uint16

const (
	BaseDirectoryAudio        BaseDirectory = 1
	BaseDirectoryCache        BaseDirectory = 2
	BaseDirectoryConfig       BaseDirectory = 3
	BaseDirectoryData         BaseDirectory = 4
	BaseDirectoryLocalData    BaseDirectory = 5
	BaseDirectoryDocument     BaseDirectory = 6
	BaseDirectoryDownload     BaseDirectory = 7
	BaseDirectoryPicture      BaseDirectory = 8
	BaseDirectoryPublic       BaseDirectory = 9
	BaseDirectoryVideo        BaseDirectory = 10
	BaseDirectoryResource     BaseDirectory = 11
	BaseDirectoryTemp         BaseDirectory = 12
	BaseDirectoryAppConfig    BaseDirectory = 13
	BaseDirectoryAppData      BaseDirectory = 14
	BaseDirectoryAppLocalData BaseDirectory = 15
	BaseDirectoryAppCache     BaseDirectory = 16
	BaseDirectoryAppLog       BaseDirectory = 17
	BaseDirectoryDesktop      BaseDirectory = 18
	BaseDirectoryExecutable   BaseDirectory = 19
	BaseDirectoryFont         BaseDirectory = 20
	BaseDirectoryHome         BaseDirectory = 21
	BaseDirectoryRuntime      BaseDirectory = 22
	BaseDirectoryTemplate     BaseDirectory = 23
)

// Validate applies the serde_repr variant set for this target.
func (b BaseDirectory) Validate(goos string) error {
	if b >= BaseDirectoryAudio && b <= BaseDirectoryTemplate && (goos != "android" || b <= BaseDirectoryAppLog || b == BaseDirectoryHome) {
		return nil
	}
	expected := "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23"
	if goos == "android" {
		expected = "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"
	}

	return fmt.Errorf("invalid value: %d, expected one of: %s", b, expected)
}

// Variable mirrors BaseDirectory::variable.
func (b BaseDirectory) Variable() string {
	switch b {
	case BaseDirectoryAudio:
		return "$AUDIO"
	case BaseDirectoryCache:
		return "$CACHE"
	case BaseDirectoryConfig:
		return "$CONFIG"
	case BaseDirectoryData:
		return "$DATA"
	case BaseDirectoryLocalData:
		return "$LOCALDATA"
	case BaseDirectoryDocument:
		return "$DOCUMENT"
	case BaseDirectoryDownload:
		return "$DOWNLOAD"
	case BaseDirectoryPicture:
		return "$PICTURE"
	case BaseDirectoryPublic:
		return "$PUBLIC"
	case BaseDirectoryVideo:
		return "$VIDEO"
	case BaseDirectoryResource:
		return "$RESOURCE"
	case BaseDirectoryTemp:
		return "$TEMP"
	case BaseDirectoryAppConfig:
		return "$APPCONFIG"
	case BaseDirectoryAppData:
		return "$APPDATA"
	case BaseDirectoryAppLocalData:
		return "$APPLOCALDATA"
	case BaseDirectoryAppCache:
		return "$APPCACHE"
	case BaseDirectoryAppLog:
		return "$APPLOG"
	case BaseDirectoryDesktop:
		return "$DESKTOP"
	case BaseDirectoryExecutable:
		return "$EXE"
	case BaseDirectoryFont:
		return "$FONT"
	case BaseDirectoryHome:
		return "$HOME"
	case BaseDirectoryRuntime:
		return "$RUNTIME"
	case BaseDirectoryTemplate:
		return "$TEMPLATE"
	default:
		return ""
	}
}

// BaseDirectoryFromVariable mirrors BaseDirectory::from_variable.
func BaseDirectoryFromVariable(variable, goos string) (BaseDirectory, bool) {
	if goos == "android" {
		switch variable {
		case "$DESKTOP", "$EXE", "$FONT", "$RUNTIME", "$TEMPLATE":
			return 0, false
		}
	}
	switch variable {
	case "$AUDIO":
		return BaseDirectoryAudio, true
	case "$CACHE":
		return BaseDirectoryCache, true
	case "$CONFIG":
		return BaseDirectoryConfig, true
	case "$DATA":
		return BaseDirectoryData, true
	case "$LOCALDATA":
		return BaseDirectoryLocalData, true
	case "$DOCUMENT":
		return BaseDirectoryDocument, true
	case "$DOWNLOAD":
		return BaseDirectoryDownload, true
	case "$PICTURE":
		return BaseDirectoryPicture, true
	case "$PUBLIC":
		return BaseDirectoryPublic, true
	case "$VIDEO":
		return BaseDirectoryVideo, true
	case "$RESOURCE":
		return BaseDirectoryResource, true
	case "$TEMP":
		return BaseDirectoryTemp, true
	case "$APPCONFIG":
		return BaseDirectoryAppConfig, true
	case "$APPDATA":
		return BaseDirectoryAppData, true
	case "$APPLOCALDATA":
		return BaseDirectoryAppLocalData, true
	case "$APPCACHE":
		return BaseDirectoryAppCache, true
	case "$APPLOG":
		return BaseDirectoryAppLog, true
	case "$HOME":
		return BaseDirectoryHome, true
	case "$DESKTOP":
		return BaseDirectoryDesktop, true
	case "$EXE":
		return BaseDirectoryExecutable, true
	case "$FONT":
		return BaseDirectoryFont, true
	case "$RUNTIME":
		return BaseDirectoryRuntime, true
	case "$TEMPLATE":
		return BaseDirectoryTemplate, true
	default:
		return 0, false
	}
}

// AppDirectory mirrors tauri::path::AppDirectory.
type AppDirectory int

const (
	AppDirectoryConfig AppDirectory = iota
	AppDirectoryData
	AppDirectoryLocalData
	AppDirectoryCache
	AppDirectoryLog
)

func (d AppDirectory) rootOverrideSubdirectory() string {
	switch d {
	case AppDirectoryCache:
		return "caches"
	case AppDirectoryLog:
		return "logs"
	default:
		return ""
	}
}

// AppDirectoryOverrides mirrors tauri_utils::config::AppDirectoryOverrides.
type AppDirectoryOverrides struct {
	Config    *string `json:"config,omitempty"`
	Data      *string `json:"data,omitempty"`
	LocalData *string `json:"localData,omitempty"`
	Cache     *string `json:"cache,omitempty"`
	Log       *string `json:"log,omitempty"`
}

// AppDirectoriesOverride mirrors tauri_utils::config::AppDirectoriesOverride.
type AppDirectoriesOverride struct {
	Root        *string
	Directories *AppDirectoryOverrides
}

// Resolve mirrors PathResolver::resolve.
func (r *PathResolver) Resolve(p string, base BaseDirectory) (string, error) {
	return r.resolvePath(base, p, true)
}

// Parse mirrors PathResolver::parse: resolves a leading BaseDirectory $VARIABLE
// if present and drops all `..` components.
func (r *PathResolver) Parse(p string) (string, error) {
	goos := r.effectiveGOOS()
	sys := rustSystem(goos)
	comps := allComponents(sys, p)
	out := ""
	if len(comps) > 0 {
		first := comps[0]
		if first.Kind == rustpath.Normal {
			if base, ok := BaseDirectoryFromVariable(first.Text, goos); ok {
				resolved, err := r.resolvePath(base, "", false)
				if err != nil {
					return "", err
				}
				out = resolved
			} else {
				out = first.Text
			}
		} else {
			out = first.Text
		}
		for _, c := range comps[1:] {
			if c.Kind == rustpath.ParentDir {
				continue
			}
			sys.Push(&out, c.Text)
		}
	}
	return out, nil
}

func (r *PathResolver) resolvePath(dir BaseDirectory, rel string, hasPath bool) (string, error) {
	var (
		base string
		err  error
	)
	switch dir {
	case BaseDirectoryAudio:
		base, err = r.AudioDir()
	case BaseDirectoryCache:
		base, err = r.CacheDir()
	case BaseDirectoryConfig:
		base, err = r.ConfigDir()
	case BaseDirectoryData:
		base, err = r.DataDir()
	case BaseDirectoryLocalData:
		base, err = r.LocalDataDir()
	case BaseDirectoryDocument:
		base, err = r.DocumentDir()
	case BaseDirectoryDownload:
		base, err = r.DownloadDir()
	case BaseDirectoryPicture:
		base, err = r.PictureDir()
	case BaseDirectoryPublic:
		base, err = r.PublicDir()
	case BaseDirectoryVideo:
		base, err = r.VideoDir()
	case BaseDirectoryResource:
		base, err = r.ResourceDir()
	case BaseDirectoryTemp:
		base, err = r.TempDir()
	case BaseDirectoryAppConfig:
		base, err = r.AppConfigDir()
	case BaseDirectoryAppData:
		base, err = r.AppDataDir()
	case BaseDirectoryAppLocalData:
		base, err = r.AppLocalDataDir()
	case BaseDirectoryAppCache:
		base, err = r.AppCacheDir()
	case BaseDirectoryAppLog:
		base, err = r.AppLogDir()
	case BaseDirectoryHome:
		base, err = r.HomeDir()
	case BaseDirectoryDesktop:
		base, err = r.DesktopDir()
	case BaseDirectoryExecutable:
		base, err = r.ExecutableDir()
	case BaseDirectoryFont:
		base, err = r.FontDir()
	case BaseDirectoryRuntime:
		base, err = r.RuntimeDir()
	case BaseDirectoryTemplate:
		base, err = r.TemplateDir()
	default:
		return "", ErrUnknownPath
	}
	if err != nil {
		return "", err
	}
	if !hasPath {
		return base, nil
	}
	goos := r.effectiveGOOS()
	sys := rustSystem(goos)
	if dir == BaseDirectoryResource {
		// Mirror bundler resource injection mapping in path/mod.rs:348-360.
		resPath := ""
		for _, c := range allComponents(sys, rel) {
			switch c.Kind {
			case rustpath.PrefixComponent, rustpath.CurDir:
			case rustpath.RootDir:
				sys.Push(&resPath, "_root_")
			case rustpath.ParentDir:
				sys.Push(&resPath, "_up_")
			case rustpath.Normal:
				sys.Push(&resPath, c.Text)
			}
		}
		return sys.Join(base, resPath), nil
	}
	return sys.Join(base, rel), nil
}

func (r *PathResolver) appDir(dir AppDirectory, def func() (string, error)) (string, error) {
	ovr, ok, err := r.appDirectoryOverride(dir)
	if err != nil {
		return "", err
	}
	if ok {
		return ovr, nil
	}
	return def()
}

func (r *PathResolver) appDirectoryOverride(dir AppDirectory) (string, bool, error) {
	if r.Override == nil {
		return "", false, nil
	}
	var (
		raw string
		sub string
	)
	if r.Override.Root != nil {
		raw = *r.Override.Root
		sub = dir.rootOverrideSubdirectory()
	} else if r.Override.Directories != nil {
		var p *string
		switch dir {
		case AppDirectoryConfig:
			p = r.Override.Directories.Config
		case AppDirectoryData:
			p = r.Override.Directories.Data
		case AppDirectoryLocalData:
			p = r.Override.Directories.LocalData
		case AppDirectoryCache:
			p = r.Override.Directories.Cache
		case AppDirectoryLog:
			p = r.Override.Directories.Log
		}
		if p == nil {
			return "", false, nil
		}
		raw = *p
	} else {
		return "", false, nil
	}
	resolved, err := r.resolveOverridePath(raw)
	if err != nil {
		return "", false, err
	}
	if sub != "" {
		resolved = rustPathPush(resolved, sub, r.effectiveGOOS())
	}
	return resolved, true, nil
}

func (r *PathResolver) resolveOverridePath(p string) (string, error) {
	goos := r.effectiveGOOS()
	sys := rustSystem(goos)
	comps := allComponents(sys, p)
	if len(comps) > 0 && comps[0].Kind == rustpath.Normal && strings.HasPrefix(comps[0].Text, "$") {
		variable := comps[0].Text
		base, ok := BaseDirectoryFromVariable(variable, goos)
		if !ok {
			return "", &InvalidAppDirectoriesOverrideError{
				Path:   p,
				Reason: fmt.Sprintf("unknown base directory variable `%s`", variable),
			}
		}
		switch base {
		case BaseDirectoryAppConfig, BaseDirectoryAppData, BaseDirectoryAppLocalData, BaseDirectoryAppCache, BaseDirectoryAppLog:
			return "", &InvalidAppDirectoriesOverrideError{
				Path:   p,
				Reason: fmt.Sprintf("`%s` refers to an app directory, which is what is being overridden", variable),
			}
		}
		rest := joinComponentTexts(comps[1:], sys)
		resolved, err := r.Resolve(rest, base)
		if err != nil {
			return "", err
		}
		return normalizeKeepParent(resolved, goos), nil
	}
	if sys.IsAbsolute(p) {
		return normalizeKeepParent(p, goos), nil
	}
	if sys.HasRoot(p) || (len(comps) > 0 && comps[0].Kind == rustpath.PrefixComponent) {
		return "", &InvalidAppDirectoriesOverrideError{
			Path:   p,
			Reason: "root-relative and drive-relative paths are not supported",
		}
	}
	if goos == "android" || goos == "ios" {
		return "", &InvalidAppDirectoriesOverrideError{
			Path:   p,
			Reason: "relative paths are not supported on Android and iOS, use a base directory variable or an absolute path",
		}
	}
	binDir, err := r.AppBinaryDir()
	if err != nil {
		return "", err
	}
	return normalizeKeepParent(sys.Join(binDir, p), goos), nil
}

// ResourceDirFrom mirrors tauri-utils 2.10.4 src/platform.rs::resource_dir_from.
//
// Parameters:
//   - exe: path to the running executable
//   - packageName: package_info.name (product name)
//   - appDirEnv: optional APPDIR environment variable (AppImage)
//   - goos: target OS ("linux", "darwin", "windows", "ios", "android")
//   - isCargoOutDir: optional callback deciding whether exeDir is a Cargo output dir;
//     when nil, checks `<exeDir>/.cargo-lock` on disk (matching non-test upstream).
//   - canonicalize: optional callback for symlink/existence resolution (defaults to
//     filepath.EvalSymlinks + os.Stat).
func ResourceDirFrom(
	exe, packageName, appDirEnv, goos string,
	isCargoOutDir func(exeDir string) bool,
	canonicalize func(p string) (string, error),
) (string, error) {
	if goos == "android" {
		return "asset://localhost/", nil
	}
	if canonicalize == nil {
		canonicalize = func(p string) (string, error) {
			return filepath.EvalSymlinks(p)
		}
	}
	exeDir := rustDirname(exe, goos)
	if goos == "windows" || isCargoTarget(rustSystem(goos), exeDir, isCargoOutDir) {
		return exeDir, nil
	}
	switch goos {
	case "linux":
		candidate := rustPathPush(exeDir, "../lib/"+packageName, goos)
		if resolved, err := canonicalize(candidate); err == nil {
			return resolved, nil
		}
		if appDirEnv != "" {
			return appDirEnv + "/usr/lib/" + packageName, nil
		}
		return "/usr/lib/" + packageName, nil
	case "darwin":
		return canonicalize(rustPathPush(exeDir, "../Resources", goos))
	case "ios":
		return canonicalize(rustPathPush(exeDir, "assets", goos))
	default:
		return "", errors.New("unsupported platform")
	}
}

// isCargoTarget mirrors tauri-utils 2.11.1 platform::is_cargo_target_directory.
// Both target/profile and target/triple/profile need a Cargo lock marker.
func isCargoTarget(sys rustpath.System, dir string, isOutput func(string) bool) bool {
	parts := sys.Components(dir)
	parts.NextBack()
	for range 2 {
		c, ok := parts.NextBack()
		if !ok {
			break
		}
		if c.Text == "target" {
			if isOutput != nil {
				return isOutput(dir)
			}
			_, err := os.Stat(sys.Join(dir, ".cargo-lock"))
			return err == nil
		}
	}
	return false
}

// ResolveExternalBin mirrors tauri 2.13.1 PathResolver::resolve_external_bin.
// A sidecar is installed next to the executable, even in bundles that
// keep resources elsewhere. Do not canonicalize the caller's path.
func (r *PathResolver) ResolveExternalBin(name string) (string, error) {
	current := r.Env.CurrentBinary
	if current == nil {
		current = os.Executable
	}
	exe, err := current()
	if err != nil {
		return "", ErrUnknownPath
	}
	goos := r.effectiveGOOS()
	sys := rustSystem(goos)
	dir, ok := sys.Parent(exe)
	if !ok {
		return "", ErrUnknownPath
	}
	if goos != "android" && sys.EndsWith(dir, "deps") {
		if parent, ok := sys.Parent(dir); ok && isCargoTarget(sys, parent, r.Env.IsCargoOutDir) {
			dir = parent
		}
	}
	p := sys.Join(dir, name)
	ext, hasExt := sys.Extension(p)
	if goos == "windows" {
		if ext != "exe" {
			// PathBuf::add_extension keeps an existing suffix, even an empty one.
			suffix := "exe"
			if hasExt {
				suffix = ext + ".exe"
			}
			sys.SetExtension(&p, suffix)
		}
	} else if ext == "exe" {
		sys.SetExtension(&p, "")
	}
	return p, nil
}
