package migrate

import "testing"

func TestBTreeSetBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
		use std::collections::BTreeSet as Items;
		type Id = u16;
		#[tauri::command] fn ids(value: Items<Id>)->Items<Id> {value}
		#[tauri::command] fn lists(value: Vec<Items<u8>>)->Vec<Items<u8>> {value}
	`, false)
	if len(scan.Commands) != 2 || len(scan.TypeAliases) != 1 {
		t.Fatal(scan.Commands, scan.TypeAliases, scan.Warnings)
	}
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	if !plan.useSequenceTypes() {
		t.Fatal("missing tauricmd import")
	}
	for _, cmd := range plan.commands {
		want := map[string]string{"ids": "tauricmd.BTreeSet[Id]", "lists": "[]tauricmd.BTreeSet[byte]"}[cmd.Name]
		if cmd.GoReturn != want || cmd.Params[0].GoType != want {
			t.Errorf("%s: %s -> %s, want %s", cmd.Name, cmd.Params[0].GoType, cmd.GoReturn, want)
		}
		p := cmd.Params[0]
		if cmd.Name == "ids" && plan.scalarHint(p.RustType, p.GoType) != "u16" {
			t.Fatal(p)
		}
	}
	if got := plan.appWireType("BTreeSet<std::time::Duration>", "[]int64"); got != "[]tauricmd.Duration" {
		t.Error(got)
	}
	if got := plan.appWireType("BTreeSet<Row>", "[]Row"); got != "[]Row" {
		t.Error(got)
	}
}

func TestInteger128Bindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
   use std::collections::{BTreeMap,BTreeSet};
   type Stamp = u128;
   #[tauri::command] fn stamp(value:Stamp)->Stamp {value}
   #[tauri::command] fn offsets(value: BTreeSet<i128>)->BTreeSet<i128> {value}
   #[tauri::command] fn counts(value: BTreeMap<i128,Vec<Option<u128>>>)->Result<BTreeMap<i128,Vec<Option<u128>>>, String> {Ok(value)}
   #[tauri::command] fn ids(value: std::num::NonZeroU128)->std::num::NonZeroU128 {value}
   #[tauri::command] fn large(value: std::num::NonZero<i128>)->std::num::NonZero<i128> {value}
   #[tauri::command] fn raw(value: [std::primitive::u128;2])->[std::primitive::u128;2] {value}
 `, false)
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	if !plan.useSequenceTypes() || len(plan.commands) != 6 || len(plan.typeAliases) != 1 || plan.typeAliases[0].GoTarget != "tauricmd.Uint128" {
		t.Fatal(plan.commands, plan.typeAliases, scan.Warnings)
	}
	for _, cmd := range plan.commands {
		want := map[string]string{
			"stamp": "Stamp", "offsets": "tauricmd.BTreeSet[tauricmd.Int128]",
			"counts": "tauricmd.BTreeMap[tauricmd.Int128,[]*tauricmd.Uint128]",
			"ids":    "tauricmd.Uint128", "large": "tauricmd.Int128", "raw": "[2]tauricmd.Uint128",
		}[cmd.Name]
		p := cmd.Params[0]
		if p.GoType != want || cmd.GoReturn != want {
			t.Errorf("%s: %s -> %s, want %s", cmd.Name, p.GoType, cmd.GoReturn, want)
		}
		hint := map[string]string{"ids": "NonZeroU128", "large": "NonZeroI128"}[cmd.Name]
		if got := plan.scalarHint(p.RustType, p.GoType); got != hint {
			t.Errorf("%s: hint %q, want %q", cmd.Name, got, hint)
		}
	}
}

func TestTimeBindings(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
		use std::time::{Duration as Span, SystemTime as Timestamp};
		type Wait = Span;
		#[tauri::command] fn elapsed(value: Span)->Span { value }
		#[tauri::command] fn clocks(value: Vec<Option<Timestamp>>)->Result<Vec<Option<Timestamp>>,String> { Ok(value) }
		#[tauri::command] fn delay(value: [Wait; 2])->[Wait; 2] {value}
	`, false)
	if len(scan.Commands) != 3 || len(scan.TypeAliases) != 1 {
		t.Fatal(scan.Commands, scan.TypeAliases, scan.Warnings)
	}
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	if !plan.useSequenceTypes() || plan.typeAliases[0].GoTarget != "tauricmd.Duration" {
		t.Fatal(plan.typeAliases)
	}
	for _, cmd := range plan.commands {
		want := map[string]string{"elapsed": "tauricmd.Duration", "clocks": "[]*tauricmd.SystemTime", "delay": "[2]Wait"}[cmd.Name]
		if cmd.GoReturn != want || cmd.Params[0].GoType != want {
			t.Errorf("%s: %s -> %s, want %s", cmd.Name, cmd.Params[0].GoType, cmd.GoReturn, want)
		}
	}
}

func TestNonZeroImports(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
		use std::num::{NonZeroU16 as Count, NonZero as Required};
		#[tauri::command] fn limits(value: Option<Count>, other: Required<i32>) {}
	`, false)
	if len(scan.Commands) != 1 || len(scan.Commands[0].Params) != 2 {
		t.Fatal(scan.Commands, scan.Warnings)
	}
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	for i, tc := range []struct{ raw, goType, hint string }{
		{"Option<Count>", "*uint", "NonZeroU16"}, {"Required<i32>", "int", "NonZeroI32"},
	} {
		p := plan.commands[0].Params[i]
		if got := plan.scalarHint(p.RustType, p.GoType); got != tc.hint || p.GoType != tc.goType || scan.Commands[0].Params[i].RustType != tc.raw {
			t.Errorf("%#v: hint %q, scan %q", p, got, scan.Commands[0].Params[i].RustType)
		}
	}
}

