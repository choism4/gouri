package migrate

import "testing"

func TestCommandImports(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		want      bool
	}{
		{"direct", "use tauri::command; #[command] fn start() {}", true},
		{"late", "#[command] fn start() {} use tauri::command;", true},
		{"alias", "use tauri::{AppHandle, command as invoke}; #[invoke] fn start() {}", true},
		{"unrelated", "use clap::command; #[command] fn start() {}", false},
		{"renamed", "use tauri::command as invoke; #[command] fn start() {}", false},
		{"comment", "// use tauri::command;\n#[command] fn start() {}", false},
		{"test", "#[cfg(test)] use tauri::command; #[command] fn start() {}", false},
		{"local", "fn helper(){ use tauri::command; } #[command] fn start() {}", false},
		{"child", "mod inner { use tauri::command; } #[command] fn start() {}", false},
		{"parent", "use tauri::command; mod inner { #[command] fn start() {} }", false},
		{"nested", "mod inner { use tauri::command; #[command] fn start() {} }", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, cmds := ParseRustSource("lib.rs", tt.src)
			if (len(cmds) == 1) != tt.want || len(cmds) > 1 {
				t.Fatalf("got %v, want command %t", cmds, tt.want)
			}
		})
	}
	_, cmds := ParseRustSource("lib.rs", `use tauri::{AppHandle,
		command, Manager};
		#[command(rename_all = "snake_case")]
		pub async fn save(app: AppHandle, file_name: String) {}`)
	if len(cmds) != 1 || !cmds[0].IsAsync || len(cmds[0].Params) != 1 || cmds[0].Params[0].JSONName != "file_name" || len(cmds[0].InjectedParams) != 1 || cmds[0].Line != 4 {
		t.Fatalf("grouped import: %+v", cmds)
	}
}
