package migrate

import "testing"

func TestUniqueSetBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 use std::collections::HashSet as Labels;
 use indexmap::IndexSet as Items;
 type Id=u16;
 #[tauri::command] fn ids(value: Labels<Id>)->Labels<Id>{value}
 #[tauri::command] fn colors(value: Vec<Items<u8>>)->Vec<Items<u8>>{value}
 #[tauri::command] fn tags(value: Option<indexmap::IndexSet<char>>)->Option<indexmap::IndexSet<char>>{value}
 #[tauri::command] fn hosts(value: std::collections::HashSet<std::net::IpAddr>)->std::collections::HashSet<std::net::IpAddr>{value}
 #[tauri::command] fn ordinary(value: Vec<String>)->Vec<String>{value}
 `, false)
	if len(scan.Commands) != 5 {
		t.Fatal(scan.Commands, scan.Warnings)
	}
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	if !plan.useSequenceTypes() {
		t.Fatal("missing tauricmd import")
	}
	for _, cmd := range plan.commands {
		spec := map[string][2]string{
			"ids":      {"tauricmd.HashSet[Id]", "u16"},
			"colors":   {"[]tauricmd.IndexSet[byte]", "u8"},
			"tags":     {"*tauricmd.IndexSet[string]", "char"},
			"hosts":    {"tauricmd.HashSet[tauricmd.IPAddress]", "IpAddr"},
			"ordinary": {"[]string", ""},
		}[cmd.Name]
		p := cmd.Params[0]
		if hint := plan.scalarHint(p.RustType, p.GoType); cmd.GoReturn != spec[0] || p.GoType != spec[0] || hint != spec[1] {
			t.Errorf("%s: %s %s -> %s (%q), want %s (%q)", cmd.Name, p.RustType, p.GoType, cmd.GoReturn, hint, spec[0], spec[1])
		}
	}
	if got := plan.appWireType("HashSet<Row>", "[]Row"); got != "[]Row" {
		t.Error(got)
	}
}

func TestPathSetBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
 use std::collections::BTreeSet as Paths;
 type Location=std::path::PathBuf;
 #[tauri::command] fn files(value: Paths<Location>)->Paths<Location>{value}
 #[tauri::command] fn hash(value: std::collections::HashSet<Location>){}
 #[tauri::command] fn index(value: Vec<indexmap::IndexSet<std::path::PathBuf>>){}
 #[tauri::command] fn plain(value: Vec<std::path::PathBuf>){}
 `, false)
	if len(scan.Commands) != 4 {
		t.Fatal(scan.Commands, scan.Warnings)
	}
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	plan.useSequenceTypes()
	for _, c := range plan.commands {
		want := map[string]string{"files": "tauricmd.BTreeSet[tauricmd.PathBuf]", "hash": "tauricmd.HashSet[tauricmd.PathBuf]", "index": "[]tauricmd.IndexSet[tauricmd.PathBuf]", "plain": "[]string"}[c.Name]
		p := c.Params[0]
		if hint := plan.scalarHint(p.RustType, p.GoType); p.GoType != want || hint != "PathBuf" {
			t.Errorf("%s: %s (%s), want %s (PathBuf)", c.Name, p.GoType, hint, want)
		}
	}
}
