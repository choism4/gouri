// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Package mobilecli connects the Go project to tauri-cli 2.12.6
// src/mobile/init.rs and the Android and iOS command dispatchers.
package mobilecli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/android"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/ios"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type argError struct{ err error }

func (e argError) Error() string { return e.err.Error() }
func (e argError) Unwrap() error { return e.err }
func (argError) ExitCode() int   { return 2 }

func usageErrorf(format string, args ...any) error {
	return argError{err: fmt.Errorf(format, args...)}
}

var errHelp = errors.New("help requested")

type project struct {
	root                    string
	app                     *app.App
	raw                     []byte
	Identifier, ProductName string
	Version                 *string
	Bundle                  struct {
		Android android.AndroidBundleConfig
		IOS     ios.IOSBundleConfig
	}
	Build struct {
		Features     []string
		FrontendDist string
		DevURL       string
	}
}

func extraConfig(path string, b []byte) ([]byte, error) {
	var value any
	var err error
	if filepath.Ext(path) == ".toml" {
		value, err = tauriutils.ParseTOMLValue(string(b), path)
	} else {
		value, err = tauriutils.ParseJSON5Value(string(b), path)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func parseConfigFile(path string, b []byte) ([]byte, error) {
	switch filepath.Ext(path) {
	case ".toml":
		v, err := tauriutils.ParseTOMLValue(string(b), path)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	case ".json5":
		v, err := tauriutils.ParseJSON5Value(string(b), path)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	default:
		return b, nil
	}
}

func configCandidates(prefix, target string) []string {
	capPrefix := strings.ToUpper(prefix[:1]) + prefix[1:]
	if target == "" {
		return []string{
			prefix + ".conf.json",
			prefix + ".conf.json5",
			capPrefix + ".toml",
		}
	}
	return []string{
		prefix + "." + target + ".conf.json",
		prefix + "." + target + ".conf.json5",
		capPrefix + "." + target + ".toml",
	}
}

func findFirstExisting(root string, names []string) (string, []byte, error) {
	for _, name := range names {
		p := filepath.Join(root, name)
		b, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", nil, err
		}
		return p, b, nil
	}
	return "", nil, os.ErrNotExist
}

func load(root, target string, configs []string) (*project, error) {
	overlays := append([]string(nil), configs...)
	var base []byte
	var basePath string
	var err error
	for _, prefix := range []string{"gouri", "tauri"} {
		basePath, base, err = findFirstExisting(root, configCandidates(prefix, ""))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		base, err = parseConfigFile(basePath, base)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", basePath, err)
		}
		if platPath, _, pErr := findFirstExisting(root, configCandidates(prefix, target)); pErr == nil {
			overlays = append([]string{platPath}, overlays...)
		} else if !errors.Is(pErr, os.ErrNotExist) {
			return nil, pErr
		}
		break
	}
	if base == nil {
		return nil, errors.New("run in a project containing gouri.conf.json, gouri.conf.json5, Gouri.toml, tauri.conf.json, tauri.conf.json5, or Tauri.toml")
	}
	for n, s := range overlays {
		if s == "" {
			return nil, errors.New("config overlay path cannot be empty")
		}
		if !strings.HasPrefix(strings.TrimSpace(s), "{") && !filepath.IsAbs(s) {
			overlays[n] = filepath.Join(root, s)
		}
	}
	data, err := android.MergeAndroidConfig(base, overlays, nil, extraConfig)
	if err != nil {
		return nil, err
	}
	p := &project{root: root, raw: data}
	p.Bundle.Android.MinSDKVersion = 24
	if err = json.Unmarshal(data, p); err != nil {
		return nil, err
	}
	if p.ProductName == "" || p.Identifier == "" {
		return nil, errors.New("productName and identifier are required")
	}
	p.app, err = mobile.AppFromProductName(root, p.ProductName, p.Identifier)
	return p, err
}

type initOptions struct {
	ci, reinstall bool
	configs       []string
}

func parseCIEnv() (bool, error) {
	v, ok := os.LookupEnv("CI")
	if !ok || v == "" {
		return false, nil
	}
	switch v {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, usageErrorf("invalid value %q for 'CI' [possible values: true, false]", v)
	}
}

