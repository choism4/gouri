package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedVectorState(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use std::vec::Vec as Buffer;
 use std::sync::{Mutex as Lock,RwLock};
 use tauri::{State,Manager};
 type Queue<T> = Lock<Buffer<T>>;
 type Byte = u8;
 #[tauri::command] fn list(items:State<'_,Queue<String>>, raw:State<'_,Vec<Byte>>, fixed:State<'_,Vec<&'static str>>, flags:State<'_,RwLock<Vec<bool>>>,counts:State<'_,Vec<i32>>, names:State<'_,Vec<String>>) {}
 fn main(){
 tauri::Builder::default()
  .manage(Lock::new(vec!["한,글".to_string(), String::from("x"), String::new(),]))
  .manage(Vec::from([0,255u8,1]))
  .manage(Buffer::<String>::new())
  .manage(vec!["A","B"])
  .manage(vec![-10,255])
  .setup(|app|{app.manage(RwLock::new(std::vec![false; 2usize]));Ok(())})
  .invoke_handler(tauri::generate_handler![list])
  .run(tauri::generate_context!()).unwrap()
 }`)
	for _, part := range []string{
		`gourirt.WithState(tauricmd.Mutex[[]string]{Value: []string{"한,글", "x", ""}})`,
		`gourirt.WithState(tauricmd.Bytes{uint8(0), uint8(255), uint8(1)})`,
		`gourirt.WithState([]string{})`, `gourirt.WithState([]tauricmd.StaticStr{tauricmd.StaticStr("A"), tauricmd.StaticStr("B")})`,
		`gourirt.WithState([]int32{int32(-10), int32(255)})`,
		`gourirt.Manage(app, tauricmd.RwLock[[]bool]{Value: slices.Repeat([]bool{false}, 2)})`,
	} {
		if !strings.Contains(main, part) {
			t.Errorf("missing %s: %v", part, r.Warnings)
		}
	}
	data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`stateItems tauricmd.State[tauricmd.Mutex[[]string]]`, `stateRaw tauricmd.State[tauricmd.Bytes]`, `stateFixed tauricmd.State[[]tauricmd.StaticStr]`, `stateFlags tauricmd.State[tauricmd.RwLock[[]bool]]`, `stateCounts tauricmd.State[[]int32]`, `stateNames tauricmd.State[[]string]`} {
		if !strings.Contains(string(data), part) {
			t.Errorf("missing %s: %v", part, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestManagedVectorLiterals(t *testing.T) {
	b := pluginBuilder{scope: &rustModule{}}
	for expr, want := range map[string]string{
		`vec![0,255u8]`:                    "tauricmd.Bytes",
		`vec![0,255]`:                      "[]int32",
		`vec![0,65535_u16]`:                "[]uint16",
		`Vec::<&'static str>::new()`:       "[]tauricmd.StaticStr",
		`vec![String::from("A;!");0]`:      "[]string",
		`Vec::from([vec![1u8],vec![2u8]])`: "[]tauricmd.Bytes",
		`std::vec![true,false]`:            "[]bool",
		`other::vec![true,false]`:          "",
		`other::Vec::<bool>::new()`:        "",
		`vec![1u8,256]`:                    "",
		`vec![1,-1u8]`:                     "",
		`vec!["A".to_string(),read()]`:     "",
		`vec![true;count()]`:               "",
		`vec![vec![1u8];2]`:                "",
		`vec![]`:                           "",
		`Vec::new()`:                       "",
		`vec![0][0]`:                       "",
	} {
		got, value := b.managedValue(expr)
		if got != want || (value == "") != (want == "") {
			t.Errorf("%s: got (%s,%s), want %q", expr, got, value, want)
		}
	}
}

