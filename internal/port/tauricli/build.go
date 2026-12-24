// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-cli 2.12.6, src/build.rs::setup (lines 148-280).

package tauricli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
)

// Dirs mirrors crate::helpers::app_paths::Dirs.
type Dirs struct {
	Frontend string
	Tauri    string
}

// BuildSetupOptions mirrors the fields of crate::build::Options read and
// updated by src/build.rs::setup.
type BuildSetupOptions struct {
	Runner                  string
	Debug                   bool
	Target                  string
	Features                []string
	Args                    []string
	IgnoreVersionMismatches bool
}

// BuildSetupConfig carries the ConfigMetadata fields read by src/build.rs::setup.
type BuildSetupConfig struct {
	Identifier             string
	BundleIdentifierSource string
	ProductName            string
	BeforeBuildScript      string
	BeforeBuildCWD         string
	FrontendDistDir        string
	BuildRunner            string
	BuildFeatures          []string
}

// BuildSetupDeps injects external operations for SetupBuild.
type BuildSetupDeps struct {
	Runner util.Runner
	// CheckMismatchedPackages is optional and intentionally unimplemented here
	// until the coordinator confirms Go/npm package version semantics.
	CheckMismatchedPackages func(frontendDir, tauriDir string) error
	// SetWorkingDir is optional; when non-nil it is called with dirs.Tauri.
	SetWorkingDir func(dir string) error
	// Stat defaults to os.Stat.
	Stat func(string) (os.FileInfo, error)
	// EvalSymlinks defaults to filepath.EvalSymlinks.
	EvalSymlinks func(string) (string, error)
	// HostGOOS defaults to runtime.GOOS.
	HostGOOS string
	// PlatformVersion is passed to TAURI_ENV_PLATFORM_VERSION in beforeBuildCommand.
	PlatformVersion string
	// TargetTriple is passed to TAURI_ENV_TARGET_TRIPLE in beforeBuildCommand.
	TargetTriple string
	// TargetDir overrides the default build output directory checked against frontendDist.
	TargetDir string
	// BuildOptions mirrors interface.build_options(&mut options.args, &mut options.features, mobile).
	BuildOptions func(args *[]string, features *[]string, mobile bool)
	// RunBeforeBuild optionally overrides how beforeBuildCommand executes (e.g. for custom streaming).
	RunBeforeBuild func(cmd util.Command) error
	Info           func(string)
	Warn           func(string)
	Error          func(string)
}