func initArgs(target string, args []string) (initOptions, error) {
	ci, err := parseCIEnv()
	if err != nil {
		return initOptions{}, err
	}
	opts := initOptions{ci: ci}
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch {
		case arg == "-h" || arg == "--help":
			return opts, errHelp
		case arg == "--ci":
			opts.ci = true
		case arg == "--skip-targets-install": // Go does not install rustup targets.
		case arg == "--reinstall-deps" && target == "ios":
			opts.reinstall = true
		case arg == "--config":
			if len(args) == 0 {
				return opts, usageErrorf("a value is required for '--config' but none was supplied")
			}
			opts.configs = append(opts.configs, args[0])
			args = args[1:]
		case strings.HasPrefix(arg, "--config="):
			// Pass empty --config= through to config error handling like clap.
			opts.configs = append(opts.configs, strings.TrimPrefix(arg, "--config="))
		case len(arg) > 1 && arg[0] == '-' && arg[1] != '-':
			rest := arg[1:]
			for len(rest) > 0 {
				ch, size := utf8.DecodeRuneInString(rest)
				rest = rest[size:]
				switch {
				case ch == 'h':
					return opts, errHelp
				case ch == 'r' && target == "ios":
					opts.reinstall = true
				case ch == 'c':
					if rest != "" {
						opts.configs = append(opts.configs, strings.TrimPrefix(rest, "="))
						rest = ""
					} else if len(args) == 0 {
						return opts, usageErrorf("a value is required for '-c' but none was supplied")
					} else {
						opts.configs = append(opts.configs, args[0])
						args = args[1:]
					}
				default:
					return opts, usageErrorf("unexpected %s init option '-%c'", target, ch)
				}
			}
		default:
			return opts, usageErrorf("unexpected %s init option %q", target, arg)
		}
	}
	return opts, nil
}

func hasHelpFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "-h" || arg == "--help" {
			return true
		}
	}
	return false
}

func printHelp(out io.Writer, target, subcmd string) error {
	if subcmd == "init" {
		if target == "ios" {
			_, err := fmt.Fprintln(out, "gouri ios init [--ci] [-r|--reinstall-deps] [-c|--config <JSON or path>]")
			return err
		}
		_, err := fmt.Fprintln(out, "gouri android init [--ci] [-c|--config <JSON or path>]")
		return err
	}
	_, err := fmt.Fprintf(out, "gouri %s init [--ci] [--config <JSON or path>]\n", target)
	return err
}

func Run(target string, args []string, root string, out, diagnostics io.Writer) error {
	if target != "android" && target != "ios" {
		return usageErrorf("unknown mobile target %q", target)
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return printHelp(out, target, "")
	}
	if args[0] != "init" {
		if hasHelpFlag(args[1:]) {
			return printHelp(out, target, args[0])
		}
		return usageErrorf("unknown %s command %q", target, args[0])
	}
	opts, err := initArgs(target, args[1:])
	if errors.Is(err, errHelp) {
		return printHelp(out, target, "init")
	}
	if err != nil {
		return err
	}
	p, err := load(root, target, opts.configs)
	if err != nil {
		return err
	}
	if target == "android" {
		base, err := cm.NewEnv()
		if err != nil {
			return err
		}
		if _, _, err = android.ValidateEnv(opts.ci, base, android.EnvOpts{}); err != nil {
			return err
		}
		return p.initAndroid(out, diagnostics)
	}
	if runtime.GOOS != "darwin" {
		return errors.New("iOS project generation requires macOS and Xcode")
	}
	return ios.Init(ios.InitCommandOptions{App: p.app, TauriConfig: p.appleConfig(), Features: p.Build.Features, TauriDir: root, Runner: util.Host{}, Wrapper: util.DefaultTextWrapper(), EnvLookup: os.LookupEnv, Out: out, ErrOut: diagnostics, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, CI: opts.ci, ReinstallDeps: opts.reinstall, SkipTargetsInstall: true, BuildPhaseMode: ios.BuildPhaseGoCArchive})
}

func (p *project) appleConfig() ios.TauriConfig {
	return ios.TauriConfig{Version: p.Version, Bundle: ios.BundleConfig{IOS: p.Bundle.IOS}}
}
func (p *project) androidConfig() android.TauriConfig {
	return android.TauriConfig{Version: p.Version, Bundle: android.BundleConfig{Android: p.Bundle.Android}}
}

func (p *project) initAndroid(out, diagnostics io.Writer) error {
	cfg := p.androidConfig()
	r, err := android.GetConfig(p.app, &cfg, p.Build.Features, &mobile.CliOptions{}, android.EnvOpts{})
	if err != nil {
		return err
	}
	h, data := mobile.NewHandlebars(p.app)
	data.Insert("tauri-binary", "gouri")
	data.Insert("tauri-binary-args", []string{"android", "android-studio-script"})
	data.Insert("tauri-binary-args-str", "android android-studio-script")
	data.Insert("android", r.Config)
	if suffix := cfg.Bundle.Android.DebugApplicationIDSuffix; suffix != nil {
		data.Insert("android-debug-application-id-suffix", *suffix)
	}
	if err = android.Generate(r.Config, &r.Metadata, h, data, util.DefaultTextWrapper(), android.GenerateOptions{SkipTargetsInstall: true, ReportOut: out, Println: func(s string) { fmt.Fprintln(out, s) }}); err != nil {
		return err
	}
	if err = android.GenerateTauriProperties(r.Config, &cfg, false); err != nil {
		return err
	}
	if err = p.androidSources(r); err != nil {
		return err
	}
	return util.ReportVictory("Project generated successfully!", "Make cool apps! 🌻 🐕 🎉").PrintTo(util.DefaultTextWrapper(), out, diagnostics)
}
