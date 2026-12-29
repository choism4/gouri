package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandScopeInjection(t *testing.T) {
	report, _ := pluginApp(t, conf2(""), "", `
 use tauri::ipc::{CommandScope as Access, GlobalScope};
 #[derive(serde::Deserialize, serde::Serialize)]
 struct Rule{file:String}
 type Rules = Access<Rule>;
 #[tauri::command]
 fn open(file_id:u32, entries:Rules, defaults:GlobalScope<String>, active:tauri::State<'_,u32>) {}
 mod custom{
    #[derive(serde::Deserialize, serde::Serialize)]
    pub struct CommandScope{pub title:String}
    #[tauri::command]
    pub fn title(value:CommandScope) {}
 }
 fn main(){
   tauri::Builder::default().manage(1u32)
   .invoke_handler(tauri::generate_handler![open,custom::title])
   .run(tauri::generate_context!()).unwrap()
 }`)
	b, err := os.ReadFile(filepath.Join(report.OutputDir, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	last := -1
	for _, want := range []string{`in.Decode("fileId"`, `tauricmd.CommandScopeFromContext[Rule](ctx)`, `tauricmd.GlobalScopeFromContext[string](ctx, "")`, `tauricmd.StateFromContext[uint32](ctx, "active", "open")`, `return nil, backend.Open(ctx, args, scopeEntries, scopeDefaults, stateActive)`, `in.Decode("value"`, `scopeEntries tauricmd.Scope[Rule]`} {
		if pos := strings.Index(s, want); pos < 0 || pos <= last {
			t.Fatalf("missing or out of order %q\n%s", want, s)
		} else {
			last = pos
		}
	}
	if strings.Contains(s, `in.Decode("entries"`) || strings.Contains(s, `in.Decode("defaults"`) {
		t.Error("ACL scopes read from caller payload")
	}
	vetGenerated(t, report.OutputDir)
}
