package migrate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestTranslateConfigUseTauriOriginAndWarnings(t *testing.T) {
	t.Run("writes useTauriOrigin, preserves useHttpsScheme, keeps Tauri CSP without gouri:", func(t *testing.T) {
		tauriConf := []byte(`{
  "productName": "OriginApp",
  "version": "1.0.0",
  "identifier": "com.example.origin",
  "app": {
    "windows": [
      {"label": "main", "title": "Main", "useHttpsScheme": true},
      {"label": "plain", "title": "Plain", "useHttpsScheme": false}
    ],
    "security": {
      "csp": "default-src 'self' tauri: http://tauri.localhost https://tauri.localhost; img-src 'self' asset: https://asset.localhost data:"
    }
  }
}`)
		cfg, confBytes, warnings, err := TranslateConfigBytesWithJSON(tauriConf, "fallback")
		if err != nil {
			t.Fatalf("TranslateConfigBytesWithJSON failed: %v", err)
		}
		if len(warnings) != 0 {
			t.Fatalf("expected no warnings without gouri:// or gouri.localhost, got %v", warnings)
		}
		if !cfg.App.UseTauriOrigin {
			t.Fatal("expected cfg.App.UseTauriOrigin=true")
		}
		if !cfg.App.Windows[0].UseHTTPSScheme || cfg.App.Windows[1].UseHTTPSScheme {
			t.Fatalf("unexpected useHttpsScheme flags: %+v", cfg.App.Windows)
		}
		for _, want := range []string{"tauri:", "http://tauri.localhost", "https://tauri.localhost"} {
			if !strings.Contains(cfg.App.Security.CSP, want) {
				t.Fatalf("expected CSP to keep %q, got %q", want, cfg.App.Security.CSP)
			}
		}
		if strings.Contains(cfg.App.Security.CSP, "gouri:") {
			t.Fatalf("expected CSP not to contain gouri:, got %q", cfg.App.Security.CSP)
		}

		// Verify serialized JSON fields and clean round-trip.
		var doc struct {
			App struct {
				UseTauriOrigin bool             `json:"useTauriOrigin"`
				Windows        []map[string]any `json:"windows"`
			} `json:"app"`
		}
		if err := json.Unmarshal(confBytes, &doc); err != nil {
			t.Fatalf("unmarshal confBytes: %v", err)
		}
		if !doc.App.UseTauriOrigin {
			t.Fatalf("gouri.conf.json missing app.useTauriOrigin=true:\n%s", confBytes)
		}
		if got, ok := doc.App.Windows[0]["useHttpsScheme"].(bool); !ok || !got {
			t.Fatalf("window 0 missing useHttpsScheme=true:\n%s", confBytes)
		}
		if _, exists := doc.App.Windows[1]["useHttpsScheme"]; exists {
			t.Fatalf("window 1 useHttpsScheme=false should be omitted:\n%s", confBytes)
		}
		reparsed, err := core.ParseConfig(confBytes)
		if err != nil {
			t.Fatalf("core.ParseConfig(confBytes) failed: %v", err)
		}
		if !reparsed.App.UseTauriOrigin || !reparsed.App.Windows[0].UseHTTPSScheme || reparsed.App.Windows[1].UseHTTPSScheme {
			t.Fatalf("round-trip mismatch: %+v", reparsed.App)
		}
	})

	t.Run("warns when CSP references gouri:// or gouri.localhost", func(t *testing.T) {
		for name, csp := range map[string]string{
			"scheme": "default-src 'self' gouri://localhost",
			"host":   "default-src 'self' https://GOURI.LOCALHOST",
		} {
			t.Run(name, func(t *testing.T) {
				tauriConf := []byte(`{"productName":"WarnApp","version":"1.0.0","identifier":"com.example.warn","app":{"security":{"csp":"` + csp + `"}}}`)
				_, _, warnings, err := TranslateConfigBytesWithJSON(tauriConf, "fallback")
				if err != nil {
					t.Fatalf("TranslateConfigBytesWithJSON failed: %v", err)
				}
				found := false
				for _, w := range warnings {
					if strings.Contains(w, "gouri://") && strings.Contains(w, "gouri.localhost") {
						found = true
					}
				}
				if !found {
					t.Fatalf("expected warning mentioning gouri:// and gouri.localhost, got %v", warnings)
				}
			})
		}
	})

	t.Run("warns when window URL references gouri://", func(t *testing.T) {
		tauriConf := []byte(`{"productName":"WarnURL","version":"1.0.0","identifier":"com.example.warnurl","app":{"windows":[{"url":"gouri://localhost/index.html"}]}}`)
		_, _, warnings, err := TranslateConfigBytesWithJSON(tauriConf, "fallback")
		if err != nil {
			t.Fatalf("TranslateConfigBytesWithJSON failed: %v", err)
		}
		found := false
		for _, w := range warnings {
			if strings.Contains(w, "gouri://") && strings.Contains(w, "gouri.localhost") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected warning for gouri:// window URL, got %v", warnings)
		}
	})
}
