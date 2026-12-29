package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedHashMap(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use std::collections::HashMap as Dictionary;
 use std::sync::{Mutex,RwLock};
 use tauri::{State,Manager};
 type Data<T> = Mutex<Dictionary<String,T>>;
 mod ui {
  use std::collections::hash_map::HashMap;
  pub struct Prefs { pub labels:HashMap<String,String>, pub counts:HashMap<u16,u8> }
 }
 use ui::Prefs;
 #[tauri::command] fn load(saved:State<'_,Data<String>>,names:State<'_,Dictionary<&'static str,i32>>,flags:State<'_,RwLock<Dictionary<String,bool>>>,prefs:State<'_,Prefs>){}
 fn main(){tauri::Builder::default()
 .manage(Mutex::new(Dictionary::<String,String>::from([("name".into(),"old".into()),("色".into(),"red".into()),("name".into(),"new".into())])))
 .manage(Dictionary::from([("a",1),("b",2)]))
 .setup(|app|{
   app.manage(RwLock::new(Dictionary::<String,bool>::with_capacity(1_024usize)));
   app.manage(Prefs{ labels:Default::default(),counts:Dictionary::from([(1,255),(0,2)]) });
   Ok(())
 })
 .invoke_handler(tauri::generate_handler![load])
 .run(tauri::generate_context!()).unwrap()}
 `)
	for _, piece := range []string{
		`tauricmd.Mutex[map[string]string]{Value: map[string]string{"色": "red", "name": "new"}}`,
		`map[tauricmd.StaticStr]int32{tauricmd.StaticStr("a"): int32(1), tauricmd.StaticStr("b"): int32(2)}`,
		`tauricmd.RwLock[map[string]bool]{Value: make(map[string]bool, 1024)}`,
		`ManagedPrefs{Labels: map[string]string{}, Counts: map[uint16]uint8{uint16(1): uint8(255), uint16(0): uint8(2)}}`,
	} {
		if !strings.Contains(main, piece) {
			t.Errorf("missing %s: %v", piece, r.Warnings)
		}
	}
	data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`stateSaved tauricmd.State[tauricmd.Mutex[map[string]string]]`, `stateNames tauricmd.State[map[tauricmd.StaticStr]int32]`, `stateFlags tauricmd.State[tauricmd.RwLock[map[string]bool]]`, `statePrefs tauricmd.State[ManagedPrefs]`} {
		if !strings.Contains(string(data), part) {
			t.Errorf("missing %s: %v", part, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestManagedHashMapLiteral(t *testing.T) {
	b := pluginBuilder{scope: &rustModule{imports: map[string]string{"Data": "std::collections::HashMap"}}}
	for _, tc := range []struct{ expr, key, value, want string }{
		{`Data::<String,u32>::new()`, "", "", "map[string]uint32{}"},
		{`Data::<u8,bool>::default()`, "", "", "map[uint8]bool{}"},
		{`Data::from([("name".into(),"value".into())])`, "String", "String", `map[string]string{"name":"value"}`},
		{`Data::from([(1,0),(2u16,255u8)])`, "", "", `map[uint16]uint8{uint16(1):uint8(0),uint16(2):uint8(255)}`},
		{`Data::from([(1,2),(1i64,3u16)])`, "", "", "map[int64]uint16{int64(1):uint16(3)}"},
		{`Data::from([("a",vec![2u8])])`, "", "", `map[tauricmd.StaticStr]tauricmd.Bytes{tauricmd.StaticStr("a"):tauricmd.Bytes{uint8(2)}}`},
		{`Data::from([])`, "String", "bool", "map[string]bool{}"},
		{`Default::default()`, "String", "bool", "map[string]bool{}"},
		{`Data::new()`, "", "", ""},
		{`Data::<String,String,Hasher>::new()`, "", "", ""},
		{`Data::from([("key".to_owned(),dyn_value())])`, "", "", ""},
		{`other::HashMap::<String,String>::new()`, "", "", ""},
		{`Data::<String,u32>::with_capacity(limit())`, "", "", ""},
		{`Data::<u8,u8>::from([(1,256)])`, "", "", ""},
		{`Data::<f32,u32>::new()`, "", "", ""},
		{`Data::<i32,String>::new()`, "u8", "String", ""},
		{`Data::from([(vec![1u8],2)])`, "", "", ""},
	} {
		typ, got := b.managedMap(tc.expr, tc.key, tc.value)
		if got != tc.want || (typ == "") != (got == "") {
			t.Errorf("%s: got (%s,%s), want %s", tc.expr, typ, got, tc.want)
		}
	}
}

func TestManagedHashMapRequiresWholeRecord(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use std::collections::HashMap;
 struct Cache { keys:HashMap<String,u8>,active:bool }
 fn main(){tauri::Builder::default().manage(Cache{keys:HashMap::from([("first".into(),1),("other".into(),get_count())]),active:true}).run(tauri::generate_context!()).unwrap()}
 `)
	if strings.Contains(main, "gourirt.WithState(") || !strings.Contains(strings.Join(r.Warnings, " "), "port Rust manage calls") {
		t.Fatalf("partially initialized cache: %v", r.Warnings)
	}
}
