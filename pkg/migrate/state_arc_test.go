package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedArc(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use std::sync::{Arc as Share,RwLock,Mutex as Lock};
 use tauri::{State,Manager};
 type List<T> = Share<Lock<Vec<T>>>;
 mod prefs{use std::sync::{Arc, RwLock};pub struct Settings{pub labels:Arc<RwLock<Vec<String>>>}}
 use prefs::Settings;
 #[tauri::command]
 fn read(shared:State<'_,List<String>>,own:State<'_,Lock<Vec<String>>>,prefs:State<'_,Settings>,header:State<'_,std::sync::Arc<String>>) {}
 fn main(){tauri::Builder::default()
 .manage(Share::new(Lock::new(vec!["first".to_string()])))
 .manage(Lock::new(Vec::<String>::new()))
 .manage(Settings{labels:Share::new(RwLock::new(Vec::new()))})
 .setup(|app|{app.manage(std::sync::Arc::new("title".to_owned()));Ok(())})
 .invoke_handler(tauri::generate_handler![read])
 .run(tauri::generate_context!()).unwrap()}
 `)
	for _, want := range []string{
		`gourirt.WithState(tauricmd.NewArc(tauricmd.Mutex[[]string]{Value: []string{"first"}}))`,
		`gourirt.WithState(tauricmd.Mutex[[]string]{Value: []string{}})`,
		`gourirt.WithState(ManagedSettings{Labels: tauricmd.NewArc(tauricmd.RwLock[[]string]{Value: []string{}})})`,
		`gourirt.Manage(app, tauricmd.NewArc("title"))`,
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s: %v", want, r.Warnings)
		}
	}
	data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`stateShared tauricmd.State[tauricmd.Arc[tauricmd.Mutex[[]string]]]`,
		`stateOwn tauricmd.State[tauricmd.Mutex[[]string]]`,
		`statePrefs tauricmd.State[ManagedSettings]`,
		`stateHeader tauricmd.State[tauricmd.Arc[string]]`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %s: %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestManagedArcRequiresStandardType(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use others::Arc;
 #[tauri::command] fn load(obj:tauri::State<'_,Arc<u8>>){}
 fn main(){tauri::Builder::default().manage(Arc::new(1u8)).manage(std::sync::Arc::new(make_state()))
 .invoke_handler(tauri::generate_handler![load]).run(tauri::generate_context!()).unwrap()}
 `)
	if strings.Contains(main, "tauricmd.NewArc(") || !strings.Contains(strings.Join(r.Warnings, " "), "port Rust manage calls") {
		t.Fatal("unresolved Arc constructor was accepted")
	}
}

func TestSharedSetupArc(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use std::sync::{Arc as Share,Mutex};use tauri::{Manager,State};
 #[tauri::command]fn inspect(rows:State<'_,Share<Mutex<Vec<String>>>>){}
 fn main(){tauri::Builder::default().setup(|app|{
   let records=Share::new(Mutex::new(vec!["first".to_owned()]));
   let same=Share::clone(&records);
   if let Some(main)=app.get_webview_window("main"){
      let alias=same.clone();
      app.handle().manage(alias);
   }
   let _=app.manage(records.clone());
   Ok(())
 }).invoke_handler(tauri::generate_handler![inspect]).run(tauri::generate_context!()).unwrap()}
 `)
	for _, expected := range []string{`sharedState1 := tauricmd.NewArc(tauricmd.Mutex[[]string]{Value: []string{"first"}})`, `sharedState2 := sharedState1.Clone()`, `sharedState4 := sharedState2.Clone()`, `gourirt.Manage(app, sharedState4)`, `gourirt.Manage(app, sharedState1.Clone())`} {
		if !strings.Contains(main, expected) {
			t.Errorf("generated setup missing %s: %v", expected, r.Warnings)
		}
	}
	if strings.Count(main, "tauricmd.NewArc(") != 1 {
		t.Error("Arc clones must keep a single allocation")
	}
	vetGenerated(t, r.OutputDir)
}

func TestSharedArcUnresolvedSetup(t *testing.T) {
	for _, stmt := range []string{
		"let a = Arc::new(4i32); let a = Arc::new(8i32); app.manage(a);",
		"let a = Arc::new(4i32); app.manage(other::Arc::clone(&a));",
		"let a = Arc::new(4i32); app.manage(a.clone().into_inner());",
		"let a = Arc::new(4i32); app.manage(Arc::clone(&mut a));",
		`if let Some(main)=app.get_webview_window("main"){let a=Arc::new(3i32);} app.manage(a.clone());`,
		"let a = Arc::new(4i32); let ok = app.manage(a);",
	} {
		r, main := pluginApp(t, setupActionsConfig, "", `use std::sync::Arc;use tauri::Manager;
  fn main(){tauri::Builder::default().setup(|app|{`+stmt+`Ok(())}).run(tauri::generate_context!()).unwrap()}`)
		if strings.Contains(main, "tauricmd.NewArc(") || strings.Contains(main, "gourirt.Manage(app,") || !strings.Contains(strings.Join(r.Warnings, " "), "port Rust manage calls") {
			t.Errorf("unexpected handling of %s: %v", stmt, r.Warnings)
		}
	}
}

func TestEntryArcBindings(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use tauri::Manager;use std::sync::Mutex;
 fn main(){use std::sync::Arc as Share;
 let rows=Share::new(Mutex::new(vec!["first".to_owned()]));
 let copy=Share::clone(&rows);
 tauri::Builder::default().manage(rows.clone()).setup(move |app|{
 let second=copy.clone();
 if let Some(main)=app.get_webview_window("main"){app.manage(Share::clone(&second));}
 Ok(())}).run(tauri::generate_context!()).unwrap()}
 `)
	for _, want := range []string{`entryState1 := tauricmd.NewArc(tauricmd.Mutex[[]string]{Value: []string{"first"}})`, `entryState2 := entryState1.Clone()`, `gourirt.WithState(entryState1.Clone())`, `sharedState1 := entryState2.Clone()`, `gourirt.Manage(app, sharedState1.Clone())`} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %s: %v", want, r.Warnings)
		}
	}
	if strings.Count(main, "tauricmd.NewArc(") != 1 {
		t.Error("duplicated the initial Arc")
	}
	vetGenerated(t, r.OutputDir)
}

func TestEntryArcUntracked(t *testing.T) {
	for _, decl := range []string{
		"let _ = rows.lock().unwrap().push(4i32);",
		"let changed = touch(&rows);",
		"let rows = other::Arc::new(2i32);",
		"let (rows,_) = replace(rows);",
		"let rows = Arc::new(Mutex::new(2i32));",
	} {
		_, main := pluginApp(t, setupActionsConfig, "", `
 use std::sync::{Arc,Mutex};
 fn main(){let rows=Arc::new(Mutex::new(vec![1i32]));`+decl+`
 tauri::Builder::default().manage(rows.clone()).run(tauri::generate_context!()).unwrap()}`)
		if strings.Contains(main, "gourirt.WithState(") || strings.Contains(main, "tauricmd.NewArc(") {
			t.Errorf("stale value for %s", decl)
		}
	}
}
