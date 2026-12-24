// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Package mobilecli connects the Go project to tauri-cli 2.12.6
// src/mobile/init.rs and the Android and iOS command dispatchers.
package mobilecli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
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
	target                  string
	app                     *app.App
	raw                     []byte
	beforeBuildScript       string
	beforeBuildCWD          string
	beforeDevScript         string
	beforeDevCWD            string
	beforeDevWait           bool
	resources               *bundleResources
	Identifier, ProductName string
	Version                 *string
	Bundle                  struct {
		Android   android.AndroidBundleConfig
		IOS       ios.IOSBundleConfig
		Resources json.RawMessage
	}
	Build struct {
		Features           []string
		FrontendDist       string
		DevURL             string
		BeforeBuildCommand json.RawMessage
		BeforeDevCommand   json.RawMessage
	}
}

// resolveOverlays converts -c overlay arguments (inline JSON or paths to JSON,
// JSON5, or TOML files) into JSON strings once, resolving relative paths
// against baseDir (the invoking process's cwd, matching ConfigValue::from_str
// in tauri-cli 2.12.6 src/lib.rs:53-60).
func resolveOverlays(baseDir string, configs []string) ([]string, error) {
	if len(configs) == 0 {
		return nil, nil
	}
	out := make([]string, len(configs))
	for i, s := range configs {
		trimmed := strings.TrimSpace(s)
		if strings.HasPrefix(trimmed, "{") {
			if _, err := tauriutils.ParseJSONValue(trimmed, "inline"); err != nil {
				return nil, fmt.Errorf("failed to parse config %q as JSON: %w", s, err)
			}
			out[i] = trimmed
			continue
		}
		path := s
		if !filepath.IsAbs(path) && baseDir != "" {
			path = filepath.Join(baseDir, path)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("failed to read configuration file %s: %w", path, err)
		}
		b, err := extraConfig(path, raw)
		if err != nil {
			return nil, fmt.Errorf("failed to parse config at %s: %w", path, err)
		}
		out[i] = string(b)
	}
	return out, nil
}

func extraConfig(path string, b []byte) ([]byte, error) {
	var value any
	var err error
	if filepath.Ext(path) == ".toml" {
		value, err = tauriutils.ParseTOMLValue(string(b), path)
	} else {
		value, err = tauriutils.ParseJSON5Value(string(b), path)
		if err != nil && filepath.Ext(path) != ".json5" {
			if v, jerr := tauriutils.ParseJSONValue(string(b), path); jerr == nil {
				value, err = v, nil
			}
		}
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
		// tauri-cli 2.12.6 enables tauri-utils config-json5 (Cargo.toml:273-278),
		// and tauri-utils 2.10.4 parse.rs:292-302 tries JSON5 for .json files first,
		// falling back to strict JSON errors when JSON5 fails.
		if v, err := tauriutils.ParseJSON5Value(string(b), path); err == nil {
			return json.Marshal(v)
		}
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
	resolved, err := resolveOverlays(root, configs)
	if err != nil {
		return nil, err
	}
	return loadResolved(root, target, resolved)
}

func loadResolved(root, target string, resolvedOverlays []string) (*project, error) {
	overlays := append([]string(nil), resolvedOverlays...)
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
	data, err := android.MergeAndroidConfig(base, overlays, nil, extraConfig)
	if err != nil {
		return nil, err
	}
	p := &project{root: root, target: target, raw: data}
	p.Bundle.Android.MinSDKVersion = 24
	if err = json.Unmarshal(data, p); err != nil {
		return nil, err
	}
	if len(p.Build.BeforeBuildCommand) > 0 && strings.TrimSpace(string(p.Build.BeforeBuildCommand)) != "null" {
		var s string
		if json.Unmarshal(p.Build.BeforeBuildCommand, &s) == nil {
			p.beforeBuildScript = s
		} else {
			var obj struct {
				Script string `json:"script"`
				Cwd    string `json:"cwd"`
			}
			if err := json.Unmarshal(p.Build.BeforeBuildCommand, &obj); err != nil {
				return nil, fmt.Errorf("invalid build.beforeBuildCommand: %w", err)
			}
			p.beforeBuildScript = obj.Script
			p.beforeBuildCWD = obj.Cwd
		}
	}
	if len(p.Build.BeforeDevCommand) > 0 && strings.TrimSpace(string(p.Build.BeforeDevCommand)) != "null" {
		var s string
		if json.Unmarshal(p.Build.BeforeDevCommand, &s) == nil {
			p.beforeDevScript = s
		} else {
			var obj struct {
				Script string `json:"script"`
				Cwd    string `json:"cwd"`
				Wait   bool   `json:"wait"`
			}
			if err := json.Unmarshal(p.Build.BeforeDevCommand, &obj); err != nil {
				return nil, fmt.Errorf("invalid build.beforeDevCommand: %w", err)
			}
			p.beforeDevScript = obj.Script
			p.beforeDevCWD = obj.Cwd
			p.beforeDevWait = obj.Wait
		}
	}
	p.resources, err = parseBundleResources(p.Bundle.Resources)
	if err != nil {
		return nil, err
	}
	if p.ProductName == "" || p.Identifier == "" {
		return nil, errors.New("productName and identifier are required")
	}
	mobileTarget := mobile.TargetAndroid
	if target == "ios" {
		mobileTarget = mobile.TargetIos
	}
	p.app, err = mobile.AppFromProductNameForTarget(mobileTarget, root, p.ProductName, p.Identifier)
	return p, err
}

func invokingDir(fallback string) string {
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return wd
	}
	return fallback
}

