package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Both Rust versions check the first argument that cannot be extracted.
// The two counts have the same JSON representation but distinct state cells.
func TestManagedCommandState(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.state"}`, "", `
use std::sync::{Mutex as Lock,RwLock};
use tauri::{State as S,Manager};
type Inner = Lock<i32>;
type Shared<'a,T> = S<'a,T>;
struct Missing;
#[tauri::command]
fn add(delta:i32, my_state:S<'_,Inner>, title:S<'_,String>, label:S<'_,&'static str>, left:S<'_,u8>, right:S<'_,u32>) {}
#[tauri::command]
fn read(my_state:Shared<'_,Lock<i32>>) {}
#[tauri::command(rename_all="snake_case")]
fn fail(missing_state:tauri::State<'_,Missing>,delta:i32) {}
fn run(){
 tauri::Builder::default()
  .manage(Lock::new(-4i32))
  .manage(String::from("value")).manage("literal")
  .manage(5u8).manage(7_u32)
  .setup(|app|{
    let _ = app.manage(RwLock::new(true));
    app.handle().manage(11i16);
    Ok(())
  })
  .invoke_handler(tauri::generate_handler![add,read,fail])
  .run(tauri::generate_context!()).unwrap();
}`)
	for _, want := range []string{
		`gourirt.WithState(tauricmd.Mutex[int32]{Value: int32(-4)})`,
		`gourirt.WithState("value")`, `gourirt.WithState(tauricmd.StaticStr("literal"))`, `gourirt.WithState(uint8(5))`, `gourirt.WithState(uint32(7))`,
		`gourirt.Manage(app, tauricmd.RwLock[bool]{Value: true})`, `gourirt.Manage(app, int16(11))`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s (%v)", want, report.Warnings)
		}
	}
	data, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	for _, want := range []string{
		`tauricmd.StateFromContext[tauricmd.Mutex[int32]](ctx, "myState", "add")`,
		`tauricmd.StateFromContext[tauricmd.Mutex[int32]](ctx, "myState", "read")`,
		`tauricmd.StateFromContext[ManagedMissing](ctx, "missing_state", "fail")`,
		`tauricmd.StateFromContext[uint8]`, `tauricmd.StateFromContext[uint32]`,
		`stateTitle tauricmd.State[string]`, `stateLabel tauricmd.State[tauricmd.StaticStr]`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, `in.Decode("myState"`) || strings.Contains(body, "Skipped Tauri runtime params") {
		t.Fatal("managed state cannot be supplied by a page")
	}
	add := strings.Index(body, `"myState", "add"`)
	fail := strings.Index(body, `"missing_state", "fail"`)
	if !(strings.Index(body, `in.Decode("delta"`) < add && fail < strings.LastIndex(body, `in.Decode("delta"`)) {
		t.Fatal("argument errors lost their original order")
	}
	vetGenerated(t, report.OutputDir)
}

func TestManageRequiresKnownInitializer(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.state"}`, "", `
    fn main(){ tauri::Builder::default().manage(make_database()).manage("tauricmd.".to_owned())
    .run(tauri::generate_context!()).unwrap(); }`)
	if strings.Contains(main, "pkg/ipc/tauricmd") || strings.Count(main, "gourirt.WithState(") != 1 ||
		!strings.Contains(strings.Join(report.Warnings, "\n"), "manage calls") {
		t.Fatal(report.Warnings)
	}
}

func TestDesktopStateRecords(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.state"}`, "", `
 use std::sync::{Mutex as Guard,RwLock};
 use tauri::{State,Manager};
 mod docs {
   use std::sync::{Mutex as Lock, RwLock};
   pub struct Shared {pub title:String,pub count:Lock<i32>,pub enabled:RwLock<bool>}
   pub struct Session(pub &'static str);
   pub struct Limits(pub u16,pub i32);
 }
 use docs::{Shared as Store,Session as Active,Limits};
 struct Flags(bool);
 #[derive(serde::Serialize)]
 struct Number(i32);
 struct Unused(String);
 #[tauri::command]
 fn bump(app:State<'_,Store>,session:State<'_,Active>,limits:State<'_,Limits>,flags:State<'_,Flags>, number:State<'_,Number>){}
 #[cfg(mobile)]
 fn main(){tauri::Builder::default().manage(Flags(false)).run(tauri::generate_context!()).unwrap();}
 #[cfg(desktop)]
 fn main(){
   tauri::Builder::default()
     .manage(Store {count:Guard::new(-2),enabled:RwLock::new(true),title:"notes, one".into()})
     .manage(Active("desk"))
     .manage(Limits(35,-7))
     .manage(Number(12))
     .setup(|app|{app.manage(Flags(true));Ok(())})
     .invoke_handler(tauri::generate_handler![bump])
     .run(tauri::generate_context!()).unwrap();
 }`)
	for _, want := range []string{
		`ManagedShared{Title: "notes, one", Count: tauricmd.Mutex[int32]{Value: int32(-2)}, Enabled: tauricmd.RwLock[bool]{Value: true}}`,
		`gourirt.WithState(ManagedSession{Value: "desk"})`,
		`gourirt.WithState(ManagedLimits{Item0: uint16(35), Item1: int32(-7)})`,
		`gourirt.Manage(app, ManagedFlags{Value: true})`,
		`gourirt.WithState(Number{Value: 12})`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s (%v)", want, report.Warnings)
		}
	}
	data, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ManagedShared", "ManagedSession", "ManagedLimits", "ManagedFlags", "Number"} {
		if !strings.Contains(string(data), "tauricmd.StateFromContext["+name+"]") {
			t.Errorf("wrong key for %s", name)
		}
	}
	if strings.Contains(string(data), "Unused") || strings.Contains(main, "Value: false") || strings.Contains(string(data), "ManagedShared) MarshalJSON") {
		t.Fatal("unexpected state declaration, mobile registration or wire codec")
	}
	vetGenerated(t, report.OutputDir)
}

func TestNoPartialStateRecord(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.state"}`, "", `
 struct Custom {ready:bool,label:String}
 struct Gated {#[cfg(windows)] mode:u32}
 fn main(){
   tauri::Builder::default()
     .manage(Custom{ready:true,label:choose_label()})
     .manage(Gated{mode:1})
     .run(tauri::generate_context!()).unwrap();
 }`)
	if strings.Contains(main, "gourirt.WithState(") || !strings.Contains(strings.Join(report.Warnings, " "), "manage calls") {
		t.Fatal(report.Warnings)
	}
}
