// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/deps/xcode_plugin.rs.
//
// Explicitly retired (Rust-only):
//   - InstallXcodePlugin (`rust-xcode-plugin` installs Rust.ideplugin,
//     Rust.xclangspec, and Xcode.SourceCodeLanguage.Rust.plist from
//     https://github.com/tauri-apps/rust-xcode-plugin.git). A Go project
//     does not use a Rust language spec or Rust Xcode plugin; Go debugging
//     uses Delve/Go tooling and standard Xcode project settings instead.
//
// Pure path and query helpers (XcodeUserDir, XcodeDeveloperDir, XcodeAppDir,
// InstallationStatus, UuidStatus, XcodePluginContext) are translated because
// apple/target.go uses XcodeDeveloperDir for SDK validation.

package deps

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/cargomobile2/util/git"
)

// RetiredError reports that a Rust-only cargo-mobile2 step is intentionally retired.
type RetiredError struct {
	Step   string
	Reason string
}

func (e *RetiredError) Error() string {
	return fmt.Sprintf("retired Rust-only step %q: %s", e.Step, e.Reason)
}

// XcodePluginErrorKind tags XcodePluginError.
type XcodePluginErrorKind int

const (
	XcodePluginErrNoHomeDir XcodePluginErrorKind = iota
	XcodePluginErrXcodeSelectFailed
	XcodePluginErrStatusFailed
	XcodePluginErrUpdateFailed
	XcodePluginErrUUIDLookupFailed
	XcodePluginErrPlistReadFailed
	XcodePluginErrPluginsDirCreationFailed
	XcodePluginErrPluginCopyFailed
	XcodePluginErrSpecDirCreationFailed
	XcodePluginErrSpecCopyFailed
	XcodePluginErrMetaCopyFailed
	XcodePluginErrRetired
)

// XcodePluginError mirrors cargo_mobile2::apple::deps::xcode_plugin::Error.
type XcodePluginError struct {
	Kind    XcodePluginErrorKind
	Command string
	Path    string
	Cause   error
}

func (e *XcodePluginError) Error() string {
	switch e.Kind {
	case XcodePluginErrNoHomeDir, XcodePluginErrStatusFailed, XcodePluginErrUpdateFailed, XcodePluginErrRetired:
		return e.Cause.Error()
	case XcodePluginErrXcodeSelectFailed:
		return fmt.Sprintf("Failed to get path to Xcode.app with `xcode-select -p`: %v", e.Cause)
	case XcodePluginErrUUIDLookupFailed:
		return fmt.Sprintf("Failed to lookup Xcode UUID with %s: %v", e.Command, e.Cause)
	case XcodePluginErrPlistReadFailed:
		return fmt.Sprintf("Failed to read plist at %q: %v", e.Path, e.Cause)
	case XcodePluginErrPluginsDirCreationFailed:
		return fmt.Sprintf("Failed to create Xcode plugins directory %q: %v", e.Path, e.Cause)
	case XcodePluginErrPluginCopyFailed:
		return fmt.Sprintf("Failed to copy Xcode plugin: %v", e.Cause)
	case XcodePluginErrSpecDirCreationFailed:
		return fmt.Sprintf("Failed to create Xcode language spec directory %q: %v", e.Path, e.Cause)
	case XcodePluginErrSpecCopyFailed:
		return fmt.Sprintf("Failed to copy language spec: %v", e.Cause)
	case XcodePluginErrMetaCopyFailed:
		return fmt.Sprintf("Failed to copy language metadata: %v", e.Cause)
	default:
		return "xcode plugin error"
	}
}

func (e *XcodePluginError) Unwrap() error { return e.Cause }

// XcodeUserDir mirrors xcode_user_dir.
func XcodeUserDir() (string, error) {
	home, err := util.HomeDir()
	if err != nil {
		return "", &XcodePluginError{Kind: XcodePluginErrNoHomeDir, Cause: err}
	}
	return filepath.Join(home, "Library", "Developer", "Xcode"), nil
}

