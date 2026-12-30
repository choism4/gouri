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

func TestMigrateCustomAssetStore(t *testing.T) {
	const deps = `[dependencies]
tauri="2"`
	for _, tc := range []struct {
		name, src    string
		warn, encode bool
	}{
		{"replaced", `fn main(){let mut c=tauri::generate_context!();let previous=c.set_assets(Box::new(Files));previous.iter();tauri::Builder::default().run(c).unwrap();}`, true, true},
		{"field", `fn f(c:&mut tauri::Context<tauri::Wry>){c.assets = Box::new(Files);}`, true, false},
		{"macro", `fn main(){tauri::Builder::default().run(tauri::generate_context!(assets = Files{})).unwrap();}`, true, false},
		{"macro with path", `fn main(){let c=tauri::generate_context!("tauri.conf.json", assets=load());}`, true, false},
		{"access", `fn count(c:&tauri::Context<tauri::Wry>){c.assets().iter().count();}`, false, true},
		{"assets trait", `fn count(a:&dyn tauri::Assets<tauri::Wry>){a.iter().count();}`, false, true},
		{"comment", `// ctx.set_assets(Box::new(Other));
fn main(){let note="tauri::generate_context!(assets = fake)";}`, false, false},
		{"other", `fn main(){let mut page=other::Context::new();page.set_assets(make());page.assets().iter();}`, false, false},
		{"other field", `fn main(){let _c=tauri::generate_context!();if settings.assets == 0 {return}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, main := pluginApp(t, `{"identifier":"org.example.app","productName":"App"}`, deps, tc.src)
			if strings.Contains(strings.Join(report.Warnings, " "), "gourirt.WithAssets(") != tc.warn || strings.Contains(main, "gourirt.WithAssetEncoder(") != tc.encode {
				t.Fatalf("store warning or iteration: %v", report.Warnings)
			}
		})
	}
}
