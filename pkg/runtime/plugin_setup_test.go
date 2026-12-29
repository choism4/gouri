//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

func TestPluginSetupAndScope(t *testing.T) {
	var rules acl.Resolved
	if err := json.Unmarshal([]byte(`{"global_scope":{"reader":{"allow":[{"folder":["문서","help"]}],"deny":[{"folder":["staff"]}]}}}`), &rules); err != nil {
		t.Fatal(err)
	}
	auth, err := ipc.NewRuntimeAuthority(nil, &rules, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true, Authority: auth, Config: tauriutils.Config{Plugins: tauriutils.PluginConfig{
		"reader":  map[string]any{"title": "내 문서", "count": 5},
		"invalid": map[string]any{"title": "X", "count": 256},
		"empty":   map[string]any{},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h := appHandle{app.Handle()}
	type Settings struct {
		Title string  `json:"title"`
		Count uint8   `json:"count"`
		Extra *string `json:"extra"`
	}
	type Rule struct {
		Folder []string `json:"folder"`
	}
	var seen int
	plugin := PluginSetup(NewPluginBuilder("reader").Setup(func(AppHandle, json.RawMessage) error {
		return errors.New("earlier callback")
	}), func(handle AppHandle, api *PluginAPI[Settings]) error {
		seen++
		if handle != h || api.App() != h || *api.Config() != (Settings{Title: "내 문서", Count: 5}) {
			return errors.New("config, owner or registration order")
		}
		api.Config().Title = "changed"
		scope, err := PluginScope[Rule](api)
		if err != nil {
			return err
		}
		if len(scope.Allow) != 1 || len(scope.Deny) != 1 || scope.Allow[0].Folder[0] != "문서" || scope.Deny[0].Folder[0] != "staff" {
			return errors.New("scope")
		}
		scope.Allow[0].Folder[0] = "changed"
		return nil
	}).Build()
	for i := 0; i < 2; i++ {
		if err := RegisterPlugin(h, plugin); err != nil {
			t.Fatal(err)
		}
	}
	if seen != 2 {
		t.Fatal(seen)
	}
	for _, tc := range []struct{ name, err string }{
		{"invalid", "invalid value: integer `256`, expected u8"},
		{"missing", "invalid type: null, expected struct Settings"},
		{"empty", "missing field `title`"},
	} {
		b := PluginSetup(NewPluginBuilder(tc.name), func(AppHandle, *PluginAPI[Settings]) error {
			t.Fatal("setup called with invalid configuration")
			return nil
		})
		err := RegisterPlugin(h, b.Build())
		want := "failed to initialize plugin `" + tc.name + "`: Error deserializing 'plugins." + tc.name + "' within your Tauri configuration: " + tc.err
		if err == nil || err.Error() != want || RemovePlugin(h, tc.name) {
			t.Fatalf("%s: got %v, want %q", tc.name, err, want)
		}
	}
	bad := PluginSetup(NewPluginBuilder("reader"), func(AppHandle, *PluginAPI[PluginUnit]) error { return errors.New("unexpected setup") })
	if err := RegisterPlugin(h, bad.Build()); err == nil || !strings.Contains(err.Error(), "invalid type: map, expected unit") || !RemovePlugin(h, "reader") {
		t.Fatalf("invalid replacement: %v", err)
	}
	if _, err := PluginScope[Rule](&PluginAPI[Settings]{}); err == nil {
		t.Fatal("missing plugin")
	}
}

func TestPluginSetupUnit(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h := appHandle{app.Handle()}
	calls := 0
	b := PluginSetup(NewPluginBuilder("plain"), func(_ AppHandle, api *PluginAPI[PluginUnit]) error {
		calls++
		raw, err := json.Marshal(api.Config())
		if err != nil || string(raw) != "null" {
			return errors.New("unit value")
		}
		return nil
	})
	if err := RegisterPlugin(h, b.Build()); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	panics := PluginSetup(NewPluginBuilder("plain"), func(AppHandle, *PluginAPI[PluginUnit]) error { panic("boom") })
	if err := RegisterPlugin(h, panics.Build()); err == nil || !strings.Contains(err.Error(), "plugin setup panicked") {
		t.Fatal(err)
	}
	override := PluginSetup(NewPluginBuilder("plain"), func(AppHandle, *PluginAPI[PluginUnit]) error { return errors.New("old") }).Setup(func(AppHandle, json.RawMessage) error { return nil })
	if err := RegisterPlugin(h, override.Build()); err != nil {
		t.Fatal(err)
	}
}