// XcodeDeveloperDir mirrors xcode_developer_dir using runner.
func XcodeDeveloperDir(runner util.Runner) (string, error) {
	cmd := util.Cmd(util.AddEnv(nil), "xcode-select", "-p")
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return "", &XcodePluginError{Kind: XcodePluginErrXcodeSelectFailed, Cause: err}
	}
	// Match duct::Expression::read: require valid UTF-8 and trim all trailing CR/LF.
	if !utf8.Valid(out.Stdout) {
		return "", &XcodePluginError{Kind: XcodePluginErrXcodeSelectFailed, Cause: fmt.Errorf("stream did not contain valid UTF-8")}
	}
	s := strings.TrimRight(string(out.Stdout), "\r\n")
	return s, nil
}

// XcodeAppDir mirrors xcode_app_dir.
func XcodeAppDir(xcodeDeveloperDir string) (string, error) {
	parent := filepath.Dir(xcodeDeveloperDir)
	if parent == xcodeDeveloperDir || parent == "." && !strings.ContainsRune(xcodeDeveloperDir, filepath.Separator) {
		return "", fmt.Errorf("path given by `xcode-select -p` had no parent directory: %q", xcodeDeveloperDir)
	}
	return parent, nil
}

// InstallationStatus mirrors cargo_mobile2::apple::deps::xcode_plugin::InstallationStatus.
type InstallationStatus struct {
	PluginPresent       bool
	LangSpecPresent     bool
	LangMetadataPresent bool
	RepoFresh           bool
}

// Perfect mirrors InstallationStatus::perfect.
func (s InstallationStatus) Perfect() bool {
	return s.PluginPresent && s.LangMetadataPresent && s.RepoFresh
}

// UUIDStatus mirrors cargo_mobile2::apple::deps::xcode_plugin::UuidStatus.
type UUIDStatus struct {
	UUID      string
	Supported bool
}

// PrintActionRequest mirrors UuidStatus::print_action_request.
func (u UUIDStatus) PrintActionRequest(wrapper util.TextWrapper, xcodeMajor, xcodeMinor uint32, out, errOut io.Writer) {
	_ = util.ReportActionRequest(
		fmt.Sprintf("Your Xcode UUID (%s, version %d.%d) isn't supported by `rust-xcode-plugin`; skipping installation",
			u.UUID, xcodeMajor, xcodeMinor),
		"You won't be able to set breakpoints in Xcode until this is resolved! Please open an issue at https://github.com/tauri-apps/rust-xcode-plugin",
	).PrintTo(wrapper, out, errOut)
}

// XcodePluginContext mirrors cargo_mobile2::apple::deps::xcode_plugin::Context.
type XcodePluginContext struct {
	Repo            git.Repo
	XcodeMajor      uint32
	XcodeMinor      uint32
	XcodePluginsDir string
	XcodeAppDir     string
	XcodeSpecDir    string
	SpecDst         string
	MetaDst         string
	Runner          util.Runner
}

// NewXcodePluginContext mirrors Context::new using runner.
func NewXcodePluginContext(runner util.Runner, xcodeMajor, xcodeMinor uint32) (*XcodePluginContext, error) {
	repo, err := git.RepoInCheckoutsDir("rust-xcode-plugin", runner)
	if err != nil {
		return nil, &XcodePluginError{Kind: XcodePluginErrNoHomeDir, Cause: err}
	}
	userDir, err := XcodeUserDir()
	if err != nil {
		return nil, err
	}
	devDir, err := XcodeDeveloperDir(runner)
	if err != nil {
		return nil, err
	}
	appDir, err := XcodeAppDir(devDir)
	if err != nil {
		return nil, &XcodePluginError{Kind: XcodePluginErrXcodeSelectFailed, Cause: err}
	}
	return NewXcodePluginContextWithPaths(runner, repo, userDir, appDir, xcodeMajor, xcodeMinor), nil
}

// NewXcodePluginContextWithPaths builds a Context from explicit directories for testing.
func NewXcodePluginContextWithPaths(runner util.Runner, repo git.Repo, xcodeUserDir, xcodeAppDir string, xcodeMajor, xcodeMinor uint32) *XcodePluginContext {
	pluginsDir := filepath.Join(xcodeUserDir, "Plug-ins")
	langResDir := filepath.Join(xcodeAppDir, "SharedFrameworks", "SourceModel.framework", "Versions", "A", "Resources")
	specDir := filepath.Join(xcodeAppDir, "Specifications")
	if xcodeMajor >= 11 {
		specDir = filepath.Join(langResDir, "LanguageSpecifications")
	}
	specDst := filepath.Join(specDir, "Rust.xclangspec")
	metaDst := filepath.Join(langResDir, "LanguageMetadata", "Xcode.SourceCodeLanguage.Rust.plist")
	return &XcodePluginContext{
		Repo:            repo,
		XcodeMajor:      xcodeMajor,
		XcodeMinor:      xcodeMinor,
		XcodePluginsDir: pluginsDir,
		XcodeAppDir:     xcodeAppDir,
		XcodeSpecDir:    specDir,
		SpecDst:         specDst,
		MetaDst:         metaDst,
		Runner:          runner,
	}
}

