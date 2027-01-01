package migrate

import (
	"encoding/json"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

func TestMigrateLegacyFixtureAndRunGeneratedTests(t *testing.T) {
	fixtureRoot := filepath.Join("..", "..", "examples", "tauri-legacy-fixture")
	outDir := t.TempDir()

	report, err := Run(Options{
		SourcePath:  fixtureRoot,
		OutputDir:   outDir,
		PackageName: "migrated",
	})
	if err != nil {
		t.Fatalf("Run migration failed: %v", err)
	}

	// Verify emitted gouri.conf.json parses cleanly through core.LoadConfig.
	confPath := filepath.Join(outDir, "gouri.conf.json")
	cfg, err := core.LoadConfig(confPath)
	if err != nil {
		t.Fatalf("core.LoadConfig(%q) failed: %v", confPath, err)
	}

	if cfg.ProductName != "TauriLegacyFixture" {
		t.Errorf("ProductName = %q, want %q", cfg.ProductName, "TauriLegacyFixture")
	}
	if cfg.Version != "0.2.0" {
		t.Errorf("Version = %q, want %q", cfg.Version, "0.2.0")
	}
	if cfg.Identifier != "com.example.tauri.legacy" {
		t.Errorf("Identifier = %q, want %q", cfg.Identifier, "com.example.tauri.legacy")
	}
	if cfg.Build.DevURL != "http://localhost:5173" {
		t.Errorf("Build.DevURL = %q, want %q", cfg.Build.DevURL, "http://localhost:5173")
	}
	// The output dir lives outside the fixture project, so the Tauri-relative "../dist"
	// is rebased to the absolute fixture dist path instead of a dangling relative path.
	wantDist, _ := filepath.Abs(filepath.Join(fixtureRoot, "dist"))
	if cfg.Build.FrontendDist != filepath.ToSlash(wantDist) {
		t.Errorf("Build.FrontendDist = %q, want %q", cfg.Build.FrontendDist, filepath.ToSlash(wantDist))
	}
	if len(cfg.App.Windows) != 1 {
		t.Fatalf("len(App.Windows) = %d, want 1", len(cfg.App.Windows))
	}
	win := cfg.App.Windows[0]
	if win.Label != "main" || win.Title != "Tauri Legacy Fixture" || win.Width != 960 || win.Height != 640 || !win.Resizable {
		t.Errorf("unexpected window options: %+v", win)
	}
	if !cfg.App.UseTauriOrigin {
		t.Errorf("expected app.useTauriOrigin=true, got false")
	}
	if strings.Contains(cfg.App.Security.CSP, "gouri:") {
		t.Errorf("expected migrated CSP not to inject gouri:, got %q", cfg.App.Security.CSP)
	}

	// Verify extracted struct ProjectSummary.
	if len(report.Structs) != 1 {
		t.Fatalf("len(report.Structs) = %d, want 1", len(report.Structs))
	}
	ps := report.Structs[0]
	if ps.Name != "ProjectSummary" {
		t.Errorf("struct Name = %q, want ProjectSummary", ps.Name)
	}
	if len(ps.Fields) != 3 {
		t.Fatalf("len(ProjectSummary.Fields) = %d, want 3", len(ps.Fields))
	}
	wantFields := []struct {
		goName string
		goType string
		json   string
	}{
		{"Name", "string", "name"},
		{"FileCount", "uint", "file_count"},
		{"Tags", "[]string", "tags"},
	}
	for i, wf := range wantFields {
		got := ps.Fields[i]
		if got.GoName != wf.goName || got.GoType != wf.goType || got.JSONName != wf.json {
			t.Errorf("field[%d] = %+v, want goName=%s goType=%s json=%s", i, got, wf.goName, wf.goType, wf.json)
		}
	}

	// Verify extracted commands (sorted alphabetically: greet, summarize_project).
	if len(report.Commands) != 2 {
		t.Fatalf("len(report.Commands) = %d, want 2", len(report.Commands))
	}
	greet := report.Commands[0]
	if greet.Name != "greet" || greet.GoMethodName != "Greet" || greet.GoReturn != "string" || greet.IsAsync {
		t.Errorf("unexpected greet command: %+v", greet)
	}
	if len(greet.Params) != 1 || greet.Params[0].RustName != "name" || greet.Params[0].GoType != "string" {
		t.Errorf("unexpected greet params: %+v", greet.Params)
	}

	sum := report.Commands[1]
	if sum.Name != "summarize_project" || sum.GoMethodName != "SummarizeProject" || sum.GoReturn != "ProjectSummary" || !sum.IsAsync || !sum.ReturnsResult {
		t.Errorf("unexpected summarize_project command: %+v", sum)
	}
	if len(sum.Params) != 2 {
		t.Fatalf("len(summarize_project.Params) = %d, want 2", len(sum.Params))
	}
	if sum.Params[0].GoType != "string" || sum.Params[1].GoType != "*bool" || !sum.Params[1].Optional {
		t.Errorf("unexpected summarize_project params: %+v", sum.Params)
	}

	// Verify capability mappings.
	capMap := make(map[string]string, len(report.Capabilities))
	for _, c := range report.Capabilities {
		capMap[c.Permission] = c.GouriPlugin
	}
	if capMap["dialog:default"] != "plugin:dialog|open" {
		t.Errorf("dialog:default mapped to %q, want plugin:dialog|open", capMap["dialog:default"])
	}
	if capMap["fs:allow-read-text-file"] != "plugin:fs|readTextFile" {
		t.Errorf("fs:allow-read-text-file mapped to %q, want plugin:fs|readTextFile", capMap["fs:allow-read-text-file"])
	}
	if capMap["clipboard-manager:allow-write-text"] != "plugin:clipboard|writeText" {
		t.Errorf("clipboard-manager:allow-write-text mapped to %q, want plugin:clipboard|writeText", capMap["clipboard-manager:allow-write-text"])
	}

	// Create a standalone go.mod in outDir and run `CGO_ENABLED=0 go test ./...`
	// to prove generated backend_migrated.go + backend_migrated_test.go compile and pass.
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	_ = os.Remove(filepath.Join(outDir, "go.mod"))
	if _, _, _, err := ensureGoMod(outDir, "gouri_migrated_smoke", repoRoot, nil); err != nil {
		t.Fatalf("write temp go.mod: %v", err)
	}

	cmd := exec.Command("go", "test", "-v", "./...")
	cmd.Dir = outDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("CGO_ENABLED=0 go test ./... in generated dir failed: %v\nOutput:\n%s", err, string(output))
	}
	if !strings.Contains(string(output), "TestGreetCommand") || !strings.Contains(string(output), "TestSummarizeProjectCommand") {
		t.Errorf("expected generated tests to run, got output:\n%s", string(output))
	}
}

func TestMigrateDirectSrcTauriPath(t *testing.T) {
	srcTauriPath := filepath.Join("..", "..", "examples", "tauri-legacy-fixture", "src-tauri")
	outDir := t.TempDir()

	report, err := Run(Options{
		SourcePath:  srcTauriPath,
		OutputDir:   outDir,
		PackageName: "backend",
	})
	if err != nil {
		t.Fatalf("Run with direct src-tauri path failed: %v", err)
	}
	if report.PackageName != "backend" {
		t.Errorf("PackageName = %q, want backend", report.PackageName)
	}
	if len(report.Commands) != 2 {
		t.Errorf("len(Commands) = %d, want 2", len(report.Commands))
	}
}

