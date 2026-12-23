// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/deps/mod.rs.
// All external command execution goes through util.Runner (never invokes brew,
// gem, which, or sudo directly).

package deps

import (
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cargomobile2/apple/systemprofile"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

var gemListLineRe = regexp.MustCompile(`(?P<name>.+) \(.+\)`)

// PackageSource mirrors cargo_mobile2::apple::deps::PackageSource.
type PackageSource int

const (
	PackageSourceBrew PackageSource = iota
	PackageSourceBrewOrGem
)

// PackageSpec mirrors cargo_mobile2::apple::deps::PackageSpec.
type PackageSpec struct {
	PkgName       string
	BinName       string
	PackageSource PackageSource
}

// Brew constructs a PackageSourceBrew PackageSpec.
func Brew(pkgName string) PackageSpec {
	return PackageSpec{PkgName: pkgName, BinName: pkgName, PackageSource: PackageSourceBrew}
}

// BrewOrGem constructs a PackageSourceBrewOrGem PackageSpec.
func BrewOrGem(pkgName string) PackageSpec {
	return PackageSpec{PkgName: pkgName, BinName: pkgName, PackageSource: PackageSourceBrewOrGem}
}

// WithBinName mirrors PackageSpec::with_bin_name.
func (p PackageSpec) WithBinName(binName string) PackageSpec {
	p.BinName = binName
	return p
}

// IOSDeployPackage mirrors cargo_mobile2::apple::deps::IOS_DEPLOY_PACKAGE.
var IOSDeployPackage = Brew("ios-deploy")

// LibimobileDevicePackage mirrors cargo_mobile2::apple::deps::LIBIMOBILE_DEVICE_PACKAGE.
var LibimobileDevicePackage = Brew("libimobiledevice").WithBinName("idevicesyslog")

// Packages mirrors cargo_mobile2::apple::deps::PACKAGES.
var Packages = []PackageSpec{
	Brew("xcodegen"),
	LibimobileDevicePackage,
	BrewOrGem("cocoapods").WithBinName("pod"),
}

// ErrorKind tags Error.
type ErrorKind int

const (
	ErrOutdatedFailed ErrorKind = iota
	ErrPresenceCheckFailed
	ErrInstallFailed
	ErrVersionLookupFailed
	ErrPackageNotUpdated
	ErrCommandFailed
	ErrRegexMatchFailed
	ErrCaptureGroupError
)

// Error mirrors cargo_mobile2::apple::deps::Error.
type Error struct {
	Kind    ErrorKind
	Package string
	Command string
	Cause   error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrOutdatedFailed, ErrVersionLookupFailed, ErrCaptureGroupError:
		return e.Cause.Error()
	case ErrPresenceCheckFailed:
		return fmt.Sprintf("Failed to check for presence of `%s`: %v", e.Package, e.Cause)
	case ErrInstallFailed:
		return fmt.Sprintf("Failed to install `%s`: %v", e.Package, e.Cause)
	case ErrPackageNotUpdated:
		return fmt.Sprintf("Failed to update package `%s`", e.Package)
	case ErrCommandFailed:
		return fmt.Sprintf("Failed to run %s: %v", e.Command, e.Cause)
	case ErrRegexMatchFailed:
		return "Regex match failed for output of `gem list`"
	default:
		return "apple deps error"
	}
}

func (e *Error) Unwrap() error { return e.Cause }

// GemCache mirrors cargo_mobile2::apple::deps::GemCache.
type GemCache struct {
	set    map[string]struct{}
	runner util.Runner
	out    io.Writer
}

// NewGemCache mirrors GemCache::new with an injectable Runner.
func NewGemCache(runner util.Runner) *GemCache {
	return &GemCache{
		set:    make(map[string]struct{}),
		runner: runner,
		out:    io.Discard,
	}
}

// SetOutput sets the writer used for user notices (e.g., sudo notice).
func (g *GemCache) SetOutput(w io.Writer) {
	if w == nil {
		g.out = io.Discard
		return
	}
	g.out = w
}

// Initialize mirrors GemCache::initialize.
func (g *GemCache) Initialize() error {
	if len(g.set) > 0 {
		return nil
	}
	out, err := util.RunCommand(g.runner, util.Command{Program: "gem", Args: []string{"list"}})
	if err != nil {
		return &Error{Kind: ErrCommandFailed, Command: "gem list", Cause: err}
	}
	if !utf8.Valid(out.Stdout) {
		return &Error{Kind: ErrCommandFailed, Command: "gem list", Cause: fmt.Errorf("stream did not contain valid UTF-8")}
	}
	if g.set == nil {
		g.set = make(map[string]struct{})
	}
	for _, line := range splitLines(trimTrailingCRLF(string(out.Stdout))) {
		caps := gemListLineRe.FindStringSubmatch(line)
		if caps == nil {
			continue
		}
		name, err := util.GetStringForGroup(gemListLineRe, caps, "name", line)
		if err != nil {
			return &Error{Kind: ErrCaptureGroupError, Cause: err}
		}
		g.set[name] = struct{}{}
	}
	return nil
}

// Contains mirrors GemCache::contains.
func (g *GemCache) Contains(pkg string) (bool, error) {
	if err := g.Initialize(); err != nil {
		return false, err
	}
	return g.ContainsUnchecked(pkg), nil
}

// ContainsUnchecked mirrors GemCache::contains_unchecked.
func (g *GemCache) ContainsUnchecked(pkg string) bool {
	_, ok := g.set[pkg]
	return ok
}