func TestScalarMapHints(t *testing.T) {
	p := normalizedCodegenPlan{typeAliases: []RustTypeAlias{
		{Name: "Letter", RustName: "Letter", RustTarget: "char", GoTarget: "string"},
		{Name: "Port", RustName: "Port", RustTarget: "u16", GoTarget: "uint"},
		{Name: "Group", RustName: "Group", RustTarget: "BTreeMap<i8,u16>", GoTarget: "map[int]uint"},
	}}
	for _, tt := range []struct{ rust, goType, want string }{
		{"[[BTreeMap<i8, [u16; 3]>; 1]; 2]", "[2][1]map[int][3]uint", "i8:u16"},
		{"BTreeMap<core::num::NonZeroU32, Vec<NonZero<i8>>>", "map[uint][]int", "NonZeroU32:NonZeroI8"},
		{"Option<NonZeroIsize>", "*int", "NonZeroIsize"},
		{"Vec<Option<Letter>>", "[]*Letter", "char"},
		{"HashMap<Letter,Vec<char>>", "map[Letter][]string", "char:char"},
		{"BTreeMap<char,String>", "map[string]string", "char:"},
		{"HashMap<String,u16>", "map[string]uint", "u16"},
		{"BTreeMap<Option<u32>,bool>", "map[string]bool", ""},
		{"BTreeMap<i8,String>", "map[int]string", "i8:"},
		{"HashMap<crate::Port,Vec<u8>>", "map[Port]tauricmd.Bytes", "u16:"},
		{"Vec<HashMap<String,Option<Group>>>", "[]map[string]*Group", ":i8:u16"},
		{"BTreeMap<i16,BTreeMap<String,i32>>", "map[int]map[string]int", "i16:i32"},
		{"HashMap<u32,Option<BTreeMap<i8,usize>>>", "map[uint]*map[int]uint", "u32:i8:"},
	} {
		if got := p.scalarHint(tt.rust, tt.goType); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.rust, got, tt.want)
		}
	}
}

func TestApplicationBoolMapKeys(t *testing.T) {
	for _, app := range []bool{true, false} {
		a := []RustTypeAlias{{Name: "Switch", GoTarget: "bool"}, {Name: "Flags", GoTarget: "map[Switch]string"}}
		sanitizeMapKeyTypes(a, nil, nil, app)
		want := "map[string]string"
		if app {
			want = "map[Switch]string"
		}
		if got := a[1].GoTarget; got != want {
			t.Errorf("app=%v: %q, want %q", app, got, want)
		}
	}
}

func TestDistinctCommandNamesSurviveGoCollisions(t *testing.T) {
	var cmds []RustCommand
	for _, c := range []struct{ name, method string }{
		{"editor.lookup", "LookupItem"}, {"viewer.lookup", "LookupItem"},
		{"other", "LookupItem2"}, {"extra", "LookupItem"},
		{"read", "URLFor"}, {"write", "UrlFor"},
		{"read", "AlreadyBound"},
	} {
		cmds = append(cmds, RustCommand{Name: c.name, GoMethodName: c.method})
	}
	for _, app := range []bool{false, true} {
		plan := normalizeCodegenInputs(nil, nil, nil, cmds, app)
		want := map[string]string{
			"editor.lookup": "LookupItem", "viewer.lookup": "LookupItem3", "other": "LookupItem2",
			"extra": "LookupItem4", "read": "URLFor", "write": "UrlFor2",
		}
		for _, cmd := range plan.commands {
			if want[cmd.Name] != cmd.GoMethodName {
				t.Errorf("%s: got %s, want %s", cmd.Name, cmd.GoMethodName, want[cmd.Name])
			}
			delete(want, cmd.Name)
		}
		if len(want) != 0 {
			t.Errorf("missing %v", want)
		}
	}
	if cmds[1].GoMethodName != "LookupItem" {
		t.Fatal("modified input")
	}
}

func TestScanKeepsRenamedCommandsWithSameGoName(t *testing.T) {
	_, cmds := ParseRustSource("lib.rs", `
		#[tauri::command(rename="editor.lookup")] fn lookup_item(text:String) {}
		#[tauri::command(rename="viewer.lookup")] async fn lookupItem(index:u8) {}
		#[tauri::command] fn lookup_item2() {}
	`)
	if len(cmds) != 3 || cmds[0].GoMethodName != "LookupItem" || cmds[1].GoMethodName != "LookupItem2" || cmds[2].GoMethodName != "LookupItem3" || !cmds[2].IsAsync || cmds[2].Name != "viewer.lookup" {
		t.Fatal(cmds)
	}
}

func TestAppArrayType(t *testing.T) {
	for _, tc := range []struct{ rust, typ, want string }{
		{"[[u8; 4]; 2]", "[][]byte", "[2][4]byte"},
		{"[Vec<u8>; 2]", "[][]byte", "[2][]byte"},
		{"Option<[[crate::mod1::Event; 32]; 0]>", "*[][]Event2", "*[0][32]Event2"},
		{"std::collections::HashMap<u16, Box<Vec<[i8; 0x04]>>>", "map[uint][][]int", "map[uint][][4]int"},
		{"Cow<'a, [i8; 010usize]>", "[]int", "[10]int"},
		{"SmallVec<[[u8; 4]; 20]>", "[][]byte", "[][4]byte"},
		{"[u8; SIZE]", "[]byte", "[]byte"},
		{"Vec<[u8; 128]>", "[][]byte", "[][]byte"},
		{"[u8; 2+2]", "[]byte", "[]byte"},
		{"[i8; 4]", "any", "any"},
	} {
		if got := (&normalizedCodegenPlan{}).appWireType(tc.rust, tc.typ); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.rust, got, tc.want)
		}
	}
}
