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