func TestTranslateConfigV1Fallback(t *testing.T) {
	v1JSON := []byte(`{
		"package": {
			"productName": "LegacyV1App",
			"version": "1.4.2"
		},
		"build": {
			"devPath": "http://localhost:3000",
			"distDir": "../build"
		},
		"tauri": {
			"bundle": {
				"identifier": "org.example.v1app"
			},
			"windows": [
				{
					"title": "Main V1",
					"width": 800,
					"height": 600,
					"resizable": false
				}
			],
			"security": {
				"csp": "script-src 'self'"
			}
		}
	}`)

	cfg, warnings, err := TranslateConfigBytes(v1JSON, "fallback")
	if err != nil {
		t.Fatalf("TranslateConfigBytes failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if cfg.ProductName != "LegacyV1App" || cfg.Version != "1.4.2" || cfg.Identifier != "org.example.v1app" {
		t.Errorf("unexpected metadata: %+v", cfg)
	}
	if cfg.Build.DevURL != "http://localhost:3000" || cfg.Build.FrontendDist != "../build" {
		t.Errorf("unexpected build config: %+v", cfg.Build)
	}
	if len(cfg.App.Windows) != 1 || cfg.App.Windows[0].Resizable {
		t.Errorf("unexpected v1 window config: %+v", cfg.App.Windows)
	}
	if !cfg.App.UseTauriOrigin {
		t.Errorf("expected app.useTauriOrigin=true, got false")
	}
	if strings.Contains(cfg.App.Security.CSP, "gouri:") {
		t.Errorf("expected migrated CSP not to inject gouri:, got %q", cfg.App.Security.CSP)
	}
}

func TestParseRustSourceEdgeCases(t *testing.T) {
	rust := `
use std::collections::HashMap;
use serde::{Deserialize, Serialize};

// Comment mentioning #[tauri::command] fn fake_cmd() {}
/* Block comment
   pub struct FakeStruct { pub a: String }
*/

#[derive(Debug, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ComplexPayload {
    pub item_id: i64,
    #[serde(rename = "customLabel")]
    pub label_text: String,
    pub raw_bytes: Vec<u8>,
    pub metadata: HashMap<String, serde_json::Value>,
    pub optional_score: Option<f64>,
    #[serde(skip)]
    pub internal_only: String,
}

struct NonSerdeState {
    count: usize,
}

#[tauri::command(rename_all = "snake_case")]
pub async fn process_batch(
    state: tauri::State<'_, NonSerdeState>,
    window: WebviewWindow,
    app: AppHandle,
    payload: ComplexPayload,
    dry_run: Option<bool>,
) -> Result<(), String> {
    let _c = '}';
    let _s = "/* not a comment */";
    Ok(())
}
`

	structs, cmds := ParseRustSource("src/commands.rs", rust)
	if len(structs) != 1 {
		t.Fatalf("len(structs) = %d, want 1 (%+v)", len(structs), structs)
	}
	st := structs[0]
	if st.Name != "ComplexPayload" || st.RenameAll != "camelCase" {
		t.Fatalf("unexpected struct: %+v", st)
	}

	wantStructFields := []struct {
		goName string
		goType string
		json   string
	}{
		{"ItemID", "int64", "itemId"},
		{"LabelText", "string", "customLabel"},
		{"RawBytes", "[]byte", "rawBytes"},
		{"Metadata", "map[string]any", "metadata"},
		{"OptionalScore", "*float64", "optionalScore"},
		{"InternalOnly", "string", "-"},
	}
	if len(st.Fields) != len(wantStructFields) {
		t.Fatalf("len(fields) = %d, want %d", len(st.Fields), len(wantStructFields))
	}
	for i, wf := range wantStructFields {
		f := st.Fields[i]
		if f.GoName != wf.goName || f.GoType != wf.goType || f.JSONName != wf.json {
			t.Errorf("field[%d] = %+v, want goName=%s goType=%s json=%s", i, f, wf.goName, wf.goType, wf.json)
		}
	}

	if len(cmds) != 1 {
		t.Fatalf("len(cmds) = %d, want 1 (%+v)", len(cmds), cmds)
	}
	cmd := cmds[0]
	if cmd.Name != "process_batch" || !cmd.IsAsync || cmd.GoReturn != "" || !cmd.ReturnsResult {
		t.Errorf("unexpected cmd: %+v", cmd)
	}
	if len(cmd.InjectedParams) != 3 {
		t.Errorf("len(InjectedParams) = %d, want 3 (%+v)", len(cmd.InjectedParams), cmd.InjectedParams)
	}
	if len(cmd.Params) != 2 {
		t.Fatalf("len(Params) = %d, want 2 (%+v)", len(cmd.Params), cmd.Params)
	}
	if cmd.Params[0].JSONName != "payload" || cmd.Params[0].GoType != "ComplexPayload" {
		t.Errorf("param[0] = %+v", cmd.Params[0])
	}
	if cmd.Params[1].JSONName != "dry_run" || cmd.Params[1].GoType != "*bool" {
		t.Errorf("param[1] = %+v", cmd.Params[1])
	}

	// Verify generated code compiles cleanly via gofmt and go test in temp dir.
	outDir := t.TempDir()
	backendBytes, err := GenerateBackendGo("edge", structs, cmds)
	if err != nil {
		t.Fatalf("GenerateBackendGo failed: %v", err)
	}
	if !strings.Contains(string(backendBytes), "Skipped Tauri runtime params:") {
		t.Errorf("expected skipped Tauri runtime params comment in generated code:\n%s", string(backendBytes))
	}
	if !strings.Contains(string(backendBytes), "TODO(gouri-migrate): port logic from src/commands.rs:") {
		t.Errorf("expected TODO(gouri-migrate) comment in generated code:\n%s", string(backendBytes))
	}

	testBytes, err := GenerateBackendTestGo("edge", structs, cmds)
	if err != nil {
		t.Fatalf("GenerateBackendTestGo failed: %v", err)
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ensureGoMod(outDir, "edge", repoRoot, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "backend_migrated.go"), backendBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "backend_migrated_test.go"), testBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	goTest := exec.Command("go", "test", "-v", "./...")
	goTest.Dir = outDir
	goTest.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := goTest.CombinedOutput(); err != nil {
		t.Fatalf("generated edge-case package failed go test: %v\n%s", err, string(out))
	}
}

func runGoVetAndTestInDir(t *testing.T, dir string) {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	_ = os.Remove(filepath.Join(dir, "go.mod"))
	if _, _, _, err := ensureGoMod(dir, "p0check", repoRoot, nil); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	for _, args := range [][]string{{"vet", "./..."}, {"test", "-v", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
		}
	}
}

func TestP0TuplesFixedArraysAndWrappers(t *testing.T) {
	cases := []struct {
		rustType string
		wantGo   string
		wantOpt  bool
	}{
		{"Vec<(PathBuf, u64)>", "[][]any", false},
		{"Vec<(String, String)>", "[][]any", false},
		{"Option<(f64, f64, f64, f64)>", "*[]any", true},
		{"Option<Vec<[f64; 2]>>", "*[][]float64", true},
		{"[u8; 32]", "[]byte", false},
		{"[f32; 4]", "[]float32", false},
		{"[[u8; 4]; 2]", "[][]byte", false},
		{"&'a mut str", "string", false},
		{"&'static [u8]", "[]byte", false},
		{"Arc<Mutex<Cow<'_, str>>>", "string", false},
		{"RwLock<Pin<Box<u64>>>", "uint64", false},
		{"impl Into<String>", "any", false},
		{"Box<dyn std::error::Error + Send + Sync>", "any", false},
		{"unsafe extern \"C\" fn(*mut c_void) -> i32", "any", false},
		{"()", "", false},
	}

	for _, tc := range cases {
		gotGo, gotOpt := MapRustType(tc.rustType)
		if gotGo != tc.wantGo || gotOpt != tc.wantOpt {
			t.Errorf("MapRustType(%q) = (%q, %v), want (%q, %v)", tc.rustType, gotGo, gotOpt, tc.wantGo, tc.wantOpt)
		}
		if gotGo != "" && !IsValidGoType(gotGo) {
			t.Errorf("MapRustType(%q) produced invalid Go type %q", tc.rustType, gotGo)
		}
	}

	if IsValidGoType("[](String, String)") || IsValidGoType("*[][f64") || IsValidGoType("'a") || IsValidGoType("foo::bar") {
		t.Fatal("IsValidGoType must reject malformed Rust type remnants")
	}
}

func TestP0EnumsTypeAliasesCrateTypesAndSafetyNet(t *testing.T) {
	tmpRoot := t.TempDir()
	srcDir := filepath.Join(tmpRoot, "src-tauri", "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpRoot, "src-tauri", "tauri.conf.json"), []byte(`{
		"productName": "P0App",
		"version": "1.0.0",
		"identifier": "com.example.p0"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	rustSrc := `
#[derive(Serialize, Deserialize)]
#[cfg_attr(test, derive(TS))]
pub enum CaptionFormat { Srt, Vtt, Ass }

enum InternalMode { Fast, Accurate }

pub type LutSample = [f32; 3];
pub type FrameKey = (String, i64);
pub type FrameMap = HashMap<FrameKey, Vec<(PathBuf, u64)>>;
pub type SelfReexport = crate::sub::SelfReexport;

#[derive(Serialize, Deserialize)]
pub struct MediaPayload {
    pub id: uuid::Uuid,
    pub path: std::path::PathBuf,
    pub created_at: DateTime<Utc>,
    pub naive_dt: NaiveDateTime,
    pub naive_d: NaiveDate,
    pub sys_time: SystemTime,
    pub raw_val: serde_json::Value,
    pub extra: serde_json::Map<String, Value>,
    pub duration_ns: Duration,
    pub blob: Bytes,
    pub homepage: url::Url,
    pub price: Decimal,
    pub points: Option<Vec<[f64; 2]>>,
    pub rect: Option<(f64, f64, f64, f64)>,
    pub key_hash: [u8; 32],
    pub fmt: CaptionFormat,
    pub by_enum_key: HashMap<CaptionFormat, f64>,
    pub ext: ExternalCrateStruct,
    pub lut: LutSample,
}

#[tauri::command]
pub async fn inspect_media(
    items: Vec<(PathBuf, u64)>,
    payload: MediaPayload,
) -> Result<ExternalReturnType, String> {
    Ok(unreachable!())
}
`
	if err := os.WriteFile(filepath.Join(srcDir, "lib.rs"), []byte(rustSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(tmpRoot, "out")
	report, err := Run(Options{
		SourcePath:  tmpRoot,
		OutputDir:   outDir,
		PackageName: "p0types",
	})
	if err != nil {
		t.Fatalf("migrate.Run failed: %v", err)
	}

	backendBytes, err := os.ReadFile(filepath.Join(outDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	backend := string(backendBytes)

	for _, want := range []string{
		"type CaptionFormat = any",
		"type InternalMode = any",
		"type LutSample = []float32",
		"type FrameKey = []any",
		"type FrameMap = map[string][][]any",
		"type SelfReexport = any",
		"type ExternalCrateStruct = any",
		"type ExternalReturnType = any",
		"Id         string",
		"Path       string",
		"CreatedAt  string",
		"NaiveDt    string",
		"NaiveD     string",
		"SysTime    string",
		"RawVal     any",
		"Extra      map[string]any",
		"DurationNs int64",
		"Blob       []byte",
		"Homepage   string",
		"Price      string",
		"Points     *[][]float64",
		"Rect       *[]any",
		"KeyHash    []byte",
		"ByEnumKey  map[string]float64",
	} {
		if !strings.Contains(backend, want) {
			t.Errorf("backend_migrated.go missing %q\n--- generated ---\n%s", want, backend)
		}
	}

	joinedWarnings := strings.Join(report.Warnings, "\n")
	if !strings.Contains(joinedWarnings, "ExternalCrateStruct") || !strings.Contains(joinedWarnings, "ExternalReturnType") {
		t.Errorf("expected unresolved type warnings for ExternalCrateStruct & ExternalReturnType, got: %v", report.Warnings)
	}

	runGoVetAndTestInDir(t, outDir)
}

func TestP0StateAliasAndCommandArgInjection(t *testing.T) {
	tmpRoot := t.TempDir()
	srcDir := filepath.Join(tmpRoot, "src-tauri", "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpRoot, "src-tauri", "tauri.conf.json"), []byte(`{
		"productName": "StateApp",
		"version": "1.0.0",
		"identifier": "com.example.state"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Put commands in a_commands.rs (alphabetically before z_state.rs) to verify cross-file alias detection.
	cmdSrc := `
#[tauri::command]
pub async fn save_doc(
    session: ProjectSession<'_>,
    alt: AltState,
    custom: CustomExtractor,
    req: ipc::Request<'_>,
    ch: Channel<String>,
    wv: Webview,
    doc_id: String,
) -> Result<(), String> {
    Ok(())
}
`
	stateSrc := `
pub type ProjectSession<'a> = State<'a, ProjectSessions>;
pub type AltState = tauri::State<'_, AppState>;

pub struct CustomExtractor(Arc<AppState>);

impl<'de, R: Runtime> CommandArg<'de, R> for CustomExtractor {
    fn from_command(_cmd: CommandItem<'de, R>) -> Result<Self, InvokeError> {
        todo!()
    }
}
`
	if err := os.WriteFile(filepath.Join(srcDir, "a_commands.rs"), []byte(cmdSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "z_state.rs"), []byte(stateSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(tmpRoot, "out")
	report, err := Run(Options{
		SourcePath:  tmpRoot,
		OutputDir:   outDir,
		PackageName: "statepkg",
	})
	if err != nil {
		t.Fatalf("migrate.Run failed: %v", err)
	}
	if len(report.Commands) != 1 {
		t.Fatalf("len(Commands) = %d, want 1", len(report.Commands))
	}
	cmd := report.Commands[0]
	if len(cmd.InjectedParams) != 5 {
		t.Fatalf("len(InjectedParams) = %d, want 5 (%+v)", len(cmd.InjectedParams), cmd.InjectedParams)
	}
	if len(cmd.Params) != 2 || cmd.Params[0].RustName != "ch" || cmd.Params[0].GoType != "string" || cmd.Params[1].RustName != "doc_id" {
		t.Fatalf("expected channel token and doc_id in Params, got %+v", cmd.Params)
	}

	runGoVetAndTestInDir(t, outDir)
}

func TestP0SkipTestsDeduplicateAndWindowExtras(t *testing.T) {
	tmpRoot := t.TempDir()
	srcDir := filepath.Join(tmpRoot, "src-tauri", "src")
	testsSubDir := filepath.Join(srcDir, "tests")
	if err := os.MkdirAll(testsSubDir, 0o755); err != nil {
		t.Fatal(err)
	}

	tauriConf := `{
  "productName": "WindowExtras",
  "version": "1.2.3",
  "identifier": "com.example.win",
  "app": {
    "windows": [
      {
        "label": "main",
        "title": "Main",
        "width": 1280,
        "height": 800,
        "minWidth": 960,
        "minHeight": 640,
        "resizable": true,
        "visible": false,
        "titleBarStyle": "Overlay",
        "hiddenTitle": true,
        "transparent": true
      }
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(tmpRoot, "src-tauri", "tauri.conf.json"), []byte(tauriConf), 0o644); err != nil {
		t.Fatal(err)
	}

	// Test-only files that must be skipped by default.
	if err := os.WriteFile(filepath.Join(srcDir, "foo_test.rs"), []byte(`#[tauri::command] fn from_foo_test() {}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "bar_tests.rs"), []byte(`#[tauri::command] fn do_work() {}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(testsSubDir, "helper.rs"), []byte(`#[tauri::command] fn from_tests_dir() {}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Duplicate structs & commands + inline #[cfg(test)] blocks/items.
	modA := `
#[cfg(test)]
use ts_rs::TS;

#[derive(Serialize, Deserialize)]
pub struct Actor {
    pub id: String,
}

#[derive(Serialize, Deserialize)]
pub struct DoWorkArgs {
    pub note: String,
}

#[tauri::command]
pub fn do_work(label: String) -> String { label }

#[cfg(test)]
#[tauri::command]
fn inline_test_cmd() {}

#[cfg(test)]
mod tests {
    #[derive(Serialize)]
    pub struct InlineTestStruct { pub x: i32 }

    #[tauri::command]
    fn inside_cfg_test_mod() {}
}
`
	modB := `
#[derive(Serialize, Deserialize)]
pub struct Actor {
    pub id: String,
    pub display_name: String,
}

#[tauri::command]
pub fn do_work(label: String) -> String { label }
`
	if err := os.WriteFile(filepath.Join(srcDir, "mod_a.rs"), []byte(modA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "mod_b.rs"), []byte(modB), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(tmpRoot, "out")
	report, err := Run(Options{
		SourcePath:  tmpRoot,
		OutputDir:   outDir,
		PackageName: "dedup",
	})
	if err != nil {
		t.Fatalf("migrate.Run failed: %v", err)
	}

	if len(report.Commands) != 1 || report.Commands[0].Name != "do_work" {
		t.Fatalf("expected exactly 1 deduplicated command do_work, got %+v", report.Commands)
	}
	if len(report.Structs) != 2 {
		t.Fatalf("expected 2 deduplicated structs (Actor, DoWorkArgs), got %+v", report.Structs)
	}
	if report.Structs[0].Name != "Actor" || len(report.Structs[0].Fields) != 2 {
		t.Errorf("expected richer Actor struct with 2 fields, got %+v", report.Structs[0])
	}

	// Verify gouri.conf.json preserves window extras AND passes core.LoadConfig.
	confPath := filepath.Join(outDir, "gouri.conf.json")
	if _, err := core.LoadConfig(confPath); err != nil {
		t.Fatalf("core.LoadConfig failed: %v", err)
	}
	rawConfBytes, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(rawConfBytes, &parsed); err != nil {
		t.Fatal(err)
	}
	appMap := parsed["app"].(map[string]any)
	wins := appMap["windows"].([]any)
	win0 := wins[0].(map[string]any)
	if win0["visible"] != false || win0["minWidth"] != float64(960) || win0["minHeight"] != float64(640) ||
		win0["titleBarStyle"] != "Overlay" || win0["hiddenTitle"] != true || win0["transparent"] != true {
		t.Fatalf("window extras not preserved in gouri.conf.json: %#v", win0)
	}

	runGoVetAndTestInDir(t, outDir)
}

func TestP0MalformedGoTypeDegradesCleanlyToAny(t *testing.T) {
	structs := []RustStruct{
		{
			Name:       "BrokenInput",
			SourceFile: "src/broken.rs",
			Line:       1,
			Fields: []RustField{
				{RustName: "bad_tuple", GoName: "BadTuple", RustType: "(String, String)", GoType: "[](String, String)", JSONName: "bad_tuple"},
				{RustName: "bad_array", GoName: "BadArray", RustType: "[f64; 2]", GoType: "*[][f64", JSONName: "bad_array"},
				{RustName: "bad_life", GoName: "BadLife", RustType: "&'a str", GoType: "'a", JSONName: "bad_life"},
			},
		},
	}
	cmds := []RustCommand{
		{
			Name:         "broken_cmd",
			GoMethodName: "BrokenCmd",
			SourceFile:   "src/broken.rs",
			Line:         10,
			Params: []RustParam{
				{RustName: "arg", GoName: "Arg", JSONName: "arg", RustType: "foo::bar", GoType: "foo::bar"},
			},
			GoReturn: "bad;type",
		},
	}

	backendBytes, warnings, err := GenerateBackendGoWithTypes("broken", structs, nil, nil, cmds)
	if err != nil {
		t.Fatalf("GenerateBackendGoWithTypes failed instead of degrading cleanly: %v", err)
	}
	if len(warnings) == 0 {
		t.Fatal("expected fallback diagnostic warnings for invalid Go types")
	}
	src := string(backendBytes)
	if strings.Contains(src, "[](String") || strings.Contains(src, "*[][f64") || strings.Contains(src, "foo::bar") || strings.Contains(src, "bad;type") {
		t.Fatalf("invalid Go type leaked into generated output:\n%s", src)
	}

	testBytes, err := GenerateBackendTestGo("broken", structs, cmds)
	if err != nil {
		t.Fatalf("GenerateBackendTestGo failed: %v", err)
	}
	outDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outDir, "backend_migrated.go"), backendBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "backend_migrated_test.go"), testBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	runGoVetAndTestInDir(t, outDir)
}

func TestTranslateConfigPreservesFullWindowOptionsAndRewritesCSP(t *testing.T) {
	tauriConf := []byte(`{
  "productName": "FullWinApp",
  "version": "2.0.0",
  "identifier": "com.example.fullwin",
  "build": {
    "devUrl": "http://localhost:1420",
    "frontendDist": "../dist"
  },
  "app": {
    "windows": [
      {
        "label": "main",
        "title": "Main Overlay",
        "width": 1280,
        "height": 800,
        "minWidth": 1024,
        "minHeight": 720,
        "resizable": true,
        "visible": false,
        "titleBarStyle": "Overlay",
        "hiddenTitle": true,
        "transparent": true
      }
    ],
    "security": {
      "csp": "default-src 'self' ipc: asset: tauri: http://ipc.localhost https://asset.localhost; img-src 'self' asset: https://asset.localhost data:; connect-src ipc: http://tauri.localhost https://tauri.localhost https://ipc.localhost http://asset.localhost"
    }
  }
}`)

	cfg, confBytes, _, err := TranslateConfigBytesWithJSON(tauriConf, "fallback")
	if err != nil {
		t.Fatalf("TranslateConfigBytesWithJSON failed: %v", err)
	}

	if len(cfg.App.Windows) != 1 {
		t.Fatalf("len(cfg.App.Windows) = %d, want 1", len(cfg.App.Windows))
	}
	win := cfg.App.Windows[0]
	if win.Visible == nil || *win.Visible != false {
		t.Errorf("win.Visible = %v, want *false", win.Visible)
	}
	if !win.Transparent {
		t.Errorf("win.Transparent = false, want true")
	}
	if win.TitleBarStyle != "Overlay" {
		t.Errorf("win.TitleBarStyle = %q, want Overlay", win.TitleBarStyle)
	}
	if !win.HiddenTitle {
		t.Errorf("win.HiddenTitle = false, want true")
	}
	if win.MinWidth != 1024 || win.MinHeight != 720 {
		t.Errorf("win min size = (%d, %d), want (1024, 720)", win.MinWidth, win.MinHeight)
	}

	if !cfg.App.UseTauriOrigin {
		t.Errorf("expected app.useTauriOrigin=true, got false")
	}
	csp := cfg.App.Security.CSP
	for _, wantToken := range []string{
		"default-src 'self'",
		"ipc:", "asset:", "tauri:",
		"http://ipc.localhost", "https://asset.localhost", "http://asset.localhost",
		"http://tauri.localhost", "https://tauri.localhost", "https://ipc.localhost",
		"data:",
	} {
		if !strings.Contains(csp, wantToken) {
			t.Errorf("migrated CSP missing %q: %q", wantToken, csp)
		}
	}
	if strings.Contains(csp, "gouri:") {
		t.Errorf("expected migrated CSP not to inject gouri:, got %q", csp)
	}
	if d := cfg.App.Security.DangerousDisableAssetCSPModification; d == nil || d.All || d.Directives != nil {
		t.Errorf("dangerousDisableAssetCspModification = %+v, want the false of Tauri", d)
	}

	// Verify serialized gouri.conf.json round-trips cleanly through core.ParseConfig.
	reparsed, err := core.ParseConfig(confBytes)
	if err != nil {
		t.Fatalf("core.ParseConfig(confBytes) failed: %v", err)
	}
	rw := reparsed.App.Windows[0]
	if rw.Visible == nil || *rw.Visible != false || !rw.Transparent || rw.TitleBarStyle != "Overlay" || !rw.HiddenTitle || rw.MinWidth != 1024 || rw.MinHeight != 720 {
		t.Fatalf("round-tripped window mismatch: %+v", rw)
	}
}

func TestCapabilityMappingsProcessUpdaterWindowState(t *testing.T) {
	tmpDir := t.TempDir()
	capDir := filepath.Join(tmpDir, "capabilities")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		t.Fatal(err)
	}
	capJSON := `{
  "identifier": "default",
  "permissions": [
    "process:allow-restart",
    "process:default",
    "updater:default",
    "updater:allow-check",
    "window-state:default",
    "window-state:allow-restore-state"
  ]
}`
	if err := os.WriteFile(filepath.Join(capDir, "default.json"), []byte(capJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	mappings, warnings, err := ScanCapabilities(tmpDir)
	if err != nil {
		t.Fatalf("ScanCapabilities failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}

	got := make(map[string]CapabilityMapping, len(mappings))
	for _, m := range mappings {
		got[m.Permission] = m
	}

	want := map[string]string{
		"process:allow-restart":            "plugin:process|relaunch",
		"process:default":                  "plugin:process|relaunch",
		"updater:default":                  "plugin:updater|check",
		"updater:allow-check":              "plugin:updater|check",
		"window-state:default":             "plugin:window|*",
		"window-state:allow-restore-state": "plugin:window|*",
	}
	for perm, wantPlugin := range want {
		m, ok := got[perm]
		if !ok {
			t.Fatalf("missing mapping for %q", perm)
		}
		if !m.Supported {
			t.Errorf("permission %q marked unsupported: %+v", perm, m)
		}
		if m.GouriPlugin != wantPlugin {
			t.Errorf("permission %q mapped to %q, want %q", perm, m.GouriPlugin, wantPlugin)
		}
	}
}

func TestCapabilityMappingsWave1Plugins(t *testing.T) {
	tmpDir := t.TempDir()
	capDir := filepath.Join(tmpDir, "capabilities")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		t.Fatal(err)
	}
	capJSON := `{
  "identifier": "default",
  "permissions": [
    "tray:default",
    "menu:default",
    "global-shortcut:allow-register",
    "autostart:allow-enable",
    "deep-link:default"
  ]
}`
	if err := os.WriteFile(filepath.Join(capDir, "default.json"), []byte(capJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	mappings, warnings, err := ScanCapabilities(tmpDir)
	if err != nil {
		t.Fatalf("ScanCapabilities failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}

	got := make(map[string]CapabilityMapping, len(mappings))
	for _, m := range mappings {
		got[m.Permission] = m
	}

	want := map[string]string{
		"tray:default":                   "plugin:tray|*",
		"menu:default":                   "plugin:menu|*",
		"global-shortcut:allow-register": "plugin:global-shortcut|*",
		"autostart:allow-enable":         "plugin:autostart|*",
		"deep-link:default":              "plugin:deep-link|*",
	}
	for perm, wantPlugin := range want {
		m, ok := got[perm]
		if !ok {
			t.Fatalf("missing mapping for %q", perm)
		}
		if !m.Supported || m.GouriPlugin != wantPlugin {
			t.Errorf("permission %q = %+v, want supported=%v plugin=%q", perm, m, true, wantPlugin)
		}
	}
}

func TestMigrateWarnsAboutPreservedStaticAssetHandler(t *testing.T) {
	r, src := pluginApp(t, `{"identifier":"org.example.viewer","app":{"security":{"assetProtocol":{"enable":true,"scope":[]}}}}`, `[package]
name="viewer"
version="1.0.0"
[dependencies]
tauri={version="2",features=["protocol-asset"]}`, "")
	if strings.Contains(src, `WithProtocolHandler("asset",`) {
		t.Fatal("generated an override for asset://")
	}
	old := `package main
func main() {
	if ap := cfg.App.Security.AssetProtocol; ap != nil && ap.Enable {
		assetScope := plugin.NewFSScope(ap.Scope, resolver)
		assetHandler := protocol.NewAssetHandler(assetScope)
		opts = append(opts, gourirt.WithProtocolHandler("asset", assetHandler.Handle))
	}
}`
	if err := os.WriteFile(r.MainGoPath, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	next, err := Run(Options{SourcePath: r.SourcePath, OutputDir: filepath.Dir(r.MainGoPath)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(next.Warnings, " "), "older generated asset handler") {
		t.Fatalf("missing warning: %v", next.Warnings)
	}
	if got, err := os.ReadFile(r.MainGoPath); err != nil || string(got) != old {
		t.Fatalf("changed user entry point: %v", err)
	}
}

func TestMigratePkgMainGeneratesBootableMainGoAndPlaceholderDist(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	fixtureRoot := filepath.Join(repoRoot, "examples", "tauri-legacy-fixture")
	outDir := filepath.Join(t.TempDir(), "gouri-backend")

	report, err := Run(Options{
		SourcePath:       fixtureRoot,
		OutputDir:        outDir,
		PackageName:      "main",
		GouriRepoReplace: repoRoot,
	})
	if err != nil {
		t.Fatalf("migrate.Run failed: %v", err)
	}

	wantMainPath := filepath.Join(outDir, "main.go")
	if report.MainGoPath != wantMainPath {
		t.Fatalf("report.MainGoPath = %q, want %q", report.MainGoPath, wantMainPath)
	}
	mainBytes, err := os.ReadFile(wantMainPath)
	if err != nil {
		t.Fatalf("read generated main.go: %v", err)
	}
	formatted, err := format.Source(mainBytes)
	if err != nil {
		t.Fatalf("generated main.go is not valid Go: %v", err)
	}
	if string(formatted) != string(mainBytes) {
		t.Fatalf("generated main.go is not gofmt-formatted")
	}
	mainSrc := string(mainBytes)
	// Local files must only be reachable through the scoped asset protocol;
	// serving $HOME and the temp dir over gouri:// exposed every user file.
	for _, banned := range []string{"protocol.WithLocalFileRoot(", "os.UserHomeDir()"} {
		if strings.Contains(mainSrc, banned) {
			t.Fatalf("generated main.go must not contain %q", banned)
		}
	}
	if strings.Contains(mainSrc, `WithProtocolHandler("asset"`) || strings.Contains(mainSrc, "protocol.NewAssetHandler(") {
		t.Fatal("generated main must not shadow the desktop runtime's dynamic asset scope")
	}
	if strings.Contains(mainSrc, "core.DefaultMenu(") {
		t.Errorf("generated main.go replaces the native Tauri menu and its reserved submenu IDs")
	}
	for _, want := range []string{
		"gourirt.WithDirectIPCHandler(router.DirectIPCHandler())",
		`proto !== "tauri:"`, // else the smoke test waits for a page with the address of Tauri
		"plugin.WithWindowController(windowController)",
		`gourirt.WithProtocolHandler("gouri",`,
	} {
		if !strings.Contains(mainSrc, want) {
			t.Fatalf("generated main.go missing %q", want)
		}
	}

	placeholderPath := filepath.Join(outDir, "dist", "index.html")
	if _, err := os.Stat(placeholderPath); err != nil {
		t.Fatalf("expected placeholder %s: %v", placeholderPath, err)
	}

	// Verify CGO_ENABLED=0 go vet, go test, and go build succeed immediately.
	for _, args := range [][]string{{"vet", "./..."}, {"test", "-v", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = outDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CGO_ENABLED=0 go %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
		}
	}

	binPath := filepath.Join(t.TempDir(), "migrated-app")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	buildCmd.Dir = outDir
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("CGO_ENABLED=0 go build failed: %v\n%s", err, string(out))
	}

	if !guitest.Enabled() {
		t.Log("skipping the generated app --smoke-test run (build verified): " + guitest.SkipReason("it"))
	} else if isWindowsSession0() {
		t.Log("skipping interactive WebView2 --smoke-test on Windows Session 0 (build verified)")
	} else {
		smokeCmd := exec.Command(binPath, "--smoke-test")
		smokeOut, err := smokeCmd.CombinedOutput()
		if err != nil {
			t.Fatalf("generated app --smoke-test failed: %v\n%s", err, string(smokeOut))
		}
		if !strings.Contains(string(smokeOut), `"smoke.pass"`) || !strings.Contains(string(smokeOut), `"complete"`) {
			t.Fatalf("expected smoke.pass with readyState complete, got:\n%s", string(smokeOut))
		}
	}

	// Re-running migration must preserve custom main.go and real dist/index.html.
	customMain := []byte("package main\n// custom-main-marker\nfunc main() {}\n")
	if err := os.WriteFile(wantMainPath, customMain, 0o644); err != nil {
		t.Fatal(err)
	}
	customHTML := []byte("<!doctype html><html><body>real-dist-marker</body></html>")
	if err := os.WriteFile(placeholderPath, customHTML, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Run(Options{
		SourcePath:       fixtureRoot,
		OutputDir:        outDir,
		PackageName:      "main",
		GouriRepoReplace: repoRoot,
	}); err != nil {
		t.Fatalf("second migrate.Run failed: %v", err)
	}
	gotMain, _ := os.ReadFile(wantMainPath)
	if string(gotMain) != string(customMain) {
		t.Fatalf("existing main.go was overwritten")
	}
	gotHTML, _ := os.ReadFile(placeholderPath)
	if string(gotHTML) != string(customHTML) {
		t.Fatalf("existing dist/index.html was overwritten")
	}

	// Verify EmitMain=false suppresses main.go generation even when PackageName == "main".
	noMainOut := filepath.Join(t.TempDir(), "no-main")
	noMain := false
	repNoMain, err := Run(Options{
		SourcePath:       fixtureRoot,
		OutputDir:        noMainOut,
		PackageName:      "main",
		GouriRepoReplace: repoRoot,
		EmitMain:         &noMain,
	})
	if err != nil {
		t.Fatalf("migrate.Run with EmitMain=false failed: %v", err)
	}
	if repNoMain.MainGoPath != "" {
		t.Fatalf("expected empty MainGoPath when EmitMain=false, got %q", repNoMain.MainGoPath)
	}
	if _, err := os.Stat(filepath.Join(noMainOut, "main.go")); !os.IsNotExist(err) {
		t.Fatalf("expected main.go not to exist when EmitMain=false")
	}
}

func TestTranslateConfigPreservesBundleIcons(t *testing.T) {
	tauriConf := []byte(`{
  "productName": "IconMigrateApp",
  "version": "1.2.3",
  "identifier": "com.example.iconmigrate",
  "bundle": {
    "icon": [
      "icons/32x32.png",
      "icons\\icon.icns",
      "./icons/icon.png",
      "icons/icon.icns"
    ]
  },
  "app": {
    "windows": [
      { "label": "main", "title": "IconMigrate", "width": 800, "height": 600 }
    ]
  }
}`)

	cfg, confBytes, _, err := TranslateConfigBytesWithJSON(tauriConf, "fallback")
	if err != nil {
		t.Fatalf("TranslateConfigBytesWithJSON failed: %v", err)
	}
	wantIcons := []string{"icons/32x32.png", "icons/icon.icns", "icons/icon.png"}
	if len(cfg.Bundle.Icon) != len(wantIcons) {
		t.Fatalf("cfg.Bundle.Icon = %v, want %v", cfg.Bundle.Icon, wantIcons)
	}
	for i, want := range wantIcons {
		if cfg.Bundle.Icon[i] != want {
			t.Fatalf("cfg.Bundle.Icon[%d] = %q, want %q", i, cfg.Bundle.Icon[i], want)
		}
	}

	reparsed, err := core.ParseConfig(confBytes)
	if err != nil {
		t.Fatalf("core.ParseConfig(confBytes) failed: %v", err)
	}
	if len(reparsed.Bundle.Icon) != len(wantIcons) {
		t.Fatalf("round-tripped Bundle.Icon = %v, want %v", reparsed.Bundle.Icon, wantIcons)
	}
}

func TestTranslateConfigMultiWindowPreservesAllFields(t *testing.T) {
	tauriConf := []byte(`{
  "productName": "MultiWinApp",
  "version": "1.0.0",
  "identifier": "com.example.multiwin",
  "app": {
    "windows": [
      {
        "label": "main",
        "url": "index.html",
        "title": "Main Workspace",
        "width": 1440,
        "height": 900,
        "minWidth": 960,
        "minHeight": 640,
        "resizable": true,
        "visible": false,
        "transparent": false,
        "titleBarStyle": "Overlay",
        "hiddenTitle": true
      },
      {
        "label": "project-manager",
        "url": "index.html?window=project-manager",
        "title": "Project Manager",
        "width": 860,
        "height": 580,
        "minWidth": 640,
        "minHeight": 420,
        "resizable": false,
        "visible": true,
        "transparent": true,
        "titleBarStyle": "Visible",
        "hiddenTitle": false
      }
    ]
  }
}`)

	cfg, confBytes, _, err := TranslateConfigBytesWithJSON(tauriConf, "fallback")
	if err != nil {
		t.Fatalf("TranslateConfigBytesWithJSON failed: %v", err)
	}
	if len(cfg.App.Windows) != 2 {
		t.Fatalf("len(cfg.App.Windows) = %d, want 2", len(cfg.App.Windows))
	}

	// Verify raw JSON preserves explicit booleans and all 12 window fields for both entries.
	var decoded struct {
		App struct {
			Windows []map[string]any `json:"windows"`
		} `json:"app"`
	}
	if err := json.Unmarshal(confBytes, &decoded); err != nil {
		t.Fatalf("unmarshal emitted gouri.conf.json: %v", err)
	}
	if len(decoded.App.Windows) != 2 {
		t.Fatalf("emitted JSON window count = %d, want 2", len(decoded.App.Windows))
	}

	w0 := decoded.App.Windows[0]
	if w0["label"] != "main" ||
		w0["url"] != "index.html" ||
		w0["title"] != "Main Workspace" ||
		w0["width"] != float64(1440) ||
		w0["height"] != float64(900) ||
		w0["minWidth"] != float64(960) ||
		w0["minHeight"] != float64(640) ||
		w0["resizable"] != true ||
		w0["visible"] != false ||
		w0["transparent"] != false ||
		w0["titleBarStyle"] != "Overlay" ||
		w0["hiddenTitle"] != true {
		t.Fatalf("window[0] mismatch in emitted gouri.conf.json: %#v", w0)
	}

	w1 := decoded.App.Windows[1]
	if w1["label"] != "project-manager" ||
		w1["url"] != "index.html?window=project-manager" ||
		w1["title"] != "Project Manager" ||
		w1["width"] != float64(860) ||
		w1["height"] != float64(580) ||
		w1["minWidth"] != float64(640) ||
		w1["minHeight"] != float64(420) ||
		w1["resizable"] != false ||
		w1["visible"] != true ||
		w1["transparent"] != true ||
		w1["titleBarStyle"] != "Visible" ||
		w1["hiddenTitle"] != false {
		t.Fatalf("window[1] mismatch in emitted gouri.conf.json: %#v", w1)
	}

	// Verify round-trip through core.ParseConfig preserves both windows cleanly.
	reparsed, err := core.ParseConfig(confBytes)
	if err != nil {
		t.Fatalf("core.ParseConfig(confBytes) failed: %v", err)
	}
	if len(reparsed.App.Windows) != 2 {
		t.Fatalf("reparsed window count = %d, want 2", len(reparsed.App.Windows))
	}
	if reparsed.App.Windows[0].Visible == nil || *reparsed.App.Windows[0].Visible != false {
		t.Fatalf("reparsed window[0].Visible = %v, want *false", reparsed.App.Windows[0].Visible)
	}
	if reparsed.App.Windows[0].URL != "index.html" {
		t.Fatalf("reparsed window[0].URL = %q, want index.html", reparsed.App.Windows[0].URL)
	}
	if reparsed.App.Windows[1].Visible == nil || *reparsed.App.Windows[1].Visible != true {
		t.Fatalf("reparsed window[1].Visible = %v, want *true", reparsed.App.Windows[1].Visible)
	}
	if reparsed.App.Windows[1].URL != "index.html?window=project-manager" {
		t.Fatalf("reparsed window[1].URL = %q, want index.html?window=project-manager", reparsed.App.Windows[1].URL)
	}
}

func TestScanRustMenusAndMainGenGuidance(t *testing.T) {
	rustSrc := `
use tauri::menu::{Menu, MenuItemBuilder, PredefinedMenuItem, SubmenuBuilder};

pub fn setup_menu(app: &tauri::App) -> tauri::Result<()> {
    let new_project = MenuItemBuilder::with_id("file.new", "New Project")
        .accelerator("CmdOrCtrl+N")
        .build(app)?;
    let save_project = MenuItemBuilder::with_id("file.save", "Save")
        .accelerator("CmdOrCtrl+S")
        .build(app)?;

    let file_menu = SubmenuBuilder::new(app, "File")
        .items(&[&new_project, &save_project])
        .text("file.export", "Export...")
        .separator()
        .item(&PredefinedMenuItem::close_window(app, None)?)
        .build()?;

    let edit_menu = SubmenuBuilder::with_id(app, "edit_menu", "Edit")
        .undo()
        .redo()
        .separator()
        .item(&MenuItemBuilder::with_id("edit.find", "Find").accelerator("CmdOrCtrl+F").build(app)?)
        .build()?;

    let menu = Menu::with_items(app, &[&file_menu, &edit_menu])?;
    app.set_menu(menu)?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    fn helper_menu_not_included(app: &tauri::App) {
        let _ignored = SubmenuBuilder::new(app, "TestOnly")
            .item(&MenuItemBuilder::with_id("test.id", "Ignored").accelerator("CmdOrCtrl+T").build(app).unwrap())
            .build();
    }
}
`

	menus := ParseRustMenus("src/lib.rs", rustSrc)
	if len(menus) != 2 {
		t.Fatalf("len(menus) = %d, want 2: %+v", len(menus), menus)
	}

	if menus[0].Title != "File" || len(menus[0].Items) != 5 {
		t.Fatalf("menus[0] = %+v, want Title=File with 5 items", menus[0])
	}
	if menus[0].Items[0].ID != "file.new" || menus[0].Items[0].Label != "New Project" || menus[0].Items[0].Accelerator != "CmdOrCtrl+N" {
		t.Errorf("menus[0].Items[0] = %+v", menus[0].Items[0])
	}
	if menus[0].Items[1].ID != "file.save" || menus[0].Items[1].Label != "Save" || menus[0].Items[1].Accelerator != "CmdOrCtrl+S" {
		t.Errorf("menus[0].Items[1] = %+v", menus[0].Items[1])
	}
	if menus[0].Items[2].ID != "file.export" || menus[0].Items[2].Label != "Export..." {
		t.Errorf("menus[0].Items[2] = %+v", menus[0].Items[2])
	}
	if menus[0].Items[3].Kind != "separator" {
		t.Errorf("menus[0].Items[3] = %+v, want separator", menus[0].Items[3])
	}
	if menus[0].Items[4].Kind != "predefined" || menus[0].Items[4].Predefined != "close_window" {
		t.Errorf("menus[0].Items[4] = %+v, want predefined close_window", menus[0].Items[4])
	}

	if menus[1].ID != "edit_menu" || menus[1].Title != "Edit" || len(menus[1].Items) != 4 {
		t.Fatalf("menus[1] = %+v, want ID=edit_menu Title=Edit with 4 items", menus[1])
	}
	if menus[1].Items[0].Kind != "predefined" || menus[1].Items[0].Predefined != "undo" {
		t.Errorf("menus[1].Items[0] = %+v, want predefined undo", menus[1].Items[0])
	}
	if menus[1].Items[3].ID != "edit.find" || menus[1].Items[3].Label != "Find" || menus[1].Items[3].Accelerator != "CmdOrCtrl+F" {
		t.Errorf("menus[1].Items[3] = %+v", menus[1].Items[3])
	}

	// End-to-end migrate.Run with PackageName="main" emits menu guidance in main.go and compiles cleanly.
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	projRoot := t.TempDir()
	srcTauri := filepath.Join(projRoot, "src-tauri")
	if err := os.MkdirAll(filepath.Join(srcTauri, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	tauriConf := `{
  "productName": "MenuMultiWinApp",
  "version": "1.0.0",
  "identifier": "com.example.menumultiwin",
  "app": {
    "windows": [
      { "label": "main", "url": "index.html", "visible": false },
      { "label": "project-manager", "url": "index.html?window=project-manager", "visible": true }
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(srcTauri, "tauri.conf.json"), []byte(tauriConf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcTauri, "src", "lib.rs"), []byte(rustSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(projRoot, "gouri-backend")
	report, err := Run(Options{
		SourcePath:       projRoot,
		OutputDir:        outDir,
		PackageName:      "main",
		GouriRepoReplace: repoRoot,
	})
	if err != nil {
		t.Fatalf("migrate.Run failed: %v", err)
	}
	if len(report.Menus) != 2 {
		t.Fatalf("len(report.Menus) = %d, want 2", len(report.Menus))
	}

	mainBytes, err := os.ReadFile(report.MainGoPath)
	if err != nil {
		t.Fatalf("read generated main.go: %v", err)
	}
	mainSrc := string(mainBytes)
	if strings.Contains(mainSrc, "core.DefaultMenu(") {
		t.Error("menu suggestions must leave the built-in menu alone")
	}
	for _, want := range []string{
		`gourirt.WithAppMenu(gourirt.AppMenu{`,
		`gourirt.SetAppMenu(app, gourirt.AppMenu{...})`,
		`{Label: "File", Submenu: []core.MenuItem{`,
		`{ID: "file.new", Label: "New Project", Accelerator: "CmdOrCtrl+N"},`,
		`{ID: "file.save", Label: "Save", Accelerator: "CmdOrCtrl+S"},`,
		`{ID: "edit_menu", Label: "Edit", Submenu: []core.MenuItem{`,
		`{ID: "edit.find", Label: "Find", Accelerator: "CmdOrCtrl+F"},`,
		`plugin.WithWindowController(windowController)`,
	} {
		if !strings.Contains(mainSrc, want) {
			t.Errorf("generated main.go missing %q\n%s", want, mainSrc)
		}
	}

	formatted, err := format.Source(mainBytes)
	if err != nil {
		t.Fatalf("generated main.go invalid Go: %v", err)
	}
	if string(formatted) != mainSrc {
		t.Fatalf("generated main.go is not gofmt-formatted")
	}

	for _, args := range [][]string{{"vet", "./..."}, {"test", "./..."}, {"build", "-o", filepath.Join(t.TempDir(), "app"), "."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = outDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CGO_ENABLED=0 go %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
		}
	}
}

func TestCodegenVecNeverEmitsOmitEmpty(t *testing.T) {
	rust := `
use serde::{Deserialize, Serialize};

#[derive(Debug, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ListPayload {
    pub items: Vec<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub maybe_items: Option<Vec<String>>,
}

#[tauri::command]
pub fn submit_items(items: Vec<String>, maybe_items: Option<Vec<String>>) -> ListPayload {
    ListPayload { items, maybe_items }
}
`
	structs, cmds := ParseRustSource("src/list.rs", rust)
	if len(structs) != 1 {
		t.Fatalf("len(structs) = %d, want 1", len(structs))
	}
	if len(cmds) != 1 {
		t.Fatalf("len(cmds) = %d, want 1", len(cmds))
	}

	generatedBytes, err := GenerateBackendGo("vecguard", structs, cmds)
	if err != nil {
		t.Fatalf("GenerateBackendGo failed: %v", err)
	}
	src := string(generatedBytes)

	if !strings.Contains(src, "Items") || !strings.Contains(src, "`json:\"items\"`") {
		t.Fatalf("expected non-optional Vec<String> struct field to emit `json:\"items\"` without omitempty:\n%s", src)
	}
	if strings.Contains(src, "`json:\"items,omitempty\"`") {
		t.Fatalf("non-optional Vec<String> MUST NOT emit omitempty:\n%s", src)
	}
	if !strings.Contains(src, "`json:\"maybeItems,omitempty\"`") {
		t.Fatalf("expected Option<Vec<String>> field/param to emit `json:\"maybeItems,omitempty\"`:\n%s", src)
	}

	// Defense-in-depth: even if a caller sets Optional: true on a non-pointer []T field,
	// codegen must refuse to emit ,omitempty on non-Option slices.
	forcedStructs := []RustStruct{
		{
			Name:       "ForcedSliceStruct",
			SourceFile: "src/forced.rs",
			Line:       1,
			Fields: []RustField{
				{
					RustName: "items",
					GoName:   "Items",
					RustType: "Vec<String>",
					GoType:   "[]string",
					JSONName: "items",
					Optional: true,
				},
				{
					RustName:          "maybe_items",
					GoName:            "MaybeItems",
					RustType:          "Option<Vec<String>>",
					GoType:            "*[]string",
					JSONName:          "maybe_items",
					Optional:          true,
					SkipSerializingIf: "Option::is_none",
				},
			},
		},
	}
	forcedBytes, err := GenerateBackendGo("vecguard", forcedStructs, nil)
	if err != nil {
		t.Fatalf("GenerateBackendGo(forced) failed: %v", err)
	}
	forcedSrc := string(forcedBytes)
	if !strings.Contains(forcedSrc, "`json:\"items\"`") || strings.Contains(forcedSrc, "`json:\"items,omitempty\"`") {
		t.Fatalf("expected non-pointer slice field to strip omitempty:\n%s", forcedSrc)
	}
	if !strings.Contains(forcedSrc, "`json:\"maybe_items,omitempty\"`") {
		t.Fatalf("expected *[]string Option<Vec<String>> field to retain omitempty:\n%s", forcedSrc)
	}
}

func parseCSPDirectivesForTest(csp string) map[string][]string {
	out := make(map[string][]string)
	for _, part := range strings.Split(csp, ";") {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) == 0 {
			continue
		}
		out[strings.ToLower(fields[0])] = fields[1:]
	}
	return out
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func TestTranslateConfigImgSrcPreservationAndLocalSchemes(t *testing.T) {
	compatTokens := []string{
		"gouri:", "asset:", "http://asset.localhost", "https://asset.localhost",
		"http://127.0.0.1:*", "blob:", "data:",
	}

	t.Run("preserves all existing origins without duplicates and merges compat tokens", func(t *testing.T) {
		rawCSP := json.RawMessage(`"default-src 'self' ipc:; img-src 'self' asset: https://asset.localhost http://asset.localhost tauri: ipc: data: blob: data: blob: https://cdn.example.com http://localhost:8080 https:"`)
		csp, warnings := normalizeCSP(rawCSP, false)
		if len(warnings) != 0 {
			t.Errorf("unexpected warnings: %v", warnings)
		}

		dirs := parseCSPDirectivesForTest(csp)
		for _, preserved := range []string{"'self'", "asset:", "https://asset.localhost", "http://asset.localhost", "tauri:", "ipc:", "https://cdn.example.com", "http://localhost:8080", "https:"} {
			if !containsString(dirs["img-src"], preserved) {
				t.Fatalf("img-src lost existing origin %q: %q", preserved, csp)
			}
		}
		for _, dirName := range []string{"img-src", "media-src", "connect-src"} {
			for _, tok := range compatTokens {
				if !containsString(dirs[dirName], tok) {
					t.Fatalf("%s missing compat token %q in %q", dirName, tok, csp)
				}
			}
		}
		// Verify no duplicate data: or blob: tokens in img-src.
		dataCount, blobCount := 0, 0
		for _, tok := range dirs["img-src"] {
			if tok == "data:" {
				dataCount++
			}
			if tok == "blob:" {
				blobCount++
			}
		}
		if dataCount != 1 || blobCount != 1 {
			t.Fatalf("expected deduplicated data:/blob: in img-src, got %v", dirs["img-src"])
		}
	})

	t.Run("default-src restriction materializes img-src, media-src, and connect-src compat tokens", func(t *testing.T) {
		rawCSP := json.RawMessage(`"default-src 'self' https://api.example.com; img-src 'self' data: blob: https://cdn.example.com"`)
		csp, _ := normalizeCSP(rawCSP, false)

		dirs := parseCSPDirectivesForTest(csp)
		for _, dirName := range []string{"img-src", "media-src", "connect-src"} {
			for _, tok := range compatTokens {
				if !containsString(dirs[dirName], tok) {
					t.Fatalf("%s missing compat token %q in %q", dirName, tok, csp)
				}
			}
		}
		if !containsString(dirs["media-src"], "https://api.example.com") || !containsString(dirs["connect-src"], "https://api.example.com") {
			t.Fatalf("expected media-src and connect-src to preserve default-src origins: %q", csp)
		}
		if !containsString(dirs["img-src"], "https://cdn.example.com") {
			t.Fatalf("expected img-src to preserve existing origin: %q", csp)
		}
	})

	t.Run("handles object-shaped CSP with img-src array and unrestricted media/connect when default-src absent", func(t *testing.T) {
		rawCSP := json.RawMessage(`{
        "script-src": ["'self'"],
        "img-src": ["'self'", "asset:", "https://asset.localhost", "data:", "blob:", "https://cdn.example.com", "https:"]
      }`)
		csp, _ := normalizeCSP(rawCSP, false)

		dirs := parseCSPDirectivesForTest(csp)
		for _, tok := range compatTokens {
			if !containsString(dirs["img-src"], tok) {
				t.Fatalf("img-src missing compat token %q in %q", tok, csp)
			}
		}
		if _, restricted := dirs["media-src"]; restricted {
			t.Fatalf("did not expect media-src to be added when default-src is absent: %q", csp)
		}
		if _, restricted := dirs["connect-src"]; restricted {
			t.Fatalf("did not expect connect-src to be added when default-src is absent: %q", csp)
		}
	})

	t.Run("preserves explicit 'none' directives without overriding", func(t *testing.T) {
		rawCSP := json.RawMessage(`"default-src 'self'; img-src 'none'; media-src 'self' https://media.example.com"`)
		csp, _ := normalizeCSP(rawCSP, false)

		dirs := parseCSPDirectivesForTest(csp)
		if len(dirs["img-src"]) != 1 || dirs["img-src"][0] != "'none'" {
			t.Fatalf("expected img-src 'none' preserved, got %v (%q)", dirs["img-src"], csp)
		}
		for _, dirName := range []string{"media-src", "connect-src"} {
			for _, tok := range compatTokens {
				if !containsString(dirs[dirName], tok) {
					t.Fatalf("%s missing compat token %q in %q", dirName, tok, csp)
				}
			}
		}
		if !containsString(dirs["media-src"], "https://media.example.com") {
			t.Fatalf("expected media-src to preserve https://media.example.com: %q", csp)
		}
	})
}

func TestGenerateMainGoEarlySmokeWatchdog(t *testing.T) {
	mainBytes, err := GenerateMainGo()
	if err != nil {
		t.Fatalf("GenerateMainGo failed: %v", err)
	}
	src := string(mainBytes)

	parseIdx := strings.Index(src, "smokeMode := hasSmokeTestArg(os.Args[1:])")
	watchdogIdx := strings.Index(src, "time.AfterFunc(timeout+5*time.Second,")
	routerIdx := strings.Index(src, "router := ipc.NewRouter()")
	newAppIdx := strings.Index(src, "gourirt.NewApp(opts...)")
	runIdx := strings.Index(src, "app.Run()")

	if parseIdx < 0 {
		t.Fatal("generated main.go missing smokeMode flag parsing")
	}
	if watchdogIdx < 0 {
		t.Fatalf("generated main.go missing early smoke-test failsafe time.AfterFunc(timeout+5*time.Second, ...)")
	}
	if routerIdx < 0 || newAppIdx < 0 || runIdx < 0 {
		t.Fatal("generated main.go missing expected router/app initialization calls")
	}
	if !(parseIdx < watchdogIdx && watchdogIdx < routerIdx && routerIdx < newAppIdx && newAppIdx < runIdx) {
		t.Fatalf("expected early smoke watchdog between flag parsing and bridge/app init (parse=%d, watchdog=%d, router=%d, newApp=%d, run=%d)",
			parseIdx, watchdogIdx, routerIdx, newAppIdx, runIdx)
	}
	if !strings.Contains(src, "gourirt.WithSmokeTest(timeout)") {
		t.Fatal("generated main.go missing gourirt.WithSmokeTest(timeout)")
	}
	if !strings.Contains(src, ".Stop()") {
		t.Fatal("generated main.go missing watchdog Stop() cleanup")
	}
}

func TestGenerateMainGoSmokeProbeOriginGuard(t *testing.T) {
	mainBytes, err := GenerateMainGo()
	if err != nil {
		t.Fatalf("GenerateMainGo failed: %v", err)
	}
	src := string(mainBytes)

	const marker = "const smokeProbeScript = `"
	start := strings.Index(src, marker)
	if start < 0 {
		t.Fatal("generated main.go missing smokeProbeScript constant")
	}
	rest := src[start+len(marker):]
	end := strings.Index(rest, "`")
	if end < 0 {
		t.Fatal("unterminated smokeProbeScript literal")
	}
	probeJS := rest[:end]

	for _, want := range []string{`"gouri:"`, `"http:"`, `"https:"`} {
		if !strings.Contains(probeJS, want) {
			t.Fatalf("smokeProbeScript missing allowed origin protocol %s", want)
		}
	}

	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found in PATH; skipping JS runtime check for smokeProbeScript")
	}

	runner := `
import assert from "node:assert/strict";
import vm from "node:vm";

async function runWithProtocol(proto) {
  const calls = [];
  const win = {
    location: { protocol: proto },
    __GOURI__: {
      invoke(cmd, args) {
        calls.push({ cmd, args });
        if (cmd === "__gouri_smoke_version") return Promise.resolve("1.2.3");
        return Promise.resolve({ recorded: true });
      },
    },
    addEventListener() {},
  };
  const doc = { readyState: "complete", title: "App" };
  vm.runInNewContext(process.env.PROBE_JS, {
    window: win,
    document: doc,
    Promise,
  });
  await new Promise((r) => setTimeout(r, 10));
  return { win, calls };
}

const blank = await runWithProtocol("about:");
assert.equal(blank.win.__GOURI_SMOKE_PROBE_INSTALLED__, undefined);
assert.equal(blank.calls.length, 0);

for (const proto of ["gouri:", "http:", "https:"]) {
  const ok = await runWithProtocol(proto);
  assert.equal(ok.win.__GOURI_SMOKE_PROBE_INSTALLED__, true);
  assert.equal(ok.calls.length, 2, "expected 2 IPC calls for " + proto);
  assert.equal(ok.calls[0].cmd, "__gouri_smoke_version");
  assert.equal(ok.calls[1].cmd, "__gouri_smoke_done");
  assert.equal(ok.calls[1].args.ok, true);
}
`
	cmd := exec.Command(nodeBin, "--input-type=module", "-e", runner)
	cmd.Env = append(cmd.Environ(), "PROBE_JS="+probeJS)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("smokeProbeScript origin guard test failed: %v\n%s", err, string(out))
	}
}

func TestMigrateRunBareDefaults(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	fixtureSrc := filepath.Join(repoRoot, "examples", "tauri-legacy-fixture")

	projectRoot := filepath.Join(t.TempDir(), "bare-tauri-app")
	srcTauriDst := filepath.Join(projectRoot, "src-tauri")
	if err := filepath.WalkDir(fixtureSrc, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(fixtureSrc, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(projectRoot, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	}); err != nil {
		t.Fatalf("copy fixture to temp dir: %v", err)
	}
	if _, err := os.Stat(srcTauriDst); err != nil {
		t.Fatalf("expected src-tauri in staged fixture: %v", err)
	}

	report, err := Run(Options{
		SourcePath:       projectRoot,
		GouriRepoReplace: repoRoot,
	})
	if err != nil {
		t.Fatalf("Run with bare defaults failed: %v", err)
	}

	wantOutDir := filepath.Join(projectRoot, "gouri-backend")
	if report.OutputDir != wantOutDir {
		t.Fatalf("report.OutputDir = %q, want %q", report.OutputDir, wantOutDir)
	}
	if report.PackageName != "main" {
		t.Fatalf("report.PackageName = %q, want %q", report.PackageName, "main")
	}
	if report.MainGoPath != filepath.Join(wantOutDir, "main.go") {
		t.Fatalf("report.MainGoPath = %q, want %q", report.MainGoPath, filepath.Join(wantOutDir, "main.go"))
	}
	if report.CompatDir != filepath.Join(projectRoot, ".gouri", "tauri-compat") {
		t.Fatalf("report.CompatDir = %q, want %q", report.CompatDir, filepath.Join(projectRoot, ".gouri", "tauri-compat"))
	}

	for _, rel := range []string{"main.go", "go.mod", "gouri.conf.json", "backend_migrated.go", "backend_migrated_test.go", filepath.Join("dist", "index.html")} {
		if _, err := os.Stat(filepath.Join(wantOutDir, rel)); err != nil {
			t.Fatalf("expected generated file %s: %v", rel, err)
		}
	}

	for _, args := range [][]string{{"vet", "./..."}, {"test", "-v", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = wantOutDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CGO_ENABLED=0 go %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
		}
	}

	// Explicit non-main PackageName with nil EmitMain must generate a library package without main.go.
	libOutDir := filepath.Join(projectRoot, "custom-lib")
	libReport, err := Run(Options{
		SourcePath:       projectRoot,
		OutputDir:        libOutDir,
		PackageName:      "customlib",
		GouriRepoReplace: repoRoot,
	})
	if err != nil {
		t.Fatalf("Run with custom PackageName failed: %v", err)
	}
	if libReport.PackageName != "customlib" {
		t.Fatalf("libReport.PackageName = %q, want customlib", libReport.PackageName)
	}
	if libReport.MainGoPath != "" {
		t.Fatalf("expected empty MainGoPath for customlib package, got %q", libReport.MainGoPath)
	}
	if _, err := os.Stat(filepath.Join(libOutDir, "main.go")); !os.IsNotExist(err) {
		t.Fatalf("expected no main.go for customlib package")
	}
}

func TestTranslateConfigPreservesDragDropEnabled(t *testing.T) {
	tauriConf := []byte(`{
  "productName": "DropApp",
  "version": "1.0.0",
  "identifier": "com.example.drop",
  "app": {
    "windows": [
      { "label": "main", "url": "index.html", "dragDropEnabled": false },
      { "label": "other", "url": "index.html" }
    ]
  }
}`)
	cfg, confBytes, warnings, err := TranslateConfigBytesWithJSON(tauriConf, "fallback")
	if err != nil {
		t.Fatalf("TranslateConfigBytesWithJSON: %v", err)
	}
	// It is translated, so it must not also be reported as dropped.
	for _, w := range warnings {
		if strings.Contains(w, "dragDropEnabled") {
			t.Errorf("translated key reported as untranslated: %s", w)
		}
	}
	if cfg.App.Windows[0].IsDragDropEnabled() || !cfg.App.Windows[1].IsDragDropEnabled() {
		t.Fatalf("dragDropEnabled = (%v, %v), want (false, true)", cfg.App.Windows[0].IsDragDropEnabled(), cfg.App.Windows[1].IsDragDropEnabled())
	}
	var decoded struct {
		App struct {
			Windows []map[string]any `json:"windows"`
		} `json:"app"`
	}
	if err := json.Unmarshal(confBytes, &decoded); err != nil {
		t.Fatal(err)
	}
	if v, ok := decoded.App.Windows[0]["dragDropEnabled"]; !ok || v != false {
		t.Fatalf("gouri.conf.json main window dragDropEnabled = %v (present %v), want false", v, ok)
	}
	if _, ok := decoded.App.Windows[1]["dragDropEnabled"]; ok {
		t.Fatal("unset dragDropEnabled must stay unset in gouri.conf.json")
	}
}
