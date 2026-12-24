package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"reflect"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/migrate"
)

// TestConfigIsTheTranslatedTauriConfig keeps the two halves equivalent:
// gouri.conf.json must be what `gouri migrate` makes of tauri.conf.json.
// Regenerate it with PARITY_UPDATE_CONFIG=1.
func TestConfigIsTheTranslatedTauriConfig(t *testing.T) {
	raw, err := os.ReadFile("src-tauri/tauri.conf.json")
	if err != nil {
		t.Fatal(err)
	}
	_, translated, warnings, err := migrate.TranslateConfigBytesWithJSON(raw, "Parity App")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) > 0 {
		t.Logf("translation warnings: %q", warnings)
	}
	var want map[string]any
	if err := json.Unmarshal(translated, &want); err != nil {
		t.Fatal(err)
	}
	// TranslateConfigBytes leaves paths relative to src-tauri/; this app lives
	// one directory up.
	want["build"] = map[string]any{"frontendDist": "./dist"}
	// Comparison app opts into tauri.localhost origin; migrate default stays false,
	// so keep Tauri's own CSP verbatim rather than migrate's gouri:-widened CSP.
	var tauriDoc map[string]any
	if err := json.Unmarshal(raw, &tauriDoc); err != nil {
		t.Fatal(err)
	}
	wantApp := want["app"].(map[string]any)
	wantApp["useTauriOrigin"] = true
	wantApp["security"].(map[string]any)["csp"] = tauriDoc["app"].(map[string]any)["security"].(map[string]any)["csp"]
	bundle := want["bundle"].(map[string]any)
	icons := bundle["icon"].([]any)
	for i, icon := range icons {
		icons[i] = "src-tauri/" + icon.(string)
	}
	if os.Getenv("PARITY_UPDATE_CONFIG") == "1" {
		out, err := json.MarshalIndent(want, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("gouri.conf.json", append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	committed, err := os.ReadFile("gouri.conf.json")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(committed, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("gouri.conf.json is not the translation of tauri.conf.json; rerun with PARITY_UPDATE_CONFIG=1\n got %v\nwant %v", got, want)
	}
	if _, err := core.ParseConfig(committed); err != nil {
		t.Fatal(err)
	}
}

func TestCapabilitiesParse(t *testing.T) {
	policy, err := ipc.ParseTauriCapabilitiesFS(embeddedCapabilities, "src-tauri/capabilities")
	if err != nil || policy == nil {
		t.Fatalf("policy %v, err %v", policy, err)
	}
	if _, err := fs.Stat(embeddedDist, "dist/tray.png"); err != nil {
		t.Fatal(err)
	}
}

func TestWithWindows(t *testing.T) {
	out, err := withWindows(embeddedConfig, `[{"label":"a","title":"A","width":10,"height":20,"visible":false}]`)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.App.Windows) != 1 || cfg.App.Windows[0].Label != "a" || cfg.App.Windows[0].IsVisible() {
		t.Fatalf("windows not replaced: %+v", cfg.App.Windows)
	}
}
