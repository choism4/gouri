// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/init.rs.
// Platform generators (M2 Android, M3 Apple) and dot_cargo (retired Rust-only)
// are plugged in via InitHooks instead of importing platform packages directly.

package cargomobile2

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/templating"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// DotFirstInitFileName mirrors cargo_mobile2::init::DOT_FIRST_INIT_FILE_NAME.
const DotFirstInitFileName = ".first-init"

const dotFirstInitContents = `The presence of this file indicates ` + "`cargo mobile init`" + ` has been called for
the first time on a new project, but hasn't yet completed successfully once. As
long as this file is here, ` + "`cargo mobile init`" + ` will use a more aggressive
template generation strategy that allows it to place files that it wouldn't
normally be able to modify.

If you believe this file isn't supposed to be here, please report this, and then
delete this file to regain normal behavior.

Alternatively, if you do that and then realize that you were wrong (ouch!) and
your project was never fully generated, then you can just create ` + "`.first-init`" + `
again (the contents don't matter) and run ` + "`cargo mobile init`" + `. Just, if you do
that, any generated files you modified will be overwritten!
`

// InitOptions configures ExecInit (mirrors parameters of src/init.rs::exec).
type InitOptions struct {
	NonInteractive     bool
	SkipDevTools       bool
	SkipTargetsInstall bool
	ReinstallDeps      bool
	OpenInEditor       bool
	SubmoduleCommit    *string
	Cwd                string
	GOOS               string
}

// InitHooks allows M2 (Android) and M3 (Apple) to plug into ExecInit without
// import cycles or inventing Rust-only replacements.
type InitHooks struct {
	RootDir       string
	AssetDir      string
	FreshlyMinted bool
	Pack          templating.Pack
	Bike          *bicycle.Bicycle
	Runner        util.Runner
	AppleInit     func(filter *templating.Filter, opts InitOptions) error
	AndroidInit   func(filter *templating.Filter, opts InitOptions) error
	OpenEditor    func(cwd string) error
}

// ExecInit mirrors the shared orchestration of cargo_mobile2::init::exec.
func ExecInit(opts InitOptions, hooks InitHooks) error {
	dotPath := filepath.Join(hooks.RootDir, DotFirstInitFileName)
	_, statErr := os.Stat(dotPath)
	dotExists := statErr == nil
	if hooks.FreshlyMinted && !dotExists {
		if err := os.WriteFile(dotPath, []byte(dotFirstInitContents), 0o644); err != nil {
			return fmt.Errorf("Failed to write first init dot file %q: %w", dotPath, err)
		}
		dotExists = true
	}

	filter, err := templating.NewFilter(hooks.RootDir, hooks.FreshlyMinted, dotExists)
	if err != nil {
		return fmt.Errorf("Failed to configure template filter: %w", err)
	}

	if err := GenProject(hooks.RootDir, hooks.Pack, hooks.Bike, filter, hooks.Runner, opts.SubmoduleCommit, opts.GOOS); err != nil {
		return err
	}

	if hooks.AssetDir != "" {
		if info, err := os.Stat(hooks.AssetDir); err != nil || !info.IsDir() {
			if err := os.MkdirAll(hooks.AssetDir, 0o755); err != nil {
				return fmt.Errorf("Failed to create asset dir %q: %w", hooks.AssetDir, err)
			}
		}
	}

	if !opts.SkipDevTools && hooks.Runner != nil && util.CommandPresent(hooks.Runner, "code", opts.GOOS) {
		codeBin := "code"
		if opts.GOOS == "windows" {
			codeBin = "code.cmd"
		}
		args := []string{"--install-extension", "vadimcn.vscode-lldb"}
		if opts.NonInteractive {
			args = append(args, "--force")
		}
		if _, err := util.RunCommand(hooks.Runner, util.Command{Program: codeBin, Args: args}); err != nil {
			return fmt.Errorf("Failed to install CodeLLDB extension: %w", err)
		}
	}

	if hooks.AppleInit != nil {
		if err := hooks.AppleInit(filter, opts); err != nil {
			return err
		}
	}
	if hooks.AndroidInit != nil {
		if err := hooks.AndroidInit(filter, opts); err != nil {
			return err
		}
	}

	if dotExists {
		if err := os.Remove(dotPath); err != nil {
			return fmt.Errorf("Failed to delete first init dot file %q: %w", dotPath, err)
		}
	}
	if opts.OpenInEditor && hooks.OpenEditor != nil {
		if err := hooks.OpenEditor(opts.Cwd); err != nil {
			return fmt.Errorf("Failed to open project in editor: %w", err)
		}
	}
	slog.Info("Project initialized successfully", "root", hooks.RootDir)
	return nil
}