// Reinstall mirrors GemCache::reinstall.
// Upstream quirk preserved: passes literal "gem update" / "sudo gem install"
// as the executable name to duct::cmd(command, [package]).
func (g *GemCache) Reinstall(pkg string) error {
	present, err := g.Contains(pkg)
	if err != nil {
		return err
	}
	command := "sudo gem install"
	if present {
		command = "gem update"
	} else {
		_, _ = fmt.Fprintf(g.out, "`sudo` is required to install %s using gem\n", pkg)
	}
	if _, err := util.RunCommand(g.runner, util.Command{Program: command, Args: []string{pkg}, InheritStdio: true}); err != nil {
		return &Error{Kind: ErrInstallFailed, Package: pkg, Cause: err}
	}
	return nil
}

func installedWithBrew(runner util.Runner, pkg string) bool {
	// Runner contract: non-zero exit status is always returned as a non-nil error.
	_, err := util.RunCommand(runner, util.Command{Program: "brew", Args: []string{"list", pkg}, InheritStdio: true})
	return err == nil
}

func brewReinstall(runner util.Runner, pkg string) error {
	slog.Info("Installing package with brew...", "package", pkg)
	// reinstall works even if it's not installed yet, and will upgrade if already installed.
	if _, err := util.RunCommand(runner, util.Command{Program: "brew", Args: []string{"reinstall", pkg}, InheritStdio: true}); err != nil {
		return &Error{Kind: ErrInstallFailed, Package: pkg, Cause: err}
	}
	return nil
}

func updatePackage(runner util.Runner, pkg string, gemCache *GemCache) error {
	if installedWithBrew(runner, pkg) {
		return brewReinstall(runner, pkg)
	}
	slog.Info("Installing package with gem...", "package", pkg)
	return gemCache.Reinstall(pkg)
}

// Found mirrors PackageSpec::found.
// Uses util.CommandPresent semantics via runner (`which` on non-Windows, `where.exe` on Windows).
func (p PackageSpec) Found(runner util.Runner, goos string) (bool, error) {
	found := util.CommandPresent(runner, p.BinName, goos)
	if !found {
		slog.Info("package not found", "package", p.PkgName)
	}
	return found, nil
}

// Install mirrors PackageSpec::install.
func (p PackageSpec) Install(runner util.Runner, goos string, reinstallDeps bool, gemCache *GemCache) (bool, error) {
	found, err := p.Found(runner, goos)
	if err != nil {
		return false, err
	}
	if !found || reinstallDeps {
		switch p.PackageSource {
		case PackageSourceBrew:
			if err := brewReinstall(runner, p.PkgName); err != nil {
				return false, err
			}
		case PackageSourceBrewOrGem:
			if err := updatePackage(runner, p.PkgName, gemCache); err != nil {
				return false, err
			}
		}
		return true, nil
	}
	return false, nil
}

// InstallAllOptions configures InstallAll.
type InstallAllOptions struct {
	Runner             util.Runner
	Prompter           *util.Prompter
	Wrapper            util.TextWrapper
	Out                io.Writer
	ErrOut             io.Writer
	GOOS               string
	DeviceCtlAvailable bool
	NonInteractive     bool
	SkipDevTools       bool
	ReinstallDeps      bool
}

// InstallAll mirrors cargo_mobile2::apple::deps::install_all.
func InstallAll(opts InstallAllOptions) error {
	out := opts.Out
	if out == nil {
		out = io.Discard
	}
	errOut := opts.ErrOut
	if errOut == nil {
		errOut = out
	}
	gemCache := NewGemCache(opts.Runner)
	gemCache.SetOutput(out)

	for _, pkg := range Packages {
		if _, err := pkg.Install(opts.Runner, opts.GOOS, opts.ReinstallDeps, gemCache); err != nil {
			return err
		}
	}
	if !opts.DeviceCtlAvailable {
		if _, err := IOSDeployPackage.Install(opts.Runner, opts.GOOS, opts.ReinstallDeps, gemCache); err != nil {
			return err
		}
	}
	if err := gemCache.Initialize(); err != nil {
		return err
	}
	outdated, err := LoadOutdated(opts.Runner, gemCache)
	if err != nil {
		slog.Warn("Failed to check for outdated dependencies", "error", err)
	} else {
		outdated.PrintNotice(out)
		if !outdated.IsEmpty() && !opts.NonInteractive && opts.Prompter != nil {
			var answer bool
			for {
				def := true
				ans, promptErr := opts.Prompter.YesNo(
					"Would you like these outdated dependencies to be updated for you?",
					&def,
				)
				if promptErr != nil {
					continue
				}
				if ans != nil {
					answer = *ans
					break
				}
			}
			if answer {
				for _, pkg := range outdated.PackageNames() {
					if err := updatePackage(opts.Runner, pkg, gemCache); err != nil {
						return err
					}
				}
			}
		}
	}

	// we definitely don't want to install this on CI...
	if !opts.SkipDevTools {
		toolInfo, err := systemprofile.NewDeveloperTools(opts.Runner)
		if err != nil {
			return &Error{Kind: ErrVersionLookupFailed, Cause: err}
		}
		if err := InstallXcodePlugin(opts.Runner, opts.Wrapper, opts.ReinstallDeps, toolInfo.Major, toolInfo.Minor, out, errOut); err != nil {
			// philosophy: never be so stubborn as to prevent use / progress
			_ = util.ReportActionRequest(
				"Failed to install Rust Xcode plugin; this component is optional, so init will continue anyway, but Xcode debugging won't work until this is resolved!",
				err,
			).PrintTo(opts.Wrapper, out, errOut)
		}
	}
	return nil
}

func trimTrailingCRLF(s string) string {
	i := len(s)
	for i > 0 && (s[i-1] == '\r' || s[i-1] == '\n') {
		i--
	}
	return s[:i]
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			line := s[start:i]
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			lines = append(lines, line)
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}