// SetupBuild translates tauri-cli 2.12.6 src/build.rs::setup.
// Check order matches upstream:
//  1. check_mismatched_packages (error unless IgnoreVersionMismatches)
//  2. set_current_dir(dirs.tauri)
//  3. identifier validation and warnings
//  4. default productName warning
//  5. beforeBuildCommand (executed exactly once)
//  6. frontendDist existence, src-tauri, and nested output/node_modules/src-tauri checks
//  7. default runner, extend features, and interface build_options hook
func SetupBuild(opts *BuildSetupOptions, cfg BuildSetupConfig, dirs Dirs, mobile bool, deps BuildSetupDeps) error {
	if opts == nil {
		return errors.New("build setup: nil options")
	}
	stat := deps.Stat
	if stat == nil {
		stat = os.Stat
	}
	evalSymlinks := deps.EvalSymlinks
	if evalSymlinks == nil {
		evalSymlinks = filepath.EvalSymlinks
	}

	if deps.Info != nil {
		deps.Info("Looking up installed tauri packages to check mismatched versions...")
	}
	if deps.CheckMismatchedPackages != nil {
		if err := deps.CheckMismatchedPackages(dirs.Frontend, dirs.Tauri); err != nil {
			if opts.IgnoreVersionMismatches {
				if deps.Error != nil {
					deps.Error(err.Error())
				}
			} else {
				return err
			}
		}
	}

	if deps.SetWorkingDir != nil && dirs.Tauri != "" {
		if err := deps.SetWorkingDir(dirs.Tauri); err != nil {
			return fmt.Errorf("failed to set current directory: %w", err)
		}
	}

	source := cfg.BundleIdentifierSource
	if source == "" {
		source = "tauri.conf.json"
	}

	if cfg.Identifier == "com.tauri.dev" {
		return fmt.Errorf(
			"You must change the bundle identifier in `%s identifier`. The default value `com.tauri.dev` is not allowed as it must be unique across applications.",
			source,
		)
	}
	for _, ch := range cfg.Identifier {
		isAlphaNum := unicode.IsLetter(ch) || unicode.IsNumber(ch) || unicode.Is(unicode.Other_Alphabetic, ch)
		if !isAlphaNum && ch != '-' && ch != '.' {
			return fmt.Errorf(
				"The bundle identifier %q set in `%q identifier`. The bundle identifier string must contain only alphanumeric characters (A-Z, a-z, and 0-9), hyphens (-), and periods (.).",
				cfg.Identifier,
				source,
			)
		}
	}
	if strings.HasSuffix(cfg.Identifier, ".app") && deps.Warn != nil {
		deps.Warn(fmt.Sprintf(
			"The bundle identifier %q set in `%q identifier` ends with `.app`. This is not recommended because it conflicts with the application bundle extension on macOS.",
			cfg.Identifier,
			source,
		))
	}
	if cfg.ProductName == "tauri-app" && deps.Warn != nil {
		deps.Warn("The `productName` is still set to the default value `tauri-app`, it must be unique across applications since it is written into install paths and platform metadata that are expected to be unique to your application, like the Windows installer upgrade code.")
	}

	if cfg.BeforeBuildScript != "" {
		cwd := cfg.BeforeBuildCWD
		if cwd == "" {
			cwd = dirs.Frontend
		} else if !filepath.IsAbs(cwd) {
			// Upstream src/build.rs:163 calls set_current_dir(dirs.tauri) before
			// helpers::run_hook, so relative cwd resolves against dirs.Tauri.
			if dirs.Tauri != "" {
				cwd = filepath.Join(dirs.Tauri, cwd)
			} else if dirs.Frontend != "" {
				cwd = filepath.Join(dirs.Frontend, cwd)
			}
		}
		host := deps.HostGOOS
		if host == "" {
			host = runtime.GOOS
		}
		triple := deps.TargetTriple
		if triple == "" {
			triple = opts.Target
		}
		if deps.Info != nil {
			deps.Info("Running beforeBuildCommand `" + cfg.BeforeBuildScript + "`")
		}
		cmd := helpers.HookCommand(host, cfg.BeforeBuildScript, cwd, triple, deps.PlatformVersion, opts.Debug)
		if deps.RunBeforeBuild != nil {
			if err := deps.RunBeforeBuild(cmd); err != nil {
				return formatHookExitError("beforeBuildCommand", cfg.BeforeBuildScript, err)
			}
		} else {
			if deps.Runner == nil {
				return errors.New("build setup: Runner is required to execute beforeBuildCommand")
			}
			if _, err := util.RunCommand(deps.Runner, cmd); err != nil {
				return formatHookExitError("beforeBuildCommand", cfg.BeforeBuildScript, err)
			}
		}
	}

	if cfg.FrontendDistDir != "" {
		checkDist := cfg.FrontendDistDir
		if !filepath.IsAbs(checkDist) && deps.SetWorkingDir == nil && dirs.Tauri != "" {
			checkDist = filepath.Join(dirs.Tauri, checkDist)
		}
		if _, err := stat(checkDist); err != nil {
			absDist := checkDist
			if p, aerr := filepath.Abs(checkDist); aerr == nil {
				absDist = p
			}
			return fmt.Errorf(
				"Unable to find your web assets, did you forget to build your web app? Your frontendDist is set to %q (which is `%s`).",
				cfg.FrontendDistDir,
				absDist,
			)
		}
		dist := checkDist
		if realDist, err := evalSymlinks(dist); err == nil {
			dist = realDist
		} else if deps.Stat == nil {
			return fmt.Errorf("failed to canonicalize path: %w", err)
		}
		if filepath.Base(filepath.Clean(dist)) == "src-tauri" {
			return errors.New("The configured frontendDist is the `src-tauri` folder. Please isolate your web assets on a separate folder and update `tauri.conf.json > build > frontendDist`.")
		}

		var badFolders []string
		targetDir := deps.TargetDir
		if targetDir == "" {
			targetDir = filepath.Join(dirs.Tauri, "target")
		}
		for i, a := range opts.Args {
			if a == "--target-dir" && i+1 < len(opts.Args) {
				targetDir = opts.Args[i+1]
				break
			}
			if v, ok := strings.CutPrefix(a, "--target-dir="); ok {
				targetDir = v
				break
			}
		}
		if !filepath.IsAbs(targetDir) && dirs.Tauri != "" {
			targetDir = filepath.Join(dirs.Tauri, targetDir)
		}
		if realTarget, err := evalSymlinks(targetDir); err == nil {
			targetDir = realTarget
		}
		if rel, err := filepath.Rel(dist, targetDir); err == nil && rel != "." && filepath.IsLocal(rel) {
			badFolders = append(badFolders, rel)
		}
		for _, folder := range []string{"node_modules", "src-tauri"} {
			if fi, err := stat(filepath.Join(dist, folder)); err == nil && fi != nil && fi.IsDir() {
				badFolders = append(badFolders, folder)
			}
		}
		if len(badFolders) > 0 {
			noun := "folder"
			if len(badFolders) != 1 {
				noun = "folders"
			}
			for i, name := range badFolders {
				badFolders[i] = fmt.Sprintf("%q", name)
			}
			return fmt.Errorf(
				"The configured frontendDist includes the `[%s]` %s. Please isolate your web assets on a separate folder and update `tauri.conf.json > build > frontendDist`.",
				strings.Join(badFolders, ", "),
				noun,
			)
		}
	}

	if opts.Runner == "" {
		opts.Runner = cfg.BuildRunner
	}
	if len(cfg.BuildFeatures) > 0 {
		opts.Features = append(opts.Features, cfg.BuildFeatures...)
	}
	if deps.BuildOptions != nil {
		deps.BuildOptions(&opts.Args, &opts.Features, mobile)
	}
	return nil
}

func formatHookExitError(name, script string, err error) error {
	var exitErr *util.ExitError
	if errors.As(err, &exitErr) {
		return fmt.Errorf("%s `%s` failed with exit code %d: %w", name, script, exitErr.ExitCode, err)
	}
	return fmt.Errorf("%s `%s` failed: %w", name, script, err)
}
