package migrate

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseTOMLDocument(t *testing.T) {
	src := "# header comment\r\n" + `
title = "basic \"quoted\" \u00e9 \U0001F600"
literal = 'C:\Users\path'
"quoted key" = 1
'literal.key' = 2
dotted.inner.leaf = true
int_sep = 1_000
hex = 0xdead_beef
oct = 0o755
bin = 0b1101
neg = -17
float = 6.626e-34
plus = +3.5
date = 1979-05-27
dt = 1979-05-27 07:32:00Z
local_time = 07:32:00.999
leap = 2024-02-29
not_a_number = nan
ml = """
Roses are red\
    Violets are blue
two quotes ""inside"""
ml_lit = '''
raw \n stays'''
arr = [ 1, 2,
  # comment inside array
  3, ]
nested = [[1, 2], ["a", 'b']]
inline = { a = 1, b.c = "x", d = { e = [] } }

[server]
host = "localhost"

[server.alpha]
ip = "10.0.0.1"

[[products]]
name = "Hammer"

[[products]]

[[products]]
name = "Nail"
[products.meta]
color = "gray"

[[products.variants]]
size = 1
`
	got, err := parseTOML([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"title":        "basic \"quoted\" é 😀",
		"literal":      `C:\Users\path`,
		"quoted key":   json.Number("1"),
		"literal.key":  json.Number("2"),
		"dotted":       map[string]any{"inner": map[string]any{"leaf": true}},
		"int_sep":      json.Number("1000"),
		"hex":          json.Number("3735928559"),
		"oct":          json.Number("493"),
		"bin":          json.Number("13"),
		"neg":          json.Number("-17"),
		"float":        json.Number("6.626e-34"),
		"plus":         json.Number("3.5"),
		"date":         "1979-05-27",
		"dt":           "1979-05-27T07:32:00Z",
		"local_time":   "07:32:00.999",
		"leap":         "2024-02-29",
		"not_a_number": nil, // serde_json::Value holds non-finite floats as null
		"ml":           "Roses are redViolets are blue\ntwo quotes \"\"inside",
		"ml_lit":       `raw \n stays`,
		"arr":          []any{json.Number("1"), json.Number("2"), json.Number("3")},
		"nested":       []any{[]any{json.Number("1"), json.Number("2")}, []any{"a", "b"}},
		"inline":       map[string]any{"a": json.Number("1"), "b": map[string]any{"c": "x"}, "d": map[string]any{"e": []any{}}},
		"server":       map[string]any{"host": "localhost", "alpha": map[string]any{"ip": "10.0.0.1"}},
		"products": []any{
			map[string]any{"name": "Hammer"},
			map[string]any{},
			map[string]any{"name": "Nail", "meta": map[string]any{"color": "gray"}, "variants": []any{map[string]any{"size": json.Number("1")}}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseTOML mismatch\n got: %s\nwant: %s", mustJSON(t, got), mustJSON(t, want))
	}
}

func TestParseTOMLRejectsInvalidDocuments(t *testing.T) {
	cases := map[string]string{
		"duplicate key":           "a = 1\na = 2\n",
		"table defined twice":     "[a]\nx = 1\n[a]\ny = 2\n",
		"key then table":          "a = 1\n[a]\n",
		"extend inline table":     "a = { b = 1 }\n[a.c]\n",
		"dotted into inline":      "a = { b = 1 }\na.c = 2\n",
		"array then array-table":  "a = [1]\n[[a]]\n",
		"dotted then header":      "[x]\na.b = 1\n[x.a]\n",
		"missing value":           "a =\n",
		"two values on a line":    "a = 1 b = 2\n",
		"unterminated string":     "a = \"abc\n",
		"bad escape":              "a = \"\\q\"\n",
		"leading zero":            "a = 012\n",
		"double underscore":       "a = 1__0\n",
		"trailing dot float":      "a = 1.\n",
		"inline trailing comma":   "a = { b = 1, }\n",
		"inline newline":          "a = { b = 1,\n c = 2 }\n",
		"impossible date":         "a = 2023-02-29\n",
		"hour out of range":       "a = 24:00:00\n",
		"signed hex":              "a = 0x-1\n",
		"exponent underscore":     "a = 1e_23\n",
		"unclosed array":          "a = [1, 2\n",
		"bare key with space":     "a b = 1\n",
		"multiline key":           "\"\"\"a\"\"\" = 1\n",
		"control char in comment": "a = 1 # \x01\n",
	}
	for name, src := range cases {
		if _, err := parseTOML([]byte(src)); err == nil {
			t.Errorf("%s: expected an error for %q", name, src)
		}
	}
}

// A Tauri.toml in the kebab-case style Tauri documents must migrate exactly like the
// equivalent camelCase tauri.conf.json, including the platform overlay merge.
func TestTranslateProjectConfigTauriTOMLMatchesJSON(t *testing.T) {
	tomlDir := t.TempDir()
	writeFile(t, filepath.Join(tomlDir, "Tauri.toml"), `
product-name = "Toml App"
version = "1.2.3"
identifier = "com.example.tomlapp"

[build]
before-dev-command = "npm run dev"
dev-url = "http://localhost:1420"
before-build-command = { script = "npm run build", cwd = ".." }
frontend-dist = "../dist"

[app]

[[app.windows]]
title = "Toml App"
width = 900
height = 640
min-width = 400
always-on-top = false

[app.security]
csp = { default-src = "'self'", script-src = ["'self'", "'unsafe-inline'"] }

[bundle]
icon = ["icons/32x32.png", "icons/icon.icns"]
resources = { "assets/data.json" = "data/data.json" }

[bundle.macOS]
minimum-system-version = "12.0"
`)
	writeFile(t, filepath.Join(tomlDir, "Tauri.macos.toml"), `
[[app.windows]]
title = "Toml App (mac)"
width = 1000
height = 700
title-bar-style = "Overlay"
`)

	jsonDir := t.TempDir()
	writeFile(t, filepath.Join(jsonDir, "tauri.conf.json"), `{
  "productName": "Toml App", "version": "1.2.3", "identifier": "com.example.tomlapp",
  "build": {
    "beforeDevCommand": "npm run dev", "devUrl": "http://localhost:1420",
    "beforeBuildCommand": {"script": "npm run build", "cwd": ".."}, "frontendDist": "../dist"
  },
  "app": {
    "windows": [{"title": "Toml App", "width": 900, "height": 640, "minWidth": 400, "alwaysOnTop": false}],
    "security": {"csp": {"default-src": "'self'", "script-src": ["'self'", "'unsafe-inline'"]}}
  },
  "bundle": {
    "icon": ["icons/32x32.png", "icons/icon.icns"],
    "resources": {"assets/data.json": "data/data.json"},
    "macOS": {"minimumSystemVersion": "12.0"}
  }
}`)
	writeFile(t, filepath.Join(jsonDir, "tauri.macos.conf.json"), `{
  "app": {"windows": [{"title": "Toml App (mac)", "width": 1000, "height": 700, "titleBarStyle": "Overlay"}]}
}`)

	fromTOML, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: tomlDir})
	if err != nil {
		t.Fatalf("Tauri.toml: %v", err)
	}
	fromJSON, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: jsonDir})
	if err != nil {
		t.Fatalf("tauri.conf.json: %v", err)
	}
	if string(fromTOML.ConfigJSON) != string(fromJSON.ConfigJSON) {
		t.Fatalf("gouri.conf.json differs\nTOML:\n%s\nJSON:\n%s", fromTOML.ConfigJSON, fromJSON.ConfigJSON)
	}
	if !reflect.DeepEqual(fromTOML.PlatformOverlays, fromJSON.PlatformOverlays) || len(fromTOML.PlatformOverlays) != 1 {
		t.Fatalf("platform overlays differ\nTOML: %q\nJSON: %q", fromTOML.PlatformOverlays, fromJSON.PlatformOverlays)
	}
	if !reflect.DeepEqual(stripFileNames(fromTOML.Warnings), stripFileNames(fromJSON.Warnings)) {
		t.Fatalf("warnings differ\nTOML: %q\nJSON: %q", fromTOML.Warnings, fromJSON.Warnings)
	}
	cfg := fromTOML.Config
	if cfg.ProductName != "Toml App" || cfg.Build.DevURL != "http://localhost:1420" ||
		cfg.Build.BeforeDevCommand == nil || cfg.Build.BeforeDevCommand.Script != "npm run dev" ||
		len(cfg.App.Windows) != 1 || cfg.App.Windows[0].Width != 900 {
		t.Fatalf("unexpected translated config: %+v", cfg)
	}
	for _, w := range fromTOML.Warnings {
		if strings.Contains(w, "-") && (strings.Contains(w, "product-name") || strings.Contains(w, "dev-url") || strings.Contains(w, "min-width")) {
			t.Fatalf("kebab-case alias reported as unknown: %s", w)
		}
	}
}

