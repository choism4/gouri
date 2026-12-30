package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeolocationCommandTypes(t *testing.T) {
	const cargo = `[package]
name="app"
[dependencies]
tauri="2"
tauri-plugin-geolocation="2"
`
	const source = `use tauri_plugin_geolocation::{Position as Fix,Coordinates,WatchEvent as Update,PermissionStatus};
 #[derive(serde::Serialize,serde::Deserialize)]
 struct Position { label:String }
 #[derive(serde::Serialize,serde::Deserialize)]
 struct Query { opts:Option<tauri_plugin_geolocation::PositionOptions>, permissions:Vec<tauri_plugin_geolocation::PermissionType>, status:PermissionStatus }
 #[tauri::command]
 fn inspect(q:Query, fix:Fix, local:Position, coords:Coordinates, state:tauri::plugin::PermissionState)->Update {todo!()}
 fn main(){tauri::Builder::default().plugin(tauri_plugin_geolocation::init()).invoke_handler(tauri::generate_handler![inspect]).run(tauri::generate_context!()).unwrap();}
 `
	r, _ := pluginApp(t, conf2(""), cargo, source)
	raw, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Join(strings.Fields(string(raw)), " ")
	for _, want := range []string{"Fix tauriplugin.LocationPosition", "Local Position", "Label string", "Coords tauriplugin.Coordinates", "State tauriplugin.PermissionState", "Opts *tauriplugin.PositionOptions", "Permissions []tauriplugin.LocationPermission", "Status tauriplugin.LocationPermissionStatus", "(tauriplugin.WatchEvent, error)"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in command: %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}
