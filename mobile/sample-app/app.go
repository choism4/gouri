// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Sample mobile application exercising the ported tauri and tauriruntimewry
// stack, matching mobile/reference/src/lib.rs and mobile/reference/tauri.conf.json.
//
// Plugin note: the shared EchoPlugin (Android Kotlin + iOS Swift) lives on PR #291
// (choism4/mobile-sample-plugin, mobile/plugin_gouri_{android,ios}.go under build
// tag mobileplugin) and is intentionally not duplicated here.
package main

import (
	"embed"
	"encoding/json"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

//go:embed index.html
var sampleFiles embed.FS

const (
	sampleProductName = "Baseline"
	sampleIdentifier  = "org.example.baseline"
	sampleVersion     = "0.1.0"
	sampleWindowTitle = "Round trip"
	sampleCloseURL    = "https://example.org/close"
)

type sampleAssets struct{}

func (sampleAssets) Iter() []tauriutils.AssetEntry {
	data, err := sampleFiles.ReadFile("index.html")
	if err != nil {
		panic(err)
	}
	return []tauriutils.AssetEntry{{Key: "/index.html", Data: data}}
}

func (sampleAssets) Get(key tauriutils.AssetKey) ([]byte, bool) {
	data, err := sampleFiles.ReadFile(strings.TrimPrefix(key.String(), "/"))
	return data, err == nil
}

func (sampleAssets) CspHashes(tauriutils.AssetKey) []tauriutils.CspHash { return nil }

func buildSampleConfig() tauriutils.Config {
	cfg := tauriutils.DefaultConfig()
	name := sampleProductName
	version := sampleVersion
	cfg.ProductName = &name
	cfg.Identifier = sampleIdentifier
	cfg.Version = &version
	cfg.App.WithGlobalTauri = true
	// Create the "main" window explicitly in Setup so defaults are complete
	// without depending on uninitialized JSON WindowConfig fields.
	cfg.App.Windows = nil
	return cfg
}

func buildSampleAuthority(target acl.Target) (*ipc.RuntimeAuthority, error) {
	mainGlob, err := (acl.DefaultGlobCompiler{}).CompileGlob("main")
	if err != nil {
		return nil, err
	}
	resolved := &acl.Resolved{
		AllowedCommands: map[string][]acl.ResolvedCommand{
			"plugin:event|listen": {
				{
					Context:      acl.LocalContext(),
					Windows:      []acl.GlobPattern{mainGlob},
					ReferencedBy: acl.ResolvedCommandReference{Capability: "fixture", Permission: "core:event:allow-listen"},
				},
			},
		},
	}
	return ipc.NewRuntimeAuthority(nil, resolved, target)
}

func reportLine(value string) string {
	switch value {
	case "hello/42 tall":
		return "PASS hello/42 tall"
	case "hello/42 wide":
		return "PASS hello/42 wide"
	default:
		return "FAIL"
	}
}

func windowEventLine(event rt.WindowEvent) string {
	switch event.(type) {
	case rt.WindowEventSuspended:
		return "pause"
	case rt.WindowEventResumed:
		return "resume"
	default:
		return ""
	}
}

func shouldCloseURL(urls []string) bool {
	for _, u := range urls {
		if u == sampleCloseURL {
			return true
		}
	}
	return false
}

type sampleHooks struct {
	target         acl.Target
	record         func(string)
	androidCreated rt.OnWebviewCreatedHandler
	iosCreated     func(any)
	finishActivity func(handle *tauri.AppHandle) error
	evalOnEcho     bool
	handleExit     bool
}

func handleSampleCommand(
	cmd string,
	raw []byte,
	record func(string),
	emit func(event string, payload any) error,
	eval func(script string, cb func(string)) error,
) (result any, handled bool, err error) {
	switch cmd {
	case "echo":
		var args struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, true, err
		}
		if eval != nil {
			if err := eval("6 * 7", func(res string) {
				if res == "42" {
					record("eval-42")
				} else {
					record("FAIL")
				}
			}); err != nil {
				return nil, true, err
			}
		}
		if err := emit("pulse", 42); err != nil {
			return nil, true, err
		}
		return args.Value, true, nil
	case "report":
		var args struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, true, err
		}
		record(reportLine(args.Value))
		return nil, true, nil
	default:
		return nil, false, nil
	}
}

func runSampleApp(factory rt.RuntimeType, hooks sampleHooks) (int32, error) {
	authority, err := buildSampleAuthority(hooks.target)
	if err != nil {
		return 0, err
	}
	ctx := tauri.NewContext(
		buildSampleConfig(),
		sampleAssets{},
		nil,
		nil,
		tauriutils.PackageInfo{Name: sampleProductName, Version: sampleVersion},
		tauri.NewBrownfieldPattern(),
		authority,
		nil,
	)
	ctx.AndroidWebviewCreated = hooks.androidCreated
	ctx.IOSWebviewCreated = hooks.iosCreated

	var appHandle *tauri.AppHandle
	if hooks.finishActivity != nil {
		ctx.FinishActivity = func() error { return hooks.finishActivity(appHandle) }
	}

	b := tauri.NewBuilder(factory)
	b, err = b.OnWindowEvent(func(_ *tauri.Window, event tauri.WindowEvent) {
		if line := windowEventLine(event); line != "" {
			hooks.record(line)
		}
	})
	if err != nil {
		return 0, err
	}
	b, err = b.InvokeHandler(func(invoke ipc.Invoke) bool {
		var eval func(string, func(string)) error
		if hooks.evalOnEcho && appHandle != nil {
			if win := appHandle.GetWebviewWindow("main"); win != nil {
				eval = win.EvalWithCallback
			}
		}
		res, handled, cmdErr := handleSampleCommand(
			invoke.Message.Command(),
			invoke.Message.Payload().IntoJSON(),
			hooks.record,
			func(name string, payload any) error { return appHandle.Emit(name, payload) },
			eval,
		)
		if !handled {
			return false
		}
		if cmdErr != nil {
			_ = invoke.Resolver.Reject(cmdErr)
			return true
		}
		_ = invoke.Resolver.ResolveAny(res)
		return true
	})
	if err != nil {
		return 0, err
	}
	b, err = b.Setup(func(app *tauri.App) error {
		appHandle = app.AppHandle()
		_, err := tauri.NewWebviewWindowBuilder(app, "main", tauriutils.DefaultWebviewUrl()).
			Title(sampleWindowTitle).
			Build()
		return err
	})
	if err != nil {
		return 0, err
	}

	app, err := b.Build(ctx)
	if err != nil {
		return 0, err
	}
	appHandle = app.AppHandle()

	return app.RunReturn(func(h *tauri.AppHandle, event tauri.RunEvent) {
		if !hooks.handleExit {
			return
		}
		switch e := event.Runtime.(type) {
		case rt.RunEventOpened:
			urls := make([]string, 0, len(e.URLs))
			for _, u := range e.URLs {
				if u != nil {
					urls = append(urls, u.String())
				}
			}
			if shouldCloseURL(urls) {
				if err := h.Exit(0); err != nil {
					hooks.record("FAIL")
				}
			}
		case rt.RunEventExit:
			hooks.record("closed")
		}
	})
}
