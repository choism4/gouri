package migrate

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCommandBodyImports(t *testing.T) {
	structs, cmds := ParseRustSource("lib.rs", `
use tauri::ipc::{Request as Input, Response as Reply};
use tauri::ipc as wire;
struct Response { name: String }
struct Request { count: usize }
#[tauri::command] fn first(req: Input<'_>)->Result<Reply, String>{}
#[tauri::command] fn second(req: wire::Request<'_>)->wire::InvokeResponseBody{}
#[tauri::command] fn third(req: Request)->Response{}
#[tauri::command] fn bytes()->Vec<u8>{}
mod access {
  pub use tauri::ipc::Response as Output;
}
#[tauri::command] fn nested()->access::Output{}
`)
	if len(cmds) != 5 {
		t.Fatalf("commands %#v", cmds)
	}
	for _, cmd := range cmds {
		request := cmd.Name == "first" || cmd.Name == "second"
		response := request || cmd.Name == "nested"
		if cmd.takesRequest() != request || cmd.ReturnsIPCResponse != response || cmd.ReturnsResult != (cmd.Name == "first") || (response && cmd.GoReturn != "any") {
			t.Errorf("%s classified incorrectly: %+v", cmd.Name, cmd)
		}
		if cmd.Name == "third" && (len(cmd.Params) != 1 || cmd.GoReturn != "Response") {
			t.Errorf("local types: %+v", cmd)
		}
	}
	b, _, err := generateBackendGoWithFallback("main", structs, nil, nil, cmds, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), "tauricmd.EncodeResponse(") != 3 || strings.Contains(string(b), "type Reply = any") || strings.Contains(string(b), "type Output = any") {
		t.Fatalf("generated backend:\n%s", b)
	}
}

func TestModuleQualifiedStructs(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		file := filepath.Join(root, "src", name)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("lib.rs", `
 mod search;
 mod feed;
 mod commands;
 #[derive(serde::Serialize)]
 struct SearchEntry { source: String }
 `)
	write("search/mod.rs", `
 #[derive(serde::Serialize,serde::Deserialize)]
 pub struct Entry { pub body: String }
 #[derive(serde::Serialize)]
 pub struct Results { pub rows: Vec<Entry> }
 pub type Match = Option<self::Entry>;
 `)
	write("feed.rs", `
 #[derive(serde::Serialize,serde::Deserialize)]
 pub struct Entry { pub title: String, pub seen: bool }
 #[derive(serde::Serialize)]
 pub struct Feed { pub rows: Vec<Entry> }
 `)
	write("commands.rs", `
 #[tauri::command]
 pub fn find(input: Option<Hit>) -> Result<Vec<search::Entry>,String> { todo!() }
 use crate::{search::{self, Entry as Hit}, feed::Entry};
 #[tauri::command]
 pub fn list(input: std::collections::HashMap<String, Entry>) -> Vec<crate::feed::Entry> { todo!() }
 `)
	scan := func() RustScanResult {
		res, err := ScanRustProject(root, false)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := scan()
	if other := scan(); !reflect.DeepEqual(res, other) {
		t.Fatal("non-deterministic module resolution")
	}
	types := map[string]RustStruct{}
	for _, s := range res.Structs {
		types[s.Name] = s
	}
	if len(res.Commands) != 2 || len(res.TypeAliases) != 1 {
		t.Fatalf("scan: %+v", res)
	}
	find, list := res.Commands[0], res.Commands[1]
	hit := strings.TrimPrefix(find.GoReturn, "[]")
	if hit == "Entry" || hit == "SearchEntry" || len(types[hit].Fields) != 1 || types[hit].Fields[0].JSONName != "body" {
		t.Fatalf("find = %s, want the one-field search type, warnings %v", find.GoReturn, res.Warnings)
	}
	if find.RustReturn != "Result<Vec<search::Entry>,String>" || find.Params[0].RustType != "Option<Hit>" || find.Params[0].GoType != "*"+hit ||
		types["Results"].Fields[0].GoType != "[]"+hit || res.TypeAliases[0].GoTarget != "*"+hit {
		t.Fatalf("search references: %+v %+v %+v", find, types["Results"], res.TypeAliases)
	}
	if list.GoReturn != "[]Entry" || list.Params[0].GoType != "map[string]Entry" || types["Feed"].Fields[0].GoType != "[]Entry" || len(types["Entry"].Fields) != 2 {
		t.Fatalf("feed references: %+v %+v", list, types["Feed"])
	}
	generated, _, err := GenerateBackendGoWithTypes("example", res.Structs, res.Enums, res.TypeAliases, res.Commands)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "backend.go"), generated, 0644); err != nil {
		t.Fatal(err)
	}
	check := `package example
import("encoding/json";"testing")
func TestResults(t *testing.T){
 got,err:=json.Marshal(struct{A Results;B Feed}{Results{Rows:[]` + hit + `{{Body:"notes"}}},Feed{Rows:[]Entry{{Title:"book"}}}})
 if err!=nil||string(got)!="{\"A\":{\"rows\":[{\"body\":\"notes\"}]},\"B\":{\"rows\":[{\"title\":\"book\",\"seen\":false}]}}" { t.Fatalf("%s %v",got,err) }
}`
	if err := os.WriteFile(filepath.Join(dir, "shapes_test.go"), []byte(check), 0644); err != nil {
		t.Fatal(err)
	}
	runGoVetAndTestInDir(t, dir)
}

