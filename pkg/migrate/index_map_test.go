package migrate

import "testing"

func TestIndexMapBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 use indexmap::IndexMap as Entries;
 type Limit=u16;
 #[tauri::command] fn limits(value: Entries<String,Limit>)->Entries<String,Limit>{value}
 #[tauri::command] fn colors(value: indexmap::IndexMap<String,Vec<u8>>){}
 #[tauri::command] fn docs(value: Option<Entries<i8,indexmap::IndexMap<char,Vec<Limit>>>>){}
 #[tauri::command] fn meta(value: indexmap::IndexMap<String,serde_json::Value>){}
 #[tauri::command] fn rows(value: Vec<Entries<bool, Option<String>>>){}
 #[tauri::command] fn plain(value: std::collections::HashMap<String,u8>){}
 `, false)
	if len(scan.Commands) != 6 {
		t.Fatal(scan.Commands, scan.Warnings)
	}
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	plan.commands[0].preserveOrder = "true"
	if !plan.useSequenceTypes() {
		t.Fatal("missing binding")
	}
	for _, cmd := range plan.commands {
		want := map[string][2]string{
			"limits": {"tauricmd.IndexMap[string,Limit]", "u16"},
			"colors": {"tauricmd.IndexMap[string,tauricmd.Bytes]", ""},
			"docs":   {"*tauricmd.IndexMap[int,tauricmd.IndexMap[string,[]Limit]]", "i8:char:u16"},
			"meta":   {"tauricmd.IndexMap[string,json.RawMessage]", ""},
			"rows":   {"[]tauricmd.IndexMap[bool,*string]", ""},
			"plain":  {"map[string]uint", "u8"},
		}[cmd.Name]
		p := cmd.Params[0]
		if hint := plan.scalarHint(p.RustType, p.GoType); p.GoType != want[0] || hint != want[1] {
			t.Errorf("%s: %s -> %s (%q), want %s (%q)", cmd.Name, p.RustType, p.GoType, hint, want[0], want[1])
		}
	}
}