type openOptions struct {
	ci      bool
	configs []string
	help    bool
}

// openArgs parses arguments for the Gouri-only `open` subcommand (departure from
// upstream tauri-cli 2.12.6, which exposes --open on dev/build/run instead).
func openArgs(target string, args []string, lookupEnv func(string) (string, bool)) (openOptions, error) {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	var opts openOptions
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch {
		case arg == "--help" || arg == "-h":
			opts.help = true
			return opts, nil
		case arg == "--ci":
			opts.ci = true
		case arg == "--config" || arg == "-c":
			if len(args) == 0 || args[0] == "" {
				return opts, usageErrorf("missing --config value")
			}
			opts.configs = append(opts.configs, args[0])
			args = args[1:]
		case strings.HasPrefix(arg, "--config=") && arg != "--config=":
			opts.configs = append(opts.configs, strings.TrimPrefix(arg, "--config="))
		default:
			return opts, usageErrorf("unexpected %s open option %q", target, arg)
		}
	}
	if !opts.ci {
		if v, ok := lookupEnv("CI"); ok {
			switch v {
			case "true":
				opts.ci = true
			case "false", "":
			default:
				return opts, usageErrorf("invalid CI value: expected true or false")
			}
		}
	}
	return opts, nil
}

func hasHelpFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--help" || a == "-h" {
			return true
		}
	}
	return false
}