func TestManagedVectorDoesNotGuess(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use tauri::Manager;
 #[tauri::command] fn read(saved:tauri::State<'_,Vec<u8>>) {}
 fn main(){tauri::Builder::default().manage(vec![1,2]).manage(vec!["slices.Repeat(".to_string()])
 .setup(|app|{app.manage(vec![1u8, read_byte()]);Ok(())})
 .invoke_handler(tauri::generate_handler![read])
 .run(tauri::generate_context!()).unwrap()}
 `)
	if strings.Contains(main, `"slices"`) || strings.Contains(main, "tauricmd.Bytes") || !strings.Contains(main, "WithState([]int32{") || !strings.Contains(strings.Join(r.Warnings, " "), "port Rust manage calls") {
		t.Errorf("partly inferred vector or followed command type: %v", r.Warnings)
	}
	vetGenerated(t, r.OutputDir)
}

func TestManagedVectorFields(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use tauri::{Manager,State};
 use std::sync::{Mutex as Lock, RwLock};
 mod data{
  use std::sync::{Mutex,RwLock};
  use std::vec::Vec as Buffer;
  pub struct Files{
   pub recent:Mutex<Buffer<String>>,
   pub selected:RwLock<Vec<bool>>,
   pub thumbnail: Vec<u8>,
   pub offsets:Vec<i64>,
   pub columns:Vec<&'static str>,
   pub spare: Vec<String>
  }
  pub struct Queue(pub Mutex<Vec<String>>);
 }
 use data::{Files,Queue};
 #[tauri::command] fn load(files:State<'_,Files>,queue:State<'_,Queue>){}
 fn main(){tauri::Builder::default()
 .manage(Files{recent:Lock::new(vec!["first".into(),"한글".to_string()]),selected:RwLock::new(vec![false;3]),
   thumbnail:vec![0,128,255], offsets:Vec::from([-1,20]),columns:vec!["a","b"],spare:Vec::with_capacity(1_024)})
 .setup(|app|{app.manage(Queue(Lock::new(Default::default()))); Ok(())})
 .invoke_handler(tauri::generate_handler![load])
 .run(tauri::generate_context!()).unwrap()}
 `)
	for _, piece := range []string{
		`Recent: tauricmd.Mutex[[]string]{Value: []string{"first", "한글"}}`,
		`Selected: tauricmd.RwLock[[]bool]{Value: slices.Repeat([]bool{false}, 3)}`,
		`Thumbnail: tauricmd.Bytes{uint8(0), uint8(128), uint8(255)}`,
		`Offsets: []int64{int64(-1), int64(20)}`,
		`Columns: []tauricmd.StaticStr{tauricmd.StaticStr("a"), tauricmd.StaticStr("b")}`,
		`Spare: make([]string, 0, 1024)`,
		`gourirt.Manage(app, ManagedQueue{Value: tauricmd.Mutex[[]string]{Value: []string{}}})`,
	} {
		if !strings.Contains(main, piece) {
			t.Errorf("missing %s: %v", piece, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestManagedVectorExpectedType(t *testing.T) {
	b := pluginBuilder{scope: &rustModule{}}
	for _, tc := range []struct{ rust, expr, typ string }{
		{"u8", "vec![]", "tauricmd.Bytes"},
		{"u8", "Vec::new()", "tauricmd.Bytes"},
		{"u16", "Vec::default()", "[]uint16"},
		{"i16", "std::default::Default::default()", "[]int16"},
		{"String", "std::vec::Vec::with_capacity(4usize)", "[]string"},
		{"String", "Vec::<String>::from([\"\uD55C\".into()])", "[]string"},
		{"u8", "vec![256]", ""},
		{"i8", "Vec::<u8>::new()", ""},
		{"String", "other::Vec::new()", ""},
		{"String", "Vec::with_capacity(limit())", ""},
		{"String", "Vec::with_capacity(-1)", ""},
		{"unknown::Type", "Vec::new()", ""},
	} {
		typ, value := b.managedVector(tc.expr, tc.rust)
		if typ != tc.typ || (value == "") != (tc.typ == "") {
			t.Errorf("%s for Vec<%s> = (%s,%s), want %s", tc.expr, tc.rust, typ, value, tc.typ)
		}
	}
}
