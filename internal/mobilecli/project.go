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

func load(root, target string, configs []string) (*project, error) {
	overlays := append([]string(nil), configs...)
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
	for n, s := range overlays {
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
	p.app, err = app.FromRaw(root, app.Raw{Name: heck.ToKebabCase(p.ProductName), StylizedName: &p.ProductName, Identifier: p.Identifier})
	return p, err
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
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintf(out, "gouri %s init [--ci] [--config <JSON or path>]\n", target)
		return err
	}
	if args[0] != "init" {
		return fmt.Errorf("unknown %s command %q", target, args[0])
	}
	opts, err := initArgs(target, args[1:])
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
		return p.initAndroid(out)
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
