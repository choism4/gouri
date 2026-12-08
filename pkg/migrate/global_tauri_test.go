package migrate

import (
	"strings"
	"testing"
)

// Regression: app.withGlobalTauri (build.withGlobalTauri in v1) was ignored
// silently; migrated apps that use window.__TAURI__ from plain scripts then
// failed at runtime with no hint from the migration report.
func TestTranslateConfigWarnsOnWithGlobalTauri(t *testing.T) {
	for name, conf := range map[string]string{
		"v2": `{"productName":"x","version":"1.0.0","identifier":"com.example.x","app":{"withGlobalTauri":true}}`,
		"v1": `{"package":{"productName":"x","version":"1.0.0"},"build":{"withGlobalTauri":true},"tauri":{"bundle":{"identifier":"com.example.x"}}}`,
	} {
		_, _, warnings, err := translateConfigBytesWithDir([]byte(conf), "x", t.TempDir())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		found := false
		for _, w := range warnings {
			if strings.Contains(w, "withGlobalTauri") && strings.Contains(w, "window.__TAURI__") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no withGlobalTauri warning in %q", name, warnings)
		}
	}
	_, _, warnings, err := translateConfigBytesWithDir([]byte(`{"productName":"x","version":"1.0.0","identifier":"com.example.x","app":{"withGlobalTauri":false}}`), "x", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range warnings {
		if strings.Contains(w, "withGlobalTauri") {
			t.Errorf("unexpected warning %q", w)
		}
	}
}