// CheckInstallation mirrors Context::check_installation.
func (c *XcodePluginContext) CheckInstallation() (InstallationStatus, error) {
	pluginDst := filepath.Join(c.XcodePluginsDir, "Rust.ideplugin")
	pluginInfo, err := os.Stat(pluginDst)
	pluginPresent := err == nil && pluginInfo.IsDir()
	slog.Info("plugin present check", "path", pluginDst, "present", pluginPresent)

	specInfo, err := os.Stat(c.SpecDst)
	langSpecPresent := err == nil && !specInfo.IsDir()
	slog.Info("lang spec present check", "path", c.SpecDst, "present", langSpecPresent)

	langMetaPresent := true
	if c.XcodeMajor >= 11 {
		metaInfo, err := os.Stat(c.MetaDst)
		langMetaPresent = err == nil && !metaInfo.IsDir()
		slog.Info("lang metadata present check", "path", c.MetaDst, "present", langMetaPresent)
	}

	status, err := c.Repo.Status()
	if err != nil {
		return InstallationStatus{}, &XcodePluginError{Kind: XcodePluginErrStatusFailed, Cause: err}
	}
	slog.Info("rust-xcode-plugin repo status", "fresh", status.IsFresh())
	return InstallationStatus{
		PluginPresent:       pluginPresent,
		LangSpecPresent:     langSpecPresent,
		LangMetadataPresent: langMetaPresent,
		RepoFresh:           status.IsFresh(),
	}, nil
}

// CheckUUID mirrors Context::check_uuid using runner.
func (c *XcodePluginContext) CheckUUID() (UUIDStatus, error) {
	infoPath := filepath.Join(c.XcodeAppDir, "Info")
	cmd := util.Cmd(util.AddEnv(nil), "defaults", "read", infoPath, "DVTPlugInCompatibilityUUID")
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := util.RunCommand(c.Runner, cmd)
	if err != nil {
		return UUIDStatus{}, &XcodePluginError{Kind: XcodePluginErrUUIDLookupFailed, Command: cmdStr, Cause: err}
	}
	// Match duct::Expression::read: require valid UTF-8 and trim all trailing CR/LF.
	if !utf8.Valid(out.Stdout) {
		return UUIDStatus{}, &XcodePluginError{Kind: XcodePluginErrUUIDLookupFailed, Command: cmdStr, Cause: fmt.Errorf("stream did not contain valid UTF-8")}
	}
	uuid := strings.TrimRight(string(out.Stdout), "\r\n")
	plistPath := filepath.Join(c.Repo.Path, "Plug-ins", "Rust.ideplugin", "Contents", "Info.plist")
	data, err := os.ReadFile(plistPath)
	if err != nil {
		return UUIDStatus{}, &XcodePluginError{Kind: XcodePluginErrPlistReadFailed, Path: plistPath, Cause: err}
	}
	return UUIDStatus{
		UUID:      uuid,
		Supported: strings.Contains(string(data), uuid),
	}, nil
}

// InstallXcodePlugin mirrors cargo_mobile2::apple::deps::xcode_plugin::install.
// Explicitly retired because rust-xcode-plugin only installs Rust language
// support and breakpoint plugins for Xcode.
func InstallXcodePlugin(_ util.Runner, _ util.TextWrapper, _ bool, _, _ uint32, _, _ io.Writer) error {
	return &XcodePluginError{
		Kind: XcodePluginErrRetired,
		Cause: &RetiredError{
			Step:   "rust-xcode-plugin",
			Reason: "rust-xcode-plugin installs Rust.ideplugin, Rust.xclangspec, and Rust language metadata for Xcode; a Go project does not use a Rust Xcode plugin and uses Go/Xcode debugging tooling instead",
		},
	}
}
