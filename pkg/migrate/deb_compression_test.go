package migrate

import (
	"encoding/json"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	"strings"
	"testing"
)

func TestMigrateDebCompression(t *testing.T) {
	const prefix = `{"productName":"Notes","version":"1.2.3","app":{"windows":[{}]},"identifier":"org.example.app","bundle":{"linux":{"deb":{"compression":`
	const suffix = `}}}}`
	for _, raw := range []string{
		`{"type":"gzip","level":0}`, `{"type":"xz","level":33}`,
		`{"type":"bzip2","level":1}`, `{"type":"zstd","level":-3}`,
		`{"type":"none"}`, `null`,
	} {
		t.Run(raw, func(t *testing.T) {
			src := prefix + raw + suffix
			cfg, encoded, warnings, err := TranslateConfigBytesWithJSON([]byte(src), "demo")
			if err != nil || len(warnings) > 0 {
				t.Fatalf("migrate: %v, warnings %v", err, warnings)
			}
			parsed, err := tauriutils.UnmarshalConfigJSON(src)
			if err != nil {
				t.Fatal(err)
			}
			var migrated core.Config
			if err := json.Unmarshal(encoded, &migrated); err != nil {
				t.Fatal(err)
			}
			if raw == "null" {
				if parsed.Bundle.Linux.Deb.Compression != nil {
					t.Fatal("null compression retained")
				}
				return
			}
			if !strings.Contains(tauriutils.MarshalConfigJSON(parsed), `"compression":`+raw) {
				t.Errorf("tauri-utils lost compression %s", raw)
			}
			for _, c := range []core.Config{cfg, migrated} {
				if c.Bundle.Linux == nil || c.Bundle.Linux.Deb == nil {
					t.Fatalf("lost deb: %s", encoded)
				}
				out, err := json.Marshal(c.Bundle.Linux.Deb.Compression)
				if err != nil || string(out) != raw {
					t.Fatalf("got %s, want %s (%v)", out, raw, err)
				}
			}
		})
	}
	for _, raw := range []string{
		`{"type":"gzip"}`, `{"type":"xz","level":-1}`, `{"type":"zstd","level":2147483648}`,
		`{"type":"gzip","level":4294967296}`, `{"type":"none","level":1}`,
		`{"type":"zstd","level":null}`, `{"type":"bzip2","level":2,"extra":true}`,
		`{"type":"rar","level":2}`, `"gzip"`,
	} {
		src := prefix + raw + suffix
		if _, _, _, err := TranslateConfigBytesWithJSON([]byte(src), "demo"); err == nil {
			t.Errorf("migration accepted %s", raw)
		}
		if _, err := tauriutils.UnmarshalConfigJSON(src); err == nil {
			t.Errorf("tauri-utils accepted %s", raw)
		}
	}
}
