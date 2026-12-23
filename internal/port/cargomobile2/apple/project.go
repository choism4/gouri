// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/project.rs.
//
// Explicitly retired (Rust-only):
//   - Target::install_all() (`rustup target add` when !skip_targets_install)
//   - rust_version_check (`rustc --version` check inside gen)
// All external commands (xcodegen, pod, xcodebuild, ln) go through util.Runner.

package apple

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/templating"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// TemplatePack mirrors cargo_mobile2::apple::project::TEMPLATE_PACK.
const TemplatePack = "xcode"

var destinationKVRe = regexp.MustCompile(`(\w+):([^,}]+)`)

// ProjectErrorKind tags ProjectError.
type ProjectErrorKind int

const (
	ProjectErrCommandFailed ProjectErrorKind = iota
	ProjectErrRustupFailed
	ProjectErrRustVersionCheckFailed
	ProjectErrDepsInstallFailed
	ProjectErrMissingPack
	ProjectErrTemplateProcessingFailed
	ProjectErrAssetDirSymlinkFailed
	ProjectErrDirectoryCreationFailed
	ProjectErrXcodegenFailed
	ProjectErrPodInstallFailed
)

// ProjectError mirrors cargo_mobile2::apple::project::Error.
type ProjectError struct {
	Kind    ProjectErrorKind
	Command string
	Path    string
	Cause   error
}

func (e *ProjectError) Error() string {
	switch e.Kind {
	case ProjectErrCommandFailed:
		return fmt.Sprintf("Failed to run %s: %v", e.Command, e.Cause)
	case ProjectErrRustupFailed:
		return fmt.Sprintf("Failed to install Apple toolchains with rustup: %v", e.Cause)
	case ProjectErrRustVersionCheckFailed:
		return e.Cause.Error()
	case ProjectErrDepsInstallFailed:
		return fmt.Sprintf("Failed to install Apple dependencies: %v", e.Cause)
	case ProjectErrMissingPack:
		return fmt.Sprintf("Failed to locate Xcode template pack: %v", e.Cause)
	case ProjectErrTemplateProcessingFailed:
		return fmt.Sprintf("Xcode template processing failed: %v", e.Cause)
	case ProjectErrAssetDirSymlinkFailed:
		return fmt.Sprintf("Asset dir couldn't be symlinked into Xcode project: %v", e.Cause)
	case ProjectErrDirectoryCreationFailed:
		return fmt.Sprintf("Failed to create iOS assets directory at %q: %v", e.Path, e.Cause)
	case ProjectErrXcodegenFailed:
		return fmt.Sprintf("Failed to run `xcodegen`: %v", e.Cause)
	case ProjectErrPodInstallFailed:
		return fmt.Sprintf("Failed to run `pod install`: %v", e.Cause)
	default:
		return "apple project error"
	}
}

func (e *ProjectError) Unwrap() error { return e.Cause }

func (e *ProjectError) Report() util.Report {
	switch e.Kind {
	case ProjectErrCommandFailed:
		return util.ReportError(fmt.Sprintf("Failed to run %s", e.Command), e.Cause)
	case ProjectErrRustupFailed:
		return util.ReportError("Failed to install Apple toolchains with rustup", e.Cause)
	case ProjectErrRustVersionCheckFailed:
		if r, ok := e.Cause.(util.Reportable); ok {
			return r.Report()
		}
		return util.ReportError("Failed to check Rust version", e.Cause)
	case ProjectErrDepsInstallFailed:
		return util.ReportError("Failed to install Apple dependencies", e.Cause)
	case ProjectErrMissingPack:
		return util.ReportError("Failed to locate Xcode template pack", e.Cause)
	case ProjectErrTemplateProcessingFailed:
		return util.ReportError("Xcode template processing failed", e.Cause)
	case ProjectErrAssetDirSymlinkFailed:
		return util.ReportError("Asset dir couldn't be symlinked into Xcode project", e.Cause)
	case ProjectErrDirectoryCreationFailed:
		return util.ReportError(fmt.Sprintf("Failed to create iOS assets directory at %q", e.Path), e.Cause)
	case ProjectErrXcodegenFailed:
		return util.ReportError("Failed to run `xcodegen`", e.Cause)
	case ProjectErrPodInstallFailed:
		return util.ReportError("Failed to run `pod install`", e.Cause)
	default:
		return util.ReportError("apple project error", e.Error())
	}
}