func TestInlineModuleStructs(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 mod first {
    #[derive(Serialize)]
    pub struct View { name: String }
    mod child {
       use super::View;
       #[tauri::command] fn read() -> Option<View> { todo!() }
    }
 }
 mod second {
    #[derive(Serialize)]
    pub struct View { x: i32, y: i32 }
    #[tauri::command] fn show() -> View { todo!() }
 }
 #[tauri::command] fn write(view: first::View) -> second::View { todo!() }
 `, false)
	if len(scan.Structs) != 2 || len(scan.Commands) != 3 || scan.Commands[0].GoReturn != "*FirstView" || scan.Commands[1].GoReturn != "View" ||
		scan.Commands[2].Params[0].GoType != "FirstView" || scan.Commands[2].GoReturn != "View" {
		t.Fatalf("module paths lost: %+v", scan)
	}
}

func TestModuleTypeImports(t *testing.T) {
	const definitions = `
 mod old {
   #[derive(Serialize)] pub struct Status { version: String, installed: bool }
 }
 mod services {
   pub mod desktop {
     #[derive(Serialize)] pub struct Status { running: bool }
   }
   pub use desktop::Status as Snapshot;
 }
 `
	for _, tc := range []struct{ source, want string }{
		{"use crate::services::desktop::{Status as State}; #[tauri::command] fn show()->State{todo!()}", "DesktopStatus"},
		{"use crate::services::desktop::*; #[tauri::command] fn show()->Status{todo!()}", "DesktopStatus"},
		{"use crate::services::desktop as ui; mod sub {use super::*; #[tauri::command] fn show()->ui::Status{todo!()}}", "DesktopStatus"},
		{"mod one {pub use crate::old as ui;} mod two {pub use crate::services::desktop as ui;} use one::*;use two::*; #[tauri::command] fn show()->ui::Status{todo!()}", "any"},
		{"use crate::services::Snapshot; #[tauri::command] fn show()->Snapshot{todo!()}", "DesktopStatus"},
		{"use crate::services as s; #[tauri::command] fn show()->s::Snapshot{todo!()}", "DesktopStatus"},
		{"use crate::services::desktop::*; use crate::old::*; #[tauri::command] fn show()->Status{todo!()}", "any"},
		{"#[tauri::command] fn show()->crate::unavailable::Status{todo!()}", "any"},
		{"mod child {use crate::services::desktop::Status;} #[tauri::command] fn show()->old::Status{todo!()}", "Status"},
		{"mod cycle {pub use super::cycle::Status;} #[tauri::command] fn show()->cycle::Status{todo!()}", "any"},
	} {
		s := ParseRustSourceWithOptions("src/lib.rs", definitions+tc.source, false)
		if len(s.Commands) != 1 || s.Commands[0].GoReturn != tc.want {
			t.Errorf("%s = %+v, want %s", tc.source, s.Commands, tc.want)
		}
		if tc.want == "any" && !strings.Contains(strings.Join(s.Warnings, " "), "ambiguous struct") {
			t.Errorf("missing diagnostic for %s", tc.source)
		}
	}
}
