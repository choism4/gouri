package migrate

import "testing"

func TestBTreeMapBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("lib.rs", `
 use std::collections::BTreeMap as Ordered;
 use std::path::PathBuf as File;
 type Code=i16;
 #[tauri::command] fn files(input: Ordered<File,Vec<u8>>){}
 #[tauri::command] fn keys(input: Ordered<Code,String>){}
 #[tauri::command] fn nested(input: indexmap::IndexMap<String,Ordered<i8,Vec<u16>>>){}
 #[tauri::command] fn lookup(input: indexmap::IndexMap<File,bool>){}
 #[tauri::command] fn other(input: std::collections::HashMap<File,u16>){}
 #[tauri::command] fn plain(input: Ordered<String,u16>){}
 `, false)
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	want := map[string][2]string{
		"files":  {"tauricmd.BTreeMap[tauricmd.PathBuf,tauricmd.Bytes]", "PathBuf:"},
		"keys":   {"tauricmd.BTreeMap[Code,string]", "i16:"},
		"nested": {"tauricmd.IndexMap[string,tauricmd.BTreeMap[int,[]uint]]", ":i8:u16"},
		"lookup": {"tauricmd.IndexMap[tauricmd.PathBuf,bool]", "PathBuf:"},
		"other":  {"map[string]uint", "PathBuf:u16"},
		"plain":  {"map[string]uint", "u16"},
	}
	if len(plan.commands) != len(want) || !plan.useSequenceTypes() {
		t.Fatal(plan.commands, scan.Warnings)
	}
	for _, cmd := range plan.commands {
		arg := cmd.Params[0]
		got := [2]string{arg.GoType, plan.scalarHint(arg.RustType, arg.GoType)}
		if got != want[cmd.Name] {
			t.Errorf("%s: got %q, want %q", cmd.Name, got, want[cmd.Name])
		}
	}
}
