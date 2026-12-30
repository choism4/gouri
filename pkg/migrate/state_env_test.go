package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedLaunchEnvironment(t *testing.T) {
	r, main := pluginApp(t, setupActionsConfig, "", `
 use tauri::{State, Env as Launch, utils::Env as Settings};
 type Args<'a> = State<'a,Launch>;
 #[tauri::command] fn args(direct:tauri::State<'_,tauri::Env>, via:Args<'_>, settings:State<'_,Settings>, util:State<'_,tauri_utils::Env>){}
 fn main(){tauri::Builder::default().invoke_handler(tauri::generate_handler![args]).run(tauri::generate_context!()).unwrap();}
 `)
	data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "tauricmd.StateFromContext[tauricmd.Env]") != 4 || strings.Count(string(data), "tauricmd.State[tauricmd.Env]") != 4 || strings.Contains(main, "WithState(") {
		t.Fatalf("launch state was treated as application-specific: %v", r.Warnings)
	}
	for _, warning := range r.Warnings {
		if strings.Contains(warning, "port application state") {
			t.Error(warning)
		}
	}
	vetGenerated(t, r.OutputDir)
}

func TestManagedLocalEnvironment(t *testing.T) {
	r, _ := pluginApp(t, setupActionsConfig, "", `
 use tauri::State;
 struct Env { name:String }
 #[tauri::command] fn info(custom:State<'_,Env>,launch:State<'_,tauri::Env>){}
 fn main(){tauri::Builder::default().manage(Env{name:"work".into()}).invoke_handler(tauri::generate_handler![info]).run(tauri::generate_context!()).unwrap();}
 `)
	data, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "stateCustom tauricmd.State[ManagedEnv]") || !strings.Contains(string(data), "stateLaunch tauricmd.State[tauricmd.Env]") {
		t.Fatalf("command types for app and Tauri environments: %v", r.Warnings)
	}
	vetGenerated(t, r.OutputDir)
}