// GenOptions configures Gen.
type GenOptions struct {
	Config             *config.Config
	Metadata           *config.Metadata
	SubmodulePath      *string
	TemplateDir        string // optional override; if empty looks up TemplatePack via templating.LookupPlatform
	Bike               *bicycle.Bicycle
	Runner             util.Runner
	Prompter           *util.Prompter
	Wrapper            util.TextWrapper
	Out                io.Writer
	ErrOut             io.Writer
	GOOS               string
	GOARCH             string
	DeviceCtlAvailable bool
	NonInteractive     bool
	SkipDevTools       bool
	ReinstallDeps      bool
	Filter             *templating.Filter
	SkipTargetsInstall bool
}

// Gen mirrors cargo_mobile2::apple::project::gen.
// If SkipTargetsInstall is false, returns an explicit retirement error for the
// Rust-only `rustup target add` step.
func Gen(opts GenOptions) error {
	out := opts.Out
	if out == nil {
		out = io.Discard
	}
	errOut := opts.ErrOut
	if errOut == nil {
		errOut = out
	}

	if opts.Filter == nil {
		return &ProjectError{
			Kind:  ProjectErrTemplateProcessingFailed,
			Cause: fmt.Errorf("missing template filter; pass an explicit *templating.Filter (e.g. templating.NewFilter(root, true, false)) to allow writing files"),
		}
	}

	if !opts.SkipTargetsInstall {
		return &ProjectError{
			Kind: ProjectErrRustupFailed,
			Cause: &deps.RetiredError{
				Step:   "Target::install_all (rustup target add)",
				Reason: "installs Rust iOS target triples via rustup; a Go project manages Go/Apple SDK toolchains instead",
			},
		}
	}
	// Upstream calls rust_version_check(wrapper) here; retired (Rust-only).

	if err := deps.InstallAll(deps.InstallAllOptions{
		Runner:             opts.Runner,
		Prompter:           opts.Prompter,
		Wrapper:            opts.Wrapper,
		Out:                out,
		ErrOut:             errOut,
		GOOS:               opts.GOOS,
		DeviceCtlAvailable: opts.DeviceCtlAvailable,
		NonInteractive:     opts.NonInteractive,
		SkipDevTools:       opts.SkipDevTools,
		ReinstallDeps:      opts.ReinstallDeps,
	}); err != nil {
		return &ProjectError{Kind: ProjectErrDepsInstallFailed, Cause: err}
	}

	dest := opts.Config.ProjectDir()
	// RootDir and dest are real host filesystem paths, so relativize/prefix with host OS rules
	// (opts.GOOS may simulate another target OS in tests such as Windows running GOOS="darwin").
	relPrefix := util.RelativizePath(opts.Config.App().RootDir(), dest)
	sourceDirs := []string{util.PrefixPath(relPrefix, "src")}
	if opts.SubmodulePath != nil {
		sourceDirs = append(sourceDirs, util.PrefixPath(relPrefix, *opts.SubmodulePath))
	}

	src := opts.TemplateDir
	if src == "" {
		pack, err := templating.LookupPlatform(TemplatePack)
		if err != nil {
			return &ProjectError{Kind: ProjectErrMissingPack, Cause: err}
		}
		local, err := pack.ExpectLocal()
		if err != nil {
			return &ProjectError{Kind: ProjectErrMissingPack, Cause: err}
		}
		src = local
	}

	assetCatalogs := opts.Metadata.IOS.AssetCatalogs
	iosPods := opts.Metadata.IOS.Pods
	macosPods := opts.Metadata.MacOS.Pods
	iosPodOptions := opts.Metadata.IOS.PodOptions
	macosPodOptions := opts.Metadata.MacOS.PodOptions

	defaultArchs := []string{"arm64", "x86_64"}
	iosSimArch := "x86_64-apple-ios"
	macosArch := "x86_64-apple-darwin"
	if opts.GOARCH == "arm64" {
		defaultArchs = []string{"arm64"}
		iosSimArch = "aarch64-apple-ios-sim"
		macosArch = "aarch64-apple-darwin"
	}
	iosValidArchs := opts.Metadata.IOS.ValidArchs
	if iosValidArchs == nil {
		iosValidArchs = defaultArchs
	}

	filterFn := opts.Filter.Allow

	if err := opts.Bike.FilterAndProcess(src, dest, func(m *bicycle.JsonMap) {
		m.Insert("file-groups", sourceDirs)
		m.Insert("ios-libraries", nonNilStrings(opts.Metadata.IOS.Libraries))
		m.Insert("ios-frameworks", nonNilStrings(opts.Metadata.IOS.Frameworks))
		m.Insert("ios-valid-archs", iosValidArchs)
		m.Insert("ios-sim-arch", iosSimArch)
		m.Insert("macos-arch", macosArch)
		m.Insert("ios-vendor-frameworks", nonNilStrings(opts.Metadata.IOS.VendorFrameworks))
		m.Insert("ios-vendor-sdks", nonNilStrings(opts.Metadata.IOS.VendorSDKs))
		m.Insert("macos-libraries", nonNilStrings(opts.Metadata.MacOS.Libraries))
		m.Insert("macos-frameworks", nonNilStrings(opts.Metadata.MacOS.Frameworks))
		m.Insert("macos-vendor-frameworks", nonNilStrings(opts.Metadata.MacOS.VendorFrameworks))
		// Upstream quirk preserved: inserts vendor_frameworks under key "macos-vendor-sdks".
		m.Insert("macos-vendor-sdks", nonNilStrings(opts.Metadata.MacOS.VendorFrameworks))
		m.Insert("asset-catalogs", nonNilStrings(assetCatalogs))
		m.Insert("ios-pods", nonNilPods(iosPods))
		m.Insert("macos-pods", nonNilPods(macosPods))
		m.Insert("ios-pod-options", nonNilStrings(iosPodOptions))
		m.Insert("macos-pod-options", nonNilStrings(macosPodOptions))
		m.Insert("ios-additional-targets", opts.Metadata.IOS.AdditionalTargets)
		m.Insert("macos-additional-targets", opts.Metadata.MacOS.AdditionalTargets)
		m.Insert("ios-pre-build-scripts", opts.Metadata.IOS.PreBuildScripts)
		m.Insert("ios-post-compile-scripts", opts.Metadata.IOS.PostCompileScripts)
		m.Insert("ios-post-build-scripts", opts.Metadata.IOS.PostBuildScripts)
		m.Insert("macos-pre-build-scripts", opts.Metadata.MacOS.PreBuildScripts)
		m.Insert("macos-post-compile-scripts", opts.Metadata.MacOS.PostCompileScripts)
		m.Insert("macos-post-build-scripts", opts.Metadata.MacOS.PostBuildScripts)
		m.Insert("ios-command-line-arguments", nonNilStrings(opts.Metadata.IOS.CommandLineArguments))
		m.Insert("macos-command-line-arguments", nonNilStrings(opts.Metadata.MacOS.CommandLineArguments))
	}, filterFn); err != nil {
		return &ProjectError{Kind: ProjectErrTemplateProcessingFailed, Cause: err}
	}

	// Refuse to overwrite or remove an existing non-matching assets entry without explicit decision.
	assetSrc := opts.Config.App().AssetDir()
	assetDest := filepath.Join(dest, filepath.Base(assetSrc))
	if fi, err := os.Lstat(assetDest); err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			return &ProjectError{
				Kind:  ProjectErrAssetDirSymlinkFailed,
				Cause: fmt.Errorf("refusing to replace existing non-symlink %q", assetDest),
			}
		}
		linkTarget, err := os.Readlink(assetDest)
		if err != nil {
			return &ProjectError{Kind: ProjectErrAssetDirSymlinkFailed, Cause: err}
		}
		expectedTarget, err := filepath.Rel(dest, assetSrc)
		if err != nil {
			expectedTarget = assetSrc
		}
		if filepath.Clean(linkTarget) != filepath.Clean(expectedTarget) {
			return &ProjectError{
				Kind:  ProjectErrAssetDirSymlinkFailed,
				Cause: fmt.Errorf("refusing to replace existing symlink %q pointing to %q (expected %q)", assetDest, linkTarget, expectedTarget),
			}
		}
	} else if !os.IsNotExist(err) {
		return &ProjectError{Kind: ProjectErrAssetDirSymlinkFailed, Cause: err}
	}

	if err := util.ForceSymlinkRelative(opts.Runner, assetSrc, dest, util.TargetDirectory); err != nil {
		return &ProjectError{Kind: ProjectErrAssetDirSymlinkFailed, Cause: err}
	}

	// Create all asset catalog directories if they don't already exist.
	for _, dir := range assetCatalogs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			// Upstream quirk preserved: reports `dest` as path in DirectoryCreationFailed.
			return &ProjectError{Kind: ProjectErrDirectoryCreationFailed, Path: dest, Cause: err}
		}
	}

	_, _ = fmt.Fprintln(out, "Generating Xcode project...")
	projectYMLPath := filepath.Join(dest, "project.yml")
	if _, err := util.RunCommand(opts.Runner, util.Cmd(util.AddEnv(nil), "xcodegen", "generate", "--no-env", "--spec", projectYMLPath)); err != nil {
		return &ProjectError{Kind: ProjectErrXcodegenFailed, Cause: err}
	}

	if len(iosPods) > 0 || len(macosPods) > 0 {
		if _, err := util.RunCommand(opts.Runner, util.Cmd(util.AddEnv(nil), "pod", "install", fmt.Sprintf("--project-directory=%s", dest))); err != nil {
			return &ProjectError{Kind: ProjectErrPodInstallFailed, Cause: err}
		}
	}
	return nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilPods(s []util.Pod) []util.Pod {
	if s == nil {
		return []util.Pod{}
	}
	return s
}

