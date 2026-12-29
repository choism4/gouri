package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateAssetIteration(t *testing.T) {
	const normal = `tauri="2"`
	const off = `tauri={version="2",default-features=false,features=["wry"]}`
	const rust = `fn count(h:tauri::AppHandle){let files = h.asset_resolver(); files.iter().count();}`
	const guarded = off + `
[target.'cfg(target_os = "windows")'.dependencies]
tauri={version="2",default-features=false,features=["compression"]}`
	for _, tc := range []struct {
		name, dep, code        string
		encoder, requireBrotli bool
	}{
		{"defaults", normal, rust, true, true},
		{"direct", normal, `fn f(h:tauri::AppHandle){h.asset_resolver().iter().count();}`, true, true},
		{"typed", normal, `fn f(r: &tauri::AssetResolver){r.iter().count();}`, true, true},
		{"uncompressed", off, rust, false, false},
		{"aliased", `desktop={package="tauri",version="2",default-features=false,features=["compression"]}`, rust, true, true},
		{"forward", off + "\n[features]\ndefault=[\"tauri/compression\"]", rust, true, true},
		{"macro", off + "\ntauri-macros={version=\"2\",features=[\"compression\"]}", rust, true, true},
		{"windows", guarded, rust, true, true},
		{"get", normal, `fn f(h:tauri::AppHandle){h.asset_resolver().get("index.html");}`, false, false},
		{"comments", normal, `// h.asset_resolver().iter()
fn f(){let _=r#"h.asset_resolver().iter()"#;}`, false, false},
		{"literal", normal, `fn f(h:tauri::AppHandle){h.asset_resolver().get("c.iter()");}`, false, false},
		{"httpOnly", off + "\ntauri-plugin-http={version=\"2\",features=[\"brotli\"]}", rust, false, true},
		{"both", normal + "\ntauri-plugin-http={version=\"2\",features=[\"brotli\"]}", rust, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, main := pluginApp(t, `{"identifier":"org.example.app","productName":"App"}`, "[dependencies]\n"+tc.dep+"\n", tc.code)
			for _, s := range []string{"gourirt.WithAssetEncoder(assetbrotli.Encode)", "pkg/tauriplugin/assetbrotli"} {
				if strings.Contains(main, s) != tc.encoder {
					t.Errorf("%q: want encoder %t", s, tc.encoder)
				}
			}
			if tc.name == "windows" && !strings.Contains(main, `if runtime.GOOS == "windows" {`) {
				t.Error("missing target condition")
			}
			raw, err := os.ReadFile(filepath.Join(report.OutputDir, "go.mod"))
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(string(raw), "github.com/andybalholm/brotli "); (n == 1) != tc.requireBrotli || n > 1 {
				t.Errorf("got %d Brotli dependencies, wanted present %t", n, tc.requireBrotli)
			}
		})
	}
}
