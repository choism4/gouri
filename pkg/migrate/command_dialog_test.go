package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDialogCommandTypes(t *testing.T) {
	for _, tc := range []struct {
		name, def string
		want      []string
	}{
		{"command", `#[tauri::command] fn inspect(v:R,b:Vec<B>,mode:tauri_plugin_dialog::PickerMode)->K{todo!()}`, []string{"V tauriplugin.MessageDialogResult", "B []tauriplugin.MessageDialogButtons", "Mode tauriplugin.PickerMode", "(tauriplugin.MessageDialogKind, error)"}},
		{"reply", `#[tauri::command] fn inspect()->tauri_plugin_dialog::MessageDialogButtons{todo!()}`, []string{"(tauriplugin.MessageDialogButtons, error)"}},
		{"argument", `#[tauri::command] fn inspect(v:K){todo!()}`, []string{"V tauriplugin.MessageDialogKind"}},
		{"record", `#[derive(serde::Serialize,serde::Deserialize)] struct Record {level:K, answer:Option<R>, mode:tauri_plugin_dialog::FileAccessMode} #[tauri::command] fn inspect(v:Record)->Record{v}`, []string{"Level tauriplugin.MessageDialogKind", "Answer *tauriplugin.MessageDialogResult", "Mode tauriplugin.FileAccessMode"}},
		{"local", `#[derive(serde::Serialize,serde::Deserialize)] struct MessageDialogKind {label:String} #[tauri::command] fn inspect(v:MessageDialogKind)->MessageDialogKind{v}`, []string{"V MessageDialogKind", "Label string"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := pluginApp(t, conf2(""), dialogCargo, `use tauri_plugin_dialog::{MessageDialogKind as K,MessageDialogButtons as B,MessageDialogResult as R};`+tc.def+`fn main(){tauri::Builder::default().plugin(tauri_plugin_dialog::init()).invoke_handler(tauri::generate_handler![inspect]).run(tauri::generate_context!()).unwrap();}`)
			raw, err := os.ReadFile(filepath.Join(r.OutputDir, "backend_migrated.go"))
			if err != nil {
				t.Fatal(err)
			}
			body := strings.Join(strings.Fields(string(raw)), " ")
			for _, want := range tc.want {
				if !strings.Contains(body, want) {
					t.Fatalf("missing %s in command: %v", want, r.Warnings)
				}
			}
			if tc.name == "local" && strings.Contains(body, "tauriplugin.MessageDialogKind") {
				t.Fatal("misclassified a local type")
			}
			vetGenerated(t, r.OutputDir)
		})
	}
}
