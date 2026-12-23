// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/project.rs.
//
// Explicitly retired (Rust/Cargo/rustup-only):
//   - Target::install_all (invokes `rustup target add`; Go cross-compiles natively with GOOS/GOARCH)
//   - dot_cargo.insert_target (writes .cargo/config.toml linker settings; Go needs CC/CGO_ENABLED instead)

package android

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	osutil "github.com/choism4/gouri/internal/port/cargomobile2/os"
	"github.com/choism4/gouri/internal/port/cargomobile2/templating"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

const (
	// TemplatePack mirrors cargo_mobile2::android::project::TEMPLATE_PACK.
	TemplatePack = "android-studio"
	// AssetPackTemplatePack mirrors cargo_mobile2::android::project::ASSET_PACK_TEMPLATE_PACK.
	AssetPackTemplatePack = "android-studio-asset-pack"
)

// ProjectErrorKind tags ProjectError.
type ProjectErrorKind int

const (
	ProjectErrMissingPack ProjectErrorKind = iota
	ProjectErrTemplateProcessingFailed
	ProjectErrDirectoryCreationFailed
	ProjectErrDirectoryReadFailed
	ProjectErrDirectoryRemoveFailed
	ProjectErrAssetDirSymlinkFailed
	ProjectErrFileCopyFailed
	ProjectErrAssetSourceInvalid
)

// ProjectError mirrors cargo_mobile2::android::project::Error.
type ProjectError struct {
	Kind ProjectErrorKind
	Path string
	Src  string
	Dest string
	Err  error
}

func (e *ProjectError) Error() string {
	switch e.Kind {
	case ProjectErrMissingPack:
		return fmt.Sprintf("Failed to locate Android template pack: %v", e.Err)
	case ProjectErrTemplateProcessingFailed:
		return fmt.Sprintf("Android template processing failed: %v", e.Err)
	case ProjectErrDirectoryCreationFailed:
		return fmt.Sprintf("Failed to create Android assets directory at %q: %v", e.Path, e.Err)
	case ProjectErrDirectoryReadFailed:
		return fmt.Sprintf("Failed to read directory at %q: %v", e.Path, e.Err)
	case ProjectErrDirectoryRemoveFailed:
		return fmt.Sprintf("Failed to remove directory directory at %q: %v", e.Path, e.Err)
	case ProjectErrAssetDirSymlinkFailed:
		return fmt.Sprintf("Asset dir couldn't be symlinked into Android project: %v", e.Err)
	case ProjectErrFileCopyFailed:
		return fmt.Sprintf("Failed to copy file at %q to %q: %v", e.Src, e.Dest, e.Err)
	default:
		return fmt.Sprintf("Asset source at %q invalid", e.Src)
	}
}

func (e *ProjectError) Unwrap() error { return e.Err }

func (e *ProjectError) Report() util.Report {
	switch e.Kind {
	case ProjectErrMissingPack:
		return util.ReportError("Failed to locate Android template pack", e.Err)
	case ProjectErrTemplateProcessingFailed:
		return util.ReportError("Android template processing failed", e.Err)
	case ProjectErrDirectoryCreationFailed:
		return util.ReportError(fmt.Sprintf("Failed to create Android assets directory at %q", e.Path), e.Err)
	case ProjectErrDirectoryReadFailed:
		return util.ReportError(fmt.Sprintf("Failed to read directory at %q", e.Path), e.Err)
	case ProjectErrDirectoryRemoveFailed:
		return util.ReportError(fmt.Sprintf("Failed to remove directory directory at %q", e.Path), e.Err)
	case ProjectErrAssetDirSymlinkFailed:
		return util.ReportError("Asset dir couldn't be symlinked into Android project", e.Err)
	case ProjectErrFileCopyFailed:
		return util.ReportError(fmt.Sprintf("Failed to copy file at %q to %q", e.Src, e.Dest), e.Err)
	default:
		return util.ReportError(fmt.Sprintf("Asset source at %q invalid", e.Src), "Asset sources must be either a directory or a file")
	}
}

// GenOptions configures GenProject.
type GenOptions struct {
	TemplateDir          string // optional; defaults to templating.LookupPlatform(TemplatePack)
	AssetPackTemplateDir string // optional; defaults to templating.LookupPlatform(AssetPackTemplatePack)
	GOOS                 string // optional; defaults to runtime.GOOS
	Out                  io.Writer
	Wrapper              util.TextWrapper
}

