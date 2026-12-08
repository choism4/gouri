package migrate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

// app.withGlobalTauri (build.withGlobalTauri in v1) carries over to
// gouri.conf.json, where Gouri injects window.__TAURI__ like Tauri; it is
// translated, not reported as unsupported.
func TestTranslateConfigCarriesWithGlobalTauri(t *testing.T) {
	for name, conf := range map[string]string{
		"v2": `{"productName":"x","version":"1.0.0","identifier":"com.example.x","app":{"withGlobalTauri":true}}`,
		"v1": `{"package":{"productName":"x","version":"1.0.0"},"build":{"withGlobalTauri":true},"tauri":{"bundle":{"identifier":"com.example.x"}}}`,
	} {
		cfg, out, warnings, err := TranslateConfigBytesWithJSON([]byte(conf), "x")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !cfg.App.WithGlobalTauri {
			t.Errorf("%s: translated config has app.withGlobalTauri=false", name)
		}
		for _, w := range warnings {
			if strings.Contains(w, "withGlobalTauri") {
				t.Errorf("%s: unexpected warning %q", name, w)
			}
		}
		parsed, err := core.ParseConfig(out)
		if err != nil {
			t.Fatalf("%s: gouri.conf.json does not parse: %v\n%s", name, err, out)
		}
		if !parsed.App.WithGlobalTauri {
			t.Errorf("%s: gouri.conf.json lost app.withGlobalTauri:\n%s", name, out)
		}
	}
	_, out, _, err := TranslateConfigBytesWithJSON([]byte(`{"productName":"x","version":"1.0.0","identifier":"com.example.x","app":{"withGlobalTauri":false}}`), "x")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		App map[string]json.RawMessage `json:"app"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.App["withGlobalTauri"]; ok {
		t.Errorf("withGlobalTauri=false should be omitted from gouri.conf.json:\n%s", out)
	}
}
