package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFeedbackCommandTypes(t *testing.T) {
	const cargo = `[package]
name="app"
[dependencies]
tauri="2"
tauri-plugin-biometric="2.5.0"
tauri-plugin-haptics="2.4.2"
`
	const source = `use tauri_plugin_haptics::{ImpactFeedbackStyle as Style,NotificationFeedbackType as Notice};
use tauri_plugin_biometric::{BiometryType as Kind,Status as Sensor,CipherResult};
#[derive(serde::Serialize,serde::Deserialize)] struct Status { name:String }
#[derive(serde::Serialize,serde::Deserialize)] struct Request { local:Status,kind:Kind,style:Style,notice:Option<Notice>,reply:CipherResult }
#[tauri::command] fn inspect(value:Request)->Sensor{todo!()}
#[tauri::command] fn options()->tauri_plugin_biometric::AuthOptions{todo!()}
fn main(){tauri::Builder::default().plugin(tauri_plugin_haptics::init()).plugin(tauri_plugin_biometric::init()).invoke_handler(tauri::generate_handler![inspect,options]).run(tauri::generate_context!()).unwrap();}
`
	r, _ := pluginApp(t, conf2(""), cargo, source)
	raw, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Join(strings.Fields(string(raw)), " ")
	for _, want := range []string{"Local Status", "Name string", "Kind tauriplugin.BiometryType", "Style tauriplugin.ImpactFeedbackStyle", "Notice *tauriplugin.NotificationFeedbackType", "Reply tauriplugin.BiometricCipherResult", "(tauriplugin.BiometricStatus, error)", "(tauriplugin.BiometricAuthOptions, error)"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s: %v", want, r.Warnings)
		}
	}
	vetGenerated(t, r.OutputDir)
}
