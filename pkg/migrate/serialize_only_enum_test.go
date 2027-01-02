package migrate

import (
	"encoding/json"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

// To regenerate pkg/migrate/testdata/serialize_only_enums.json:
// Create a temporary Cargo binary crate depending on serde = { version = "1", features = ["derive"] }
// and serde_json = "1", define the enums/structs from TestSerializeOnlyEnumsMatchSerdeJSON,
// print serde_json::to_string(&val) for each case along with Cargo.lock versions of serde and
// serde_json, write the output JSON to pkg/migrate/testdata/serialize_only_enums.json, and remove
// the temporary Cargo project.

type serdeFixtureData struct {
	SerdeVersion            string            `json:"serdeVersion"`
	SerdeJsonVersion        string            `json:"serdeJsonVersion"`
	BadInternalNewtypeError string            `json:"badInternalNewtypeError"`
	Cases                   map[string]string `json:"cases"`
}

func TestSerializeOnlyEnumsMatchSerdeJSON(t *testing.T) {
	fixtureRaw, err := os.ReadFile(filepath.Join("testdata", "serialize_only_enums.json"))
	if err != nil {
		t.Fatalf("read testdata/serialize_only_enums.json: %v", err)
	}
	var fixture serdeFixtureData
	if err := json.Unmarshal(fixtureRaw, &fixture); err != nil {
		t.Fatalf("decode testdata/serialize_only_enums.json: %v", err)
	}
	if len(fixture.Cases) != 29 {
		t.Fatalf("fixture has %d cases, want 29", len(fixture.Cases))
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	srcTauri := filepath.Join(proj, "src-tauri")
	for _, dir := range []string{filepath.Join(srcTauri, "src"), filepath.Join(proj, "dist")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proj, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("dist/index.html", "<!doctype html><html><body>ok</body></html>")
	write("src-tauri/Cargo.toml", `[package]
name = "ser-only-enums"
version = "0.1.0"
edition = "2021"
[dependencies]
tauri = "2"
serde = { version = "1", features = ["derive"] }
serde_json = "1"
`)
	write("src-tauri/tauri.conf.json", `{"productName":"ser-only-enums","version":"0.1.0","identifier":"org.example.seronly","build":{"frontendDist":"../dist"},"app":{"windows":[{"label":"main"}]}}`)
	write("src-tauri/src/lib.rs", `use serde::Serialize;
use tauri::ipc::Channel;

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct InnerRecord {
    pub item_id: u32,
    pub display_name: String,
}

#[derive(Clone, Serialize)]
#[serde(tag = "sub", content = "val", rename_all = "camelCase")]
pub enum NestedAdj {
    Alpha,
    Beta(u32),
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase", rename_all_fields = "camelCase", tag = "event", content = "data")]
pub enum AdjDownloadEvent {
    Started {
        url: String,
        download_id: usize,
        content_length: usize,
    },
    Progress {
        chunk_length: usize,
    },
    Finished,
}

#[derive(Clone, Serialize)]
#[serde(tag = "t", content = "c", rename_all = "snake_case")]
pub enum AdjAllShapes {
    UnitItem,
    NewtypeStr(String),
    NewtypeOpt(Option<String>),
    TupleTwo(u32, bool),
    #[serde(rename = "custom_name", rename_all = "kebab-case")]
    StructRename {
        first_key: String,
        second_key: u32,
    },
}

#[derive(Clone, Serialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum IntTagged {
    UnitCase,
    StructCase {
        first_name: String,
        count: u32,
        #[serde(skip)]
        secret: String,
        #[serde(skip_serializing_if = "Option::is_none")]
        note: Option<String>,
    },
    NewtypeStruct(InnerRecord),
    NewtypeNested(NestedAdj),
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub enum ExtTagged {
    Empty,
    Text(String),
    Pair(i32, bool),
    Fields {
        item_id: u32,
        #[serde(skip_serializing_if = "Vec::is_empty")]
        tags: Vec<String>,
        #[serde(skip_serializing_if = "String::is_empty")]
        extra: String,
    },
    Wrapped(InnerRecord),
    Sub(NestedAdj),
}

#[derive(Clone, Serialize)]
#[serde(untagged)]
pub enum UntaggedMix {
    Nothing,
    Num(u32),
    Words(String, bool),
    Obj { item_name: String },
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "kebab-case")]
pub enum UnitOnly {
    FirstStep,
    #[serde(rename = "done")]
    Completed,
}

#[derive(Clone, Serialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum BorrowedEvent<'a> {
    Message { text: &'a str, sender: &'a str },
    Ping,
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct StreamWrapper {
    pub ev: AdjDownloadEvent,
}

#[tauri::command]
pub fn stream_downloads(on_event: Channel<AdjDownloadEvent>) -> StreamWrapper {
    let _ = on_event.send(AdjDownloadEvent::Finished);
    StreamWrapper { ev: AdjDownloadEvent::Finished }
}

pub fn run() {
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![stream_downloads])
        .run(tauri::generate_context!())
        .expect("error");
}
`)

	outDir := filepath.Join(proj, "gouri-backend")
	if _, err := Run(Options{
		SourcePath:       proj,
		OutputDir:        outDir,
		PackageName:      "main",
		GouriRepoReplace: repoRoot,
	}); err != nil {
		t.Fatalf("migrate.Run failed: %v", err)
	}

	backendBytes, err := os.ReadFile(filepath.Join(outDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	backend := string(backendBytes)

	// Verify all 8 Serialize-only enums are typed using the existing sealed-interface style
	// (no `= any`, no UnmarshalTauriValue / decodeTagged decoders).
	for _, name := range []string{"AdjDownloadEvent", "AdjAllShapes", "IntTagged", "NestedAdj", "ExtTagged", "UntaggedMix", "BorrowedEvent"} {
		if strings.Contains(backend, "type "+name+" = any") {
			t.Errorf("enum %s fell back to any:\n%s", name, backend)
		}
		reShape := regexp.MustCompile(`type ` + name + ` struct\s*\{\s*Variant interface\s*\{\s*is` + name + `\(\)\s*\}\s*\}`)
		if !reShape.MatchString(backend) {
			t.Errorf("enum %s missing sealed-interface struct matching Deserialize style", name)
		}
		if strings.Contains(backend, "func (dst *"+name+") UnmarshalTauriValue") || strings.Contains(backend, "func (dst *"+name+") decodeTagged") {
			t.Errorf("Serialize-only enum %s must not emit decode methods", name)
		}
	}
	if strings.Contains(backend, "type UnitOnly = any") || !strings.Contains(backend, "type UnitOnly string") {
		t.Errorf("UnitOnly should be emitted as type UnitOnly string:\n%s", backend)
	}
	if strings.Contains(backend, "func (dst *UnitOnly) UnmarshalTauriValue") {
		t.Errorf("Serialize-only unit enum UnitOnly must not emit UnmarshalTauriValue")
	}
	// Point 3: payload structs (both named-field and positional/newtype/tuple wrappers)
	// used only by Serialize-only enums must not emit decoders.
	for _, payloadType := range []string{
		"AdjDownloadEventStarted", "AdjDownloadEventProgress", "IntTaggedStructCase",
		"ExtTaggedFields", "UntaggedMixObj",
		"AdjAllShapesNewtypeStr", "AdjAllShapesNewtypeOpt", "AdjAllShapesTupleTwo",
		"IntTaggedNewtypeStruct", "IntTaggedNewtypeNested",
		"ExtTaggedText", "ExtTaggedPair", "ExtTaggedWrapped", "ExtTaggedSub",
		"UntaggedMixNum", "UntaggedMixWords", "NestedAdjBeta",
	} {
		if strings.Contains(backend, "func (dst *"+payloadType+") UnmarshalJSON") || strings.Contains(backend, "func (dst *"+payloadType+") UnmarshalTauriValue") {
			t.Errorf("Serialize-only payload struct %s must not emit UnmarshalJSON/UnmarshalTauriValue", payloadType)
		}
	}

	// Verify Channel<AdjDownloadEvent> prints an example send line and compiles verbatim.
	streamBody := extractFuncBody(t, backend, "StreamDownloads")
	reExSend := regexp.MustCompile(`(?m)^\t// Example send: (err := ch\.Send\([^\n]+\))$`)
	sm := reExSend.FindStringSubmatch(streamBody)
	if sm == nil {
		t.Fatalf("StreamDownloads stub missing Example send hint:\n%s", streamBody)
	}
	rewritten := strings.Replace(
		backend,
		streamBody,
		strings.Replace(streamBody, "\t_ = ctx", "\t{\n\t\tch, err := b.openChannel(ctx, args.OnEvent)\n\t\tif err == nil {\n\t\t\t"+sm[1]+"\n\t\t\t_ = err\n\t\t}\n\t}\n\t_ = ctx", 1),
		1,
	)
	formatted, err := format.Source([]byte(rewritten))
	if err != nil {
		t.Fatalf("gofmt rewritten backend_migrated.go: %v\n%s", err, rewritten)
	}
	if err := os.WriteFile(filepath.Join(outDir, "backend_migrated.go"), formatted, 0o644); err != nil {
		t.Fatal(err)
	}

	// Write a test inside the generated module comparing exact bytes (key order included)
	// against all 29 serde_json cases.
	casesJSON, _ := json.Marshal(fixture.Cases)
	compareTest := `package main

import (
	"encoding/json"
	"testing"
)

func strPtr(s string) *string { return &s }

func TestGeneratedSerializeOnlyEnumsExactBytes(t *testing.T) {
	var want map[string]string
	if err := json.Unmarshal([]byte(` + "`" + string(casesJSON) + "`" + `), &want); err != nil {
		t.Fatal(err)
	}
	got := map[string]any{
		"AdjDownloadEvent::Started": AdjDownloadEvent{Variant: AdjDownloadEventStarted{
			Url: "https://example.test/file", DownloadID: 7, ContentLength: 1024,
		}},
		"AdjDownloadEvent::Progress": AdjDownloadEvent{Variant: AdjDownloadEventProgress{ChunkLength: 256}},
		"AdjDownloadEvent::Finished": AdjDownloadEvent{Variant: AdjDownloadEventFinished{}},
		"AdjAllShapes::UnitItem":     AdjAllShapes{Variant: AdjAllShapesUnitItem{}},
		"AdjAllShapes::NewtypeStr":   AdjAllShapes{Variant: AdjAllShapesNewtypeStr{Value: "hello"}},
		"AdjAllShapes::NewtypeOptSome": AdjAllShapes{Variant: AdjAllShapesNewtypeOpt{Value: strPtr("hi")}},
		"AdjAllShapes::NewtypeOptNone": AdjAllShapes{Variant: AdjAllShapesNewtypeOpt{Value: nil}},
		"AdjAllShapes::TupleTwo":     AdjAllShapes{Variant: AdjAllShapesTupleTwo{Item0: 42, Item1: true}},
		"AdjAllShapes::StructRename": AdjAllShapes{Variant: AdjAllShapesStructRename{FirstKey: "a", SecondKey: 2}},
		"IntTagged::UnitCase":        IntTagged{Variant: IntTaggedUnitCase{}},
		"IntTagged::StructCaseSome":  IntTagged{Variant: IntTaggedStructCase{FirstName: "Ada", Count: 3, Secret: "hidden", Note: strPtr("ok")}},
		"IntTagged::StructCaseNone":  IntTagged{Variant: IntTaggedStructCase{FirstName: "Ada", Count: 3, Secret: "hidden", Note: nil}},
		"IntTagged::NewtypeStruct":   IntTagged{Variant: IntTaggedNewtypeStruct{Value: InnerRecord{ItemID: 9, DisplayName: "Item"}}},
		"IntTagged::NewtypeNested":   IntTagged{Variant: IntTaggedNewtypeNested{Value: NestedAdj{Variant: NestedAdjBeta{Value: 5}}}},
		"ExtTagged::Empty":           ExtTagged{Variant: ExtTaggedEmpty{}},
		"ExtTagged::Text":            ExtTagged{Variant: ExtTaggedText{Value: "yo"}},
		"ExtTagged::Pair":            ExtTagged{Variant: ExtTaggedPair{Item0: -4, Item1: false}},
		"ExtTagged::FieldsEmpty":     ExtTagged{Variant: ExtTaggedFields{ItemID: 1, Tags: nil, Extra: ""}},
		"ExtTagged::FieldsFull":      ExtTagged{Variant: ExtTaggedFields{ItemID: 1, Tags: []string{"a", "b"}, Extra: "x"}},
		"ExtTagged::Wrapped":         ExtTagged{Variant: ExtTaggedWrapped{Value: InnerRecord{ItemID: 10, DisplayName: "Box"}}},
		"ExtTagged::Sub":             ExtTagged{Variant: ExtTaggedSub{Value: NestedAdj{Variant: NestedAdjAlpha{}}}},
		"UntaggedMix::Nothing":       UntaggedMix{Variant: UntaggedMixNothing{}},
		"UntaggedMix::Num":           UntaggedMix{Variant: UntaggedMixNum{Value: 99}},
		"UntaggedMix::Words":         UntaggedMix{Variant: UntaggedMixWords{Item0: "hi", Item1: true}},
		"UntaggedMix::Obj":           UntaggedMix{Variant: UntaggedMixObj{ItemName: "desk"}},
		"UnitOnly::FirstStep":        UnitOnlyFirstStep,
		"UnitOnly::Completed":        UnitOnlyCompleted,
		"BorrowedEvent::Message":     BorrowedEvent{Variant: BorrowedEventMessage{Text: "hi", Sender: "app"}},
		"BorrowedEvent::Ping":        BorrowedEvent{Variant: BorrowedEventPing{}},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d cases, want %d", len(got), len(want))
	}
	for name, val := range got {
		raw, err := json.Marshal(val)
		if err != nil {
			t.Errorf("%s: marshal failed: %v", name, err)
			continue
		}
		if string(raw) != want[name] {
			t.Errorf("%s:\n  got:  %s\n  want: %s", name, string(raw), want[name])
		}
	}
}
`
	if err := os.WriteFile(filepath.Join(outDir, "serialize_only_compare_test.go"), []byte(compareTest), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"vet", "./..."}, {"test", "-v", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = outDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CGO_ENABLED=0 go %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
		}
	}
}

func TestSerializeOnlyEnumFallbacksStayAny(t *testing.T) {
	rust := `
use serde::{Serialize, Serializer};

#[derive(Serialize)]
pub struct UnitMarker;

#[derive(Serialize)]
pub struct PairWrap(pub u32, pub u32);

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub enum UnitOnly { A, B }

#[derive(Serialize)]
pub enum CustomSer { A(u32) }
impl Serialize for CustomSer {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> { s.serialize_str("x") }
}

#[derive(Serialize)]
pub enum CfgVar {
    A,
    #[cfg(target_os = "linux")]
    B,
}

#[derive(Serialize)]
pub enum FlattenVar {
    A { #[serde(flatten)] inner: UnitMarker },
}

#[derive(Serialize)]
pub enum WithVar {
    #[serde(serialize_with = "my_fn")]
    A(String),
}

#[derive(Serialize)]
pub enum WithField {
    A { #[serde(with = "my_mod")] x: String },
}

#[derive(Serialize)]
pub enum CustomSkipIf {
    A { #[serde(skip_serializing_if = "is_zero")] n: u32 },
}

#[derive(Serialize)]
#[serde(tag = "k")]
pub enum IntNewtypePrim {
    Text(String),
}

#[derive(Serialize)]
#[serde(tag = "k")]
pub enum IntNewtypeUnknown {
    Wrap(ExternalUnknown),
}

#[derive(Serialize)]
#[serde(tag = "k")]
pub enum IntNewtypeUnit {
    Wrap(UnitMarker),
}

#[derive(Serialize)]
#[serde(tag = "k")]
pub enum IntNewtypeTupleStruct {
    Wrap(PairWrap),
}

#[derive(Serialize)]
#[serde(tag = "k")]
pub enum IntTuple {
    Pair(u32, u32),
}

#[derive(Serialize)]
#[serde(tag = "k")]
pub enum IntNewtypeUnitEnum {
    Kind(UnitOnly),
}
`
	res := ParseRustSourceWithOptions("src/lib.rs", rust, false)
	backendBytes, warnings, err := generateBackendGoWithFallback("main", res.Structs, res.Enums, res.TypeAliases, res.Commands, false, true)
	if err != nil {
		t.Fatalf("generateBackendGoWithFallback: %v", err)
	}
	backend := string(backendBytes)
	mustStayAny := []string{
		"CustomSer", "CfgVar", "FlattenVar", "WithVar", "WithField", "CustomSkipIf",
		"IntNewtypePrim", "IntNewtypeUnknown", "IntNewtypeUnit", "IntNewtypeTupleStruct",
		"IntTuple", "IntNewtypeUnitEnum",
	}
	for _, name := range mustStayAny {
		if !strings.Contains(backend, "type "+name+" = any") {
			t.Errorf("unsupported enum %s must stay type %s = any:\n%s", name, name, backend)
		}
	}
	allWarnings := strings.Join(warnings, "\n")
	if !strings.Contains(allWarnings, "enum type(s) fell back to any and need review") {
		t.Errorf("expected fallback enum warning, got:\n%s", allWarnings)
	}
}

func TestRwLockAndAsyncRwLockHintsAndRun(t *testing.T) {
	rust := `
use std::sync::RwLock;
use tauri::State;

pub struct AppData { pub count: u32 }
pub struct AsyncData { pub count: u32 }

#[tauri::command]
pub fn read_only(state: State<'_, RwLock<AppData>>) -> u32 {
    let g = state.read().unwrap();
    g.count
}

#[tauri::command]
pub fn write_only(state: State<'_, RwLock<AppData>>) {
    let mut g = state.write().unwrap();
    g.count += 1;
}

#[tauri::command]
pub async fn read_and_write(state: State<'_, tokio::sync::RwLock<AsyncData>>) -> u32 {
    let prev = state.read().await.count;
    state.write().await.count = prev + 1;
    prev
}
`
	res := ParseRustSourceWithOptions("src/lib.rs", rust, false)
	backendBytes, _, err := generateBackendGoWithFallback("main", res.Structs, res.Enums, res.TypeAliases, res.Commands, false, true)
	if err != nil {
		t.Fatalf("generateBackendGoWithFallback: %v", err)
	}
	backend := string(backendBytes)

	readBody := extractFuncBody(t, backend, "ReadOnly")
	if !strings.Contains(readBody, "mu.RLock(); defer mu.RUnlock()") {
		t.Errorf("ReadOnly missing RLock/RUnlock hint:\n%s", readBody)
	}
	if strings.Contains(readBody, "mu.Lock(); defer mu.Unlock()") {
		t.Errorf("ReadOnly should not emit Lock/Unlock hint:\n%s", readBody)
	}

	writeBody := extractFuncBody(t, backend, "WriteOnly")
	if !strings.Contains(writeBody, "mu.Lock(); defer mu.Unlock()") {
		t.Errorf("WriteOnly missing Lock/Unlock hint:\n%s", writeBody)
	}
	if strings.Contains(writeBody, "mu.RLock(); defer mu.RUnlock()") {
		t.Errorf("WriteOnly should not emit RLock/RUnlock hint:\n%s", writeBody)
	}

	bothBody := extractFuncBody(t, backend, "ReadAndWrite")
	if !strings.Contains(bothBody, "mu.RLock(); defer mu.RUnlock()") || !strings.Contains(bothBody, "mu.Lock(); defer mu.Unlock()") {
		t.Errorf("ReadAndWrite must emit both RLock/RUnlock and Lock/Unlock hints:\n%s", bothBody)
	}

	// Execute real RwLock and AsyncRwLock read/write locking against a headless app.
	type ManagedAppData struct{ Count uint32 }
	type ManagedAsyncData struct{ Count uint32 }
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatalf("build headless app: %v", err)
	}
	h := app.Handle()
	if !tauri.Manage(h, tauricmd.RwLock[ManagedAppData]{Value: ManagedAppData{Count: 1}}) {
		t.Fatal("Manage RwLock failed")
	}
	if !tauri.Manage(h, tauricmd.AsyncRwLock[ManagedAsyncData]{Value: ManagedAsyncData{Count: 10}}) {
		t.Fatal("Manage AsyncRwLock failed")
	}
	stRW, ok := tauri.TryState[tauricmd.RwLock[ManagedAppData]](h)
	if !ok {
		t.Fatal("TryState[RwLock] failed")
	}
	func() {
		mu := stRW.Inner()
		mu.Lock()
		defer mu.Unlock()
		mu.Value.Count++
	}()
	func() {
		mu := stRW.Inner()
		mu.RLock()
		defer mu.RUnlock()
		if mu.Value.Count != 2 {
			t.Fatalf("RwLock count = %d, want 2", mu.Value.Count)
		}
	}()
	stARW, ok := tauri.TryState[tauricmd.AsyncRwLock[ManagedAsyncData]](h)
	if !ok {
		t.Fatal("TryState[AsyncRwLock] failed")
	}
	func() {
		mu := stARW.Inner()
		mu.Lock()
		defer mu.Unlock()
		mu.Value.Count += 5
	}()
	func() {
		mu := stARW.Inner()
		mu.RLock()
		defer mu.RUnlock()
		if mu.Value.Count != 15 {
			t.Fatalf("AsyncRwLock count = %d, want 15", mu.Value.Count)
		}
	}()
}

func TestUnitEnumConstantsAndChannelHint(t *testing.T) {
	rust := `
use serde::{Deserialize, Serialize};
use tauri::ipc::Channel;

#[derive(Serialize)]
pub struct StatusIdle {
    pub code: u32,
}

#[derive(Serialize)]
#[serde(rename_all = "snake_case")]
pub enum Status {
    Idle,
    InProgress,
    #[serde(rename = "DONE")]
    Done,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum Mode {
    AutoMode,
    Manual,
}

#[tauri::command]
pub fn watch_status(on_event: Channel<Status>) {
    let _ = on_event.send(Status::Idle);
}
`
	res := ParseRustSourceWithOptions("src/lib.rs", rust, false)
	backendBytes, _, err := generateBackendGoWithFallback("main", res.Structs, res.Enums, res.TypeAliases, res.Commands, false, true)
	if err != nil {
		t.Fatalf("generateBackendGoWithFallback: %v", err)
	}
	backend := string(backendBytes)
	for _, want := range []string{
		`StatusIdle2      Status = "idle"`,
		`StatusInProgress Status = "in_progress"`,
		`StatusDone       Status = "DONE"`,
		`ModeAutoMode Mode = "autoMode"`,
		`ModeManual   Mode = "manual"`,
		`// Example send: err := ch.Send(StatusIdle2)`,
	} {
		// Allow gofmt spacing variations inside const blocks.
		normGot := regexp.MustCompile(`[ \t]+`).ReplaceAllString(backend, " ")
		normWant := regexp.MustCompile(`[ \t]+`).ReplaceAllString(want, " ")
		if !strings.Contains(normGot, normWant) {
			t.Errorf("generated backend missing %q:\n%s", want, backend)
		}
	}
}

func TestStructCustomSerializeAndFieldWarnings(t *testing.T) {
	rust := `
use serde::{Serialize, Serializer};

#[derive(Serialize)]
pub struct Item {
    #[serde(serialize_with = "hexed")]
    pub raw: u32,
    #[serde(with = "my_mod")]
    pub extra: String,
    #[serde(skip_serializing_if = "is_zero")]
    pub count: u32,
}

pub struct CustomPayload {
    pub inner: u32,
}

impl Serialize for CustomPayload {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_u32(self.inner)
    }
}

#[derive(Serialize)]
#[serde(tag = "k", content = "v")]
pub enum Wrapper {
    Item(Item),
    Custom(CustomPayload),
}
`
	res := ParseRustSourceWithOptions("src/lib.rs", rust, false)
	backendBytes, warnings, err := generateBackendGoForScan("main", res, false, true)
	if err != nil {
		t.Fatalf("generateBackendGoForScan: %v", err)
	}
	backend := string(backendBytes)
	allWarnings := strings.Join(warnings, "\n")

	for _, want := range []string{
		"type Item struct {",
		`serialize_with = "hexed"`,
		`with = "my_mod"`,
		`skip_serializing_if = "is_zero"`,
		"port JSON by hand",
		"// Custom impl serde::Serialize for CustomPayload:",
		"type CustomPayload = any",
	} {
		if !strings.Contains(backend, want) {
			t.Errorf("backend missing %q:\n%s", want, backend)
		}
	}
	for _, wantWarn := range []string{
		"Item.Raw",
		"Item.Extra",
		"Item.Count",
		"CustomPayload",
		"impl serde::Serialize",
	} {
		if !strings.Contains(allWarnings, wantWarn) {
			t.Errorf("warnings missing %q:\n%s", wantWarn, allWarnings)
		}
	}
}

func TestUnitEnumWithSkippedVariant(t *testing.T) {
	rust := `
use serde::{Deserialize, Serialize};

#[derive(Serialize)]
#[serde(rename_all = "snake_case")]
pub enum SkipUnit {
    Ready,
    #[serde(skip)]
    Hidden,
    InProgress,
}

#[derive(Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum BothSkipUnit {
    Open,
    #[serde(skip)]
    Internal,
    Closed,
}

#[derive(Serialize)]
pub enum SkipUnitWithCfg {
    Alpha,
    #[serde(skip)]
    Secret,
    #[cfg(target_os = "linux")]
    LinuxOnly,
}

#[derive(Serialize)]
pub enum SkipPayloadEnum {
    Ok(u32),
    #[serde(skip)]
    Internal,
}

#[derive(Serialize)]
pub enum SkipUnitAll {
    #[serde(skip)]
    OnlyHidden,
}

#[derive(Serialize)]
pub struct Item {
    pub id: u32,
}

#[derive(Serialize)]
pub enum Ev {
    Item(Item),
    Ping,
}
`
	res := ParseRustSourceWithOptions("src/lib.rs", rust, false)
	backendBytes, _, err := generateBackendGoWithFallback("main", res.Structs, res.Enums, res.TypeAliases, res.Commands, false, true)
	if err != nil {
		t.Fatalf("generateBackendGoWithFallback: %v", err)
	}
	backend := string(backendBytes)
	norm := regexp.MustCompile(`[ \t]+`).ReplaceAllString(backend, " ")

	for _, want := range []string{
		`type SkipUnit string`,
		`SkipUnitReady SkipUnit = "ready"`,
		`SkipUnitInProgress SkipUnit = "in_progress"`,
		`type BothSkipUnit = any`,
		`type SkipUnitWithCfg = any`,
		`type SkipPayloadEnum = any`,
		`type SkipUnitAll = any`,
		`type EvItem struct {`,
	} {
		if !strings.Contains(norm, want) {
			t.Errorf("backend missing %q:\n%s", want, backend)
		}
	}
	for _, forbid := range []string{
		`SkipUnitHidden`,
		`BothSkipUnitInternal`,
		`func (dst *SkipUnit) UnmarshalTauriValue`,
		`func (dst *EvItem) UnmarshalJSON`,
		`func (dst *EvItem) UnmarshalTauriValue`,
	} {
		if strings.Contains(backend, forbid) {
			t.Errorf("backend must not contain %q:\n%s", forbid, backend)
		}
	}
	// SkipUnit must include a comment naming the skipped variant Hidden.
	if !regexp.MustCompile(`(?m)^//.*skip.*\bHidden\b`).MatchString(backend) {
		t.Errorf("backend missing comment naming skipped variant Hidden:\n%s", backend)
	}
}