func stripFileNames(ws []string) []string {
	r := strings.NewReplacer("Tauri.macos.toml", "<overlay>", "tauri.macos.conf.json", "<overlay>", "Tauri.toml", "<base>", "tauri.conf.json", "<base>")
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = r.Replace(w)
	}
	return out
}

func TestNormalizeTauriConfigKeys(t *testing.T) {
	in := map[string]any{
		"product-name": "x",
		"app": map[string]any{
			"macos-private-api": true,
			"windows":           []any{map[string]any{"title-bar-style": "Overlay", "visible-on-all-workspaces": true}},
			"security":          map[string]any{"csp": map[string]any{"default-src": "'self'"}, "dangerous-disable-asset-csp-modification": true},
		},
		"build": map[string]any{"additional-watch-directories": []any{"x"}},
		"bundle": map[string]any{
			"macos":     map[string]any{"minimum-system-version": "12"},
			"resources": map[string]any{"product-name": "kept-as-path"},
			"windows":   map[string]any{"nsis": map[string]any{"install-icon": "a.ico"}},
		},
		"plugins": map[string]any{"some-plugin": map[string]any{"product-name": "kept"}},
	}
	got, err := normalizeTauriConfigKeys("Tauri.toml", in)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"productName": "x",
		"app": map[string]any{
			"macOSPrivateApi": true,
			"windows":         []any{map[string]any{"titleBarStyle": "Overlay", "visibleOnAllWorkspaces": true}},
			"security":        map[string]any{"csp": map[string]any{"default-src": "'self'"}, "dangerousDisableAssetCspModification": true},
		},
		"build": map[string]any{"additionalWatchFolders": []any{"x"}},
		"bundle": map[string]any{
			"macOS":     map[string]any{"minimumSystemVersion": "12"},
			"resources": map[string]any{"product-name": "kept-as-path"},
			"windows":   map[string]any{"nsis": map[string]any{"installerIcon": "a.ico"}},
		},
		"plugins": map[string]any{"some-plugin": map[string]any{"product-name": "kept"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalize mismatch\n got: %s\nwant: %s", mustJSON(t, got), mustJSON(t, want))
	}

	// serde rejects an object that sets a field through both its name and an alias.
	_, err = normalizeTauriConfigKeys("Tauri.toml", map[string]any{"build": map[string]any{"devUrl": "a", "dev-url": "b"}})
	if err == nil || !strings.Contains(err.Error(), "build.devUrl") {
		t.Fatalf("expected a duplicate-field error naming build.devUrl, got %v", err)
	}
}

func TestTauriConfJSONAcceptsJSON5Syntax(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{
  // comments and trailing commas are valid JSON5, which tauri-cli accepts in .json files
  productName: 'Json5 In Json', version: '1.0.0', identifier: 'com.example.jj',
  app: { windows: [{ title: 'w', }], },
}`)
	res, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if res.Config.ProductName != "Json5 In Json" {
		t.Fatalf("productName = %q", res.Config.ProductName)
	}

	writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{ "productName": `)
	if _, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir}); err == nil {
		t.Fatal("expected a parse error for invalid JSON")
	}
}