// Destination mirrors cargo_mobile2::apple::project::Destination.
type Destination struct {
	Name     *string
	Platform *string
	Arch     *string
	ID       *string
	OS       *string
}

// ParseDestinations parses stdout from `xcodebuild -scheme <scheme> -showdestinations -workspace <ws>`.
func ParseDestinations(stdout string) []Destination {
	var destinations []Destination
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var dest Destination
		for _, m := range destinationKVRe.FindAllStringSubmatch(line, -1) {
			key := m[1]
			val := strings.TrimSpace(m[2])
			switch key {
			case "platform":
				v := val
				dest.Platform = &v
			case "arch":
				v := val
				dest.Arch = &v
			case "id":
				v := val
				dest.ID = &v
			case "name":
				v := val
				dest.Name = &v
			case "OS":
				v := val
				dest.OS = &v
			}
		}
		destinations = append(destinations, dest)
	}
	return destinations
}

// ListDestinations mirrors cargo_mobile2::apple::project::list_destinations using runner.
// Captures stdout only (stderr remains inherited), matching project.rs:244-252.
func ListDestinations(runner util.Runner, workspacePath, scheme string) ([]Destination, error) {
	cmd := util.Cmd(util.AddEnv(nil), "xcodebuild", "-scheme", scheme, "-showdestinations", "-workspace", workspacePath)
	cmd.Stdout = util.Capture
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return nil, &ProjectError{
			Kind:    ProjectErrCommandFailed,
			Command: "xcodebuild -showdestinations",
			Cause:   err,
		}
	}
	return ParseDestinations(string(out.Stdout)), nil
}