func printSubcommandHelp(target, subcmd string, out io.Writer) error {
	var usage string
	switch subcmd {
	case "init":
		if target == "ios" {
			usage = "gouri ios init [--ci] [-r|--reinstall-deps] [--skip-targets-install] [-c|--config <config>...]"
		} else {
			usage = "gouri android init [--ci] [--skip-targets-install] [-c|--config <config>...]"
		}
	case "dev":
		usage = fmt.Sprintf("gouri %s dev [-f|--features <features>...] [-e|--exit-on-panic] [-c|--config <config>...] [--release] [--no-dev-server-wait] [--no-watch] [--additional-watch-folders <path>...] [-o|--open] [--force-ip-prompt] [--host [<host>]] [--no-dev-server] [--port <port>] [--root-certificate-path <path>] [device] [-- <args>...]", target)
	case "build":
		if target == "ios" {
			usage = "gouri ios build [-d|--debug] [-t|--target <target>...] [-f|--features <features>...] [-c|--config <config>...] [--build-number <n>] [-o|--open] [--ci] [--export-method <method>] [--ignore-version-mismatches] [--no-sign] [--archive-only] [-- <args>...]"
		} else {
			usage = "gouri android build [-d|--debug] [-t|--target <target>...] [-f|--features <features>...] [-c|--config <config>...] [--split-per-abi] [--apk] [--aab] [-o|--open] [--ci] [--ignore-version-mismatches] [-- <args>...]"
		}
	case "run":
		usage = fmt.Sprintf("gouri %s run [-r|--release] [-f|--features <features>...] [-c|--config <config>...] [--no-watch] [--additional-watch-folders <path>...] [-o|--open] [--ignore-version-mismatches] [device] [-- <args>...]", target)
	case "open":
		usage = fmt.Sprintf("gouri %s open [--ci] [-c|--config <config>...]", target)
	case "android-studio-script":
		usage = "gouri android android-studio-script [-t|--target <target>...] [-r|--release]"
	case "xcode-script":
		usage = "gouri ios xcode-script --platform <platform> --sdk-root <dir> --configuration <cfg> [--framework-search-paths <p>...] [--header-search-paths <p>...] [--gcc-preprocessor-definitions <d>...] [--force-color] <arches>..."
	default:
		usage = fmt.Sprintf("gouri %s <init|dev|build|run|open> [options]", target)
	}
	_, err := fmt.Fprintln(out, usage)
	return err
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

func Run(target string, args []string, root string, out, diagnostics io.Writer) error {
	if target != "android" && target != "ios" {
		return usageErrorf("unknown mobile target %q", target)
	}
	verbosity, rest := parseVerbosity(args)
	noise := cm.NoiseLevelFromOccurrences(verbosity)
	if len(rest) == 0 || rest[0] == "--help" || rest[0] == "-h" {
		_, err := fmt.Fprintf(out, "gouri %s <init|dev|build|run|open> [options]\n", target)
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if target == "android" {
		return runAndroid(ctx, rest[0], rest[1:], root, noise, out, diagnostics, androidHooks{})
	}
	return runIOS(ctx, rest[0], rest[1:], root, noise, out, diagnostics, iosHooks{})
}

func (p *project) appleConfig() ios.TauriConfig {
	return ios.TauriConfig{Version: p.Version, Bundle: ios.BundleConfig{IOS: p.Bundle.IOS, Resources: p.resources.toIOS()}}
}
func (p *project) androidConfig() android.TauriConfig {
	return android.TauriConfig{Version: p.Version, Bundle: android.BundleConfig{Android: p.Bundle.Android, Resources: p.resources.toAndroid()}}
}

// currentGouriBinary returns the absolute path of the running gouri executable
// (falling back to os.Args[0], then "gouri"), stripping Windows executable
// extensions to match tauri-cli 2.12.6 src/mobile/init.rs:125-134 (BuildTask.kt
// probes .exe/.cmd/.bat on Windows).
func currentGouriBinary() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		if len(os.Args) > 0 && os.Args[0] != "" {
			if abs, absErr := filepath.Abs(os.Args[0]); absErr == nil {
				exe = abs
			} else {
				exe = os.Args[0]
			}
		} else {
			exe = "gouri"
		}
	} else if abs, absErr := filepath.Abs(exe); absErr == nil {
		exe = abs
	}
	return trimWindowsExecExt(exe)
}

func trimWindowsExecExt(binary string) string {
	for _, ext := range []string{".exe", ".cmd", ".bat"} {
		if strings.HasSuffix(binary, ext) {
			return binary[:len(binary)-len(ext)]
		}
	}
	return binary
}

func (p *project) initAndroid(out, diagnostics io.Writer) error {
	cfg := p.androidConfig()
	r, err := android.GetConfig(p.app, &cfg, p.Build.Features, &mobile.CliOptions{}, android.EnvOpts{})
	if err != nil {
		return err
	}
	h, data := mobile.NewHandlebars(p.app)
	data.Insert("tauri-binary", currentGouriBinary())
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
