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

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/heck"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/android"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/ios"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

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
	var err error
	for _, name := range []string{"gouri", "tauri"} {
		base, err = os.ReadFile(filepath.Join(root, name+".conf.json"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		platform := filepath.Join(root, name+"."+target+".conf.json")
		if _, err = os.Stat(platform); err == nil {
			overlays = append([]string{platform}, overlays...)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		break
	}
	if base == nil {
		return nil, errors.New("run in a project containing gouri.conf.json or tauri.conf.json")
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
	p.app, err = app.FromRaw(root, app.Raw{Name: heck.ToKebabCase(p.ProductName), StylizedName: &p.ProductName, Identifier: p.Identifier})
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
				return opts, errors.New("missing --config value")
			}
			opts.configs = append(opts.configs, args[0])
			args = args[1:]
		case strings.HasPrefix(arg, "--config=") && arg != "--config=":
			opts.configs = append(opts.configs, strings.TrimPrefix(arg, "--config="))
		default:
			return opts, fmt.Errorf("unexpected %s open option %q", target, arg)
		}
	}
	if !opts.ci {
		if v, ok := lookupEnv("CI"); ok {
			switch v {
			case "true":
				opts.ci = true
			case "false", "":
			default:
				return opts, errors.New("invalid CI value: expected true or false")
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

func initArgs(target string, args []string) (initOptions, error) {
	opts := initOptions{ci: os.Getenv("CI") == "true"}
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch {
		case arg == "--ci":
			opts.ci = true
		case arg == "--skip-targets-install": // Go does not install rustup targets.
		case (arg == "--reinstall-deps" || arg == "-r") && target == "ios":
			opts.reinstall = true
		case arg == "--config" || arg == "-c":
			if len(args) == 0 || args[0] == "" {
				return opts, errors.New("missing --config value")
			}
			opts.configs = append(opts.configs, args[0])
			args = args[1:]
		case strings.HasPrefix(arg, "--config=") && arg != "--config=":
			opts.configs = append(opts.configs, strings.TrimPrefix(arg, "--config="))
		default:
			return opts, fmt.Errorf("unexpected %s init option %q", target, arg)
		}
	}
	return opts, nil
}

func Run(target string, args []string, root string, out, diagnostics io.Writer) error {
	if target != "android" && target != "ios" {
		return errors.New("unknown mobile target")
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

func (p *project) initAndroid(out io.Writer) error {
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
	return p.androidSources(r)
}