// GenProject mirrors cargo_mobile2::android::project::gen (without retired
// rustup target installation and .cargo/config.toml generation).
func GenProject(
	cfg *Config,
	meta *Metadata,
	bike *bicycle.Bicycle,
	filter *templating.Filter,
	runner util.Runner,
	opts GenOptions,
) error {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	wrapper := opts.Wrapper
	if wrapper.Width <= 0 {
		wrapper = util.DefaultTextWrapper()
	}

	if filter == nil {
		return &ProjectError{
			Kind: ProjectErrTemplateProcessingFailed,
			Err:  fmt.Errorf("filter must not be nil"),
		}
	}

	src := opts.TemplateDir
	if src == "" {
		pack, err := templating.LookupPlatform(TemplatePack)
		if err != nil {
			return &ProjectError{Kind: ProjectErrMissingPack, Err: err}
		}
		src, err = pack.ExpectLocal()
		if err != nil {
			return &ProjectError{Kind: ProjectErrMissingPack, Err: err}
		}
	}

	dest := cfg.ProjectDir()
	assetPacks := meta.GetAssetPacks()
	assetPackNames := make([]string, len(assetPacks))
	for i, p := range assetPacks {
		assetPackNames[i] = p.Name
	}

	targets := All()
	abiList := make([]string, len(targets))
	targetList := make([]string, len(targets))
	archList := make([]string, len(targets))
	for i, t := range targets {
		abiList[i] = t.ABI
		targetList[i] = t.Key
		archList[i] = t.Arch
	}

	activityName := DefaultActivity
	if a := meta.GetAppActivityName(); a != nil {
		activityName = *a
	}
	vulkanValidation := DefaultVulkanValidation
	if v := meta.GetVulkanValidation(); v != nil {
		vulkanValidation = *v
	}
	themeParent := DefaultThemeParent
	if tp := meta.GetAppThemeParent(); tp != nil {
		themeParent = *tp
	}
	projectDeps := meta.GetProjectDependencies()
	if projectDeps == nil {
		projectDeps = []string{}
	}
	appDeps := meta.GetAppDependencies()
	if appDeps == nil {
		appDeps = []string{}
	}
	appDepsPlatform := meta.GetAppDependenciesPlatform()
	if appDepsPlatform == nil {
		appDepsPlatform = []string{}
	}
	hasCode := meta.GetProjectDependencies() != nil || meta.GetAppDependencies() != nil || meta.GetAppDependenciesPlatform() != nil

	insertData := func(m *bicycle.JsonMap) {
		rel := util.RelativizePathForOS(cfg.App().RootDir(), cfg.ProjectDir(), goos)
		m.Insert("root-dir-rel", osutil.ReplacePathSeparatorForOS(rel, goos))
		m.Insert("root-dir", cfg.App().RootDir())
		m.Insert("abi-list", abiList)
		m.Insert("target-list", targetList)
		m.Insert("arch-list", archList)
		if plugins := meta.GetAppPlugins(); plugins != nil {
			m.Insert("android-app-plugins", plugins)
		} else {
			m.Insert("android-app-plugins", nil)
		}
		m.Insert("android-project-dependencies", projectDeps)
		m.Insert("android-app-dependencies", appDeps)
		m.Insert("android-app-dependencies-platform", appDepsPlatform)
		m.Insert("has-code", hasCode)
		m.Insert("android-app-activity-name", activityName)
		m.Insert("android-vulkan-validation", vulkanValidation)
		if perms := meta.GetAppPermissions(); perms != nil {
			m.Insert("android-app-permissions", perms)
		} else {
			m.Insert("android-app-permissions", nil)
		}
		m.Insert("android-app-theme-parent", themeParent)
		m.Insert("has-asset-packs", len(assetPackNames) > 0)
		m.Insert("asset-packs", assetPackNames)
		m.Insert("windows", goos == "windows")
	}

	if err := bike.FilterAndProcess(src, dest, insertData, filter.Allow); err != nil {
		return &ProjectError{Kind: ProjectErrTemplateProcessingFailed, Err: err}
	}

	if len(assetPacks) > 0 && opts.Out != nil {
		rep := util.ReportActionRequest(
			`When running from Android Studio, you must first set your deployment option to "APK from app bundle".`,
			`Android Studio will not be able to find your asset packs otherwise. The option can be found under "Run > Edit Configurations > Deploy".`,
		)
		_ = rep.WriteTo(wrapper, opts.Out)
	}

	if len(assetPacks) > 0 {
		assetPackSrc := opts.AssetPackTemplateDir
		if assetPackSrc == "" {
			pack, err := templating.LookupPlatform(AssetPackTemplatePack)
			if err != nil {
				return &ProjectError{Kind: ProjectErrMissingPack, Err: err}
			}
			assetPackSrc, err = pack.ExpectLocal()
			if err != nil {
				return &ProjectError{Kind: ProjectErrMissingPack, Err: err}
			}
		}
		for _, ap := range assetPacks {
			ap := ap
			if ap.Name == "" || ap.DeliveryType == "" {
				return &ProjectError{
					Kind: ProjectErrTemplateProcessingFailed,
					Err:  fmt.Errorf("asset pack requires non-empty name and delivery_type"),
				}
			}
			apDest := filepath.Join(dest, ap.Name)
			if err := bike.FilterAndProcess(assetPackSrc, apDest, func(m *bicycle.JsonMap) {
				m.Insert("pack-name", ap.Name)
				m.Insert("delivery-type", ap.DeliveryType)
			}, filter.Allow); err != nil {
				return &ProjectError{Kind: ProjectErrTemplateProcessingFailed, Err: err}
			}
		}
	}

	sourceDest := filepath.Join(dest, "app")
	for _, s := range meta.GetAppSources() {
		sourceSrc := s
		if !filepath.IsAbs(s) {
			sourceSrc = filepath.Join(cfg.App().RootDir(), s)
		}
		base := filepath.Base(sourceSrc)
		if s == "" || base == "." || base == ".." || base == string(filepath.Separator) {
			return &ProjectError{Kind: ProjectErrAssetSourceInvalid, Src: sourceSrc}
		}
		if err := copyAppSource(sourceSrc, filepath.Join(sourceDest, base)); err != nil {
			return &ProjectError{Kind: ProjectErrFileCopyFailed, Src: sourceSrc, Dest: sourceDest, Err: err}
		}
	}

	mainDir := util.PrefixPathForOS(dest, "app/src/main/", goos)
	if err := os.MkdirAll(mainDir, 0o755); err != nil {
		return &ProjectError{Kind: ProjectErrDirectoryCreationFailed, Path: mainDir, Err: err}
	}
	// Safety departure from upstream: refuse to delete a real, non-empty
	// app/src/main/assets directory (upstream removes all of app/src/main).
	assetsPath := util.PrefixPathForOS(mainDir, "assets", goos)
	if info, err := os.Lstat(assetsPath); err == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir() {
		if entries, err := os.ReadDir(assetsPath); err != nil {
			return &ProjectError{Kind: ProjectErrDirectoryReadFailed, Path: assetsPath, Err: err}
		} else if len(entries) > 0 {
			return &ProjectError{
				Kind: ProjectErrAssetDirSymlinkFailed,
				Err:  fmt.Errorf("refusing to delete non-empty assets directory %q", assetsPath),
			}
		}
	}
	if err := util.ForceSymlinkRelative(runner, cfg.App().AssetDir(), mainDir, util.TargetDirectory); err != nil {
		return &ProjectError{Kind: ProjectErrAssetDirSymlinkFailed, Err: err}
	}
	return nil
}

// InitHook adapts GenProject to cargomobile2.InitHooks.AndroidInit.
func InitHook(
	cfg *Config,
	meta *Metadata,
	bike *bicycle.Bicycle,
	runner util.Runner,
	opts GenOptions,
) func(filter *templating.Filter, initOpts cm.InitOptions) error {
	return func(filter *templating.Filter, initOpts cm.InitOptions) error {
		o := opts
		if o.GOOS == "" {
			o.GOOS = initOpts.GOOS
		}
		return GenProject(cfg, meta, bike, filter, runner, o)
	}
}

func copyAppSource(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !srcInfo.Mode().IsRegular() {
		return fmt.Errorf("source %q is not a regular file", src)
	}
	if dstInfo, err := os.Stat(dst); err == nil && os.SameFile(srcInfo, dstInfo) {
		return fmt.Errorf("source %q and destination %q are the same file", src, dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	perm := srcInfo.Mode().Perm()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, perm)
}
