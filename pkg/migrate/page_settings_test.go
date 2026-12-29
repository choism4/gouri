package migrate

import (
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
)

func TestPageSettingsFromTauri(t *testing.T) {
	const headers = `{"Access-Control-Expose-Headers":["One","Two"],"Permissions-Policy":{"camera":"()","allow-downloads":"()"},"Tauri-Custom-Header":"test","X-Content-Type-Options":null}`
	expected := [][2]string{{"Access-Control-Expose-Headers", "One, Two"}, {"Permissions-Policy", "allow-downloads (); camera ()"}, {"Tauri-Custom-Header", "test"}}
	for _, tc := range []struct {
		name, raw string
		frozen    bool
		entries   [][2]string
	}{
		{"v2", `{"app":{"security":{"freezePrototype":true,"headers":` + headers + `}}}`, true, expected},
		{"empty", `{"app":{"security":{"headers":null}}}`, false, nil},
		{"alias", `{"app":{"security":{"freeze-prototype":true}}}`, true, nil},
		{"legacy", `{"tauri":{"security":{"freezePrototype":true}}}`, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, data, warnings, err := TranslateConfigBytesWithJSON([]byte(tc.raw), "demo")
			if err != nil {
				t.Fatal(err)
			}
			for _, warning := range warnings {
				if strings.Contains(warning, "freezePrototype") || strings.Contains(warning, "security.headers") {
					t.Fatal(warning)
				}
			}
			cfg, err := core.ParseConfig(data)
			if err != nil {
				t.Fatal(err)
			}
			for _, dev := range []bool{true, false} {
				app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{DevMode: dev})
				if err != nil {
					t.Fatal(err)
				}
				security := app.Config.App.Security
				entries := security.Headers.HeaderEntries()
				if security.FreezePrototype != tc.frozen || !reflect.DeepEqual(entries, tc.entries) {
					t.Errorf("dev=%v: freeze=%v headers=%v", dev, security.FreezePrototype, entries)
				}
			}
		})
	}
}

func TestRejectMalformedTauriHeaders(t *testing.T) {
	for _, bad := range []string{`{"Not-A-Tauri-Header":"unknown"}`, `{"Timing-Allow-Origin":[3]}`, `{"Service-Worker-Allowed":true}`, `"invalid"`} {
		_, _, _, err := TranslateConfigBytesWithJSON([]byte(`{"app":{"security":{"headers":`+bad+`}}}`), "demo")
		if err == nil || !strings.Contains(err.Error(), "app.security.headers") {
			t.Errorf("%s: %v", bad, err)
		}
		cfg := core.Config{App: core.AppConfig{Security: core.SecurityConfig{Headers: []byte(bad)}}}
		_, err = desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{})
		if err == nil || !strings.Contains(err.Error(), "app.security.headers") {
			t.Errorf("direct %s: %v", bad, err)
		}
	}
}
