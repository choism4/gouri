package migrate

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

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

// Tauri dispatches a plain fn on the event loop, unless its attribute
// requests async execution. The exported name controls the binding.
func TestMigratedCommandThreads(t *testing.T) {
	_, cmds := ParseRustSource("lib.rs", `
use tauri::command as invoke;
#[tauri::command] fn plain() {}
#[invoke(rename = "renamed")] fn alternate() {}
#[tauri::command] async fn worker() {}
#[invoke(async, rename = "inPool")] fn deferred() {}
#[tauri::command(rename_all = "snake_case", async)] pub fn slow() {}
`)
	want := map[string]bool{"plain": false, "renamed": false, "worker": true, "inPool": true, "slow": true}
	if len(cmds) != len(want) {
		t.Fatalf("commands: %v", cmds)
	}
	for _, cmd := range cmds {
		if async, ok := want[cmd.Name]; !ok || async != cmd.IsAsync {
			t.Errorf("%q async=%t", cmd.Name, cmd.IsAsync)
		}
	}
	got, err := generateMainGo(core.Config{}, nil, pluginCode{}, cmds)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `gourirt.WithMainThreadCommands("plain", "renamed")`) {
		t.Fatal("main thread commands do not match Tauri")
	}
}
