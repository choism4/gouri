package migrate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func TestPluginSettingsReachTheRuntime(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"tauri.conf.json": `{"identifier":"com.example.plugin","plugins":{
            "webview":{"create_webview_window":true},
            "fs":{"scopeDroppedPaths":false,"requireLiteralLeadingDot":true},
            "http":{"scopeRedirects":true},
            "sql":{"preload":["sqlite:state.db"]},
            "app-plugin":{"skip-taskbar":false,"sequence":9007199254740993,"items":[1,true,null]},
            "updater":{"pubkey":"a2V5","endpoints":["https://example.test/u"]}
        }}`,
		"tauri.linux.conf.json": `{"plugins":{"fs":{"requireLiteralLeadingDot":false},"app-plugin":{"skip-taskbar":true},"webview":null}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{"gouri.conf.json": {Data: result.ConfigJSON}}
	for name, b := range result.PlatformOverlays {
		files[name] = &fstest.MapFile{Data: b}
	}
	for _, system := range []string{"darwin", "linux", "windows"} {
		cfg, err := core.ParseConfigFS(files, system)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Plugins == nil || cfg.Plugins.Updater == nil || cfg.Plugins.Updater.PubKey != "a2V5" || cfg.PluginConfig("updater") != nil {
			t.Fatalf("typed updater lost: %+v", cfg.Plugins)
		}
		if (cfg.PluginConfig("webview") != nil) != (system != "linux") {
			t.Errorf("webview on %s: %s", system, cfg.PluginConfig("webview"))
		}
		var fs struct {
			ScopeDroppedPaths        *bool
			RequireLiteralLeadingDot *bool
		}
		if err := json.Unmarshal(cfg.PluginConfig("fs"), &fs); err != nil || fs.ScopeDroppedPaths == nil || *fs.ScopeDroppedPaths || fs.RequireLiteralLeadingDot == nil || *fs.RequireLiteralLeadingDot != (system != "linux") {
			t.Errorf("fs settings on %s: %s", system, cfg.PluginConfig("fs"))
		}
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: system})
		if err != nil {
			t.Fatal(err)
		}
		raw := tauriutils.MarshalConfigJSON(app.Config)
		for _, part := range []string{`"scopeRedirects":true`, `"preload":["sqlite:state.db"]`, `"sequence":9007199254740993`, `"items":[1,true,null]`} {
			if !bytes.Contains([]byte(raw), []byte(part)) {
				t.Errorf("%s: missing %s", system, part)
			}
		}
		if !strings.Contains(string(raw), `"skip-taskbar":`+strconv.FormatBool(system == "linux")) {
			t.Errorf("custom key was rewritten or lost on %s", system)
		}
	}
	warnings := strings.Join(result.Warnings, "\n")
	if !strings.Contains(warnings, "plugins.app-plugin") || strings.Contains(warnings, "plugins.app-plugin is not supported by Gouri and was not migrated") {
		t.Errorf("misleading warning: %s", warnings)
	}
	for _, name := range []string{"fs", "http", "sql"} {
		if strings.Contains(warnings, "plugins."+name+" is not supported") {
			t.Errorf("supported settings reported as dropped: %s", warnings)
		}
	}
}
