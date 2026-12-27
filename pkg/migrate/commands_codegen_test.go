package migrate

import "testing"

func TestIntegerMapHints(t *testing.T) {
	p := normalizedCodegenPlan{typeAliases: []RustTypeAlias{
		{Name: "Port", RustName: "Port", RustTarget: "u16", GoTarget: "uint"},
		{Name: "Group", RustName: "Group", RustTarget: "BTreeMap<i8,u16>", GoTarget: "map[int]uint"},
	}}
	for _, tt := range []struct{ rust, goType, want string }{
		{"HashMap<String,u16>", "map[string]uint", "u16"},
		{"BTreeMap<Option<u32>,bool>", "map[string]bool", ""},
		{"BTreeMap<i8,String>", "map[int]string", "i8:"},
		{"HashMap<crate::Port,Vec<u8>>", "map[Port]tauricmd.Bytes", "u16:"},
		{"Vec<HashMap<String,Option<Group>>>", "[]map[string]*Group", ":i8:u16"},
		{"BTreeMap<i16,BTreeMap<String,i32>>", "map[int]map[string]int", "i16:i32"},
		{"HashMap<u32,Option<BTreeMap<i8,usize>>>", "map[uint]*map[int]uint", "u32:i8:"},
	} {
		if got := p.integerHint(tt.rust, tt.goType); got != tt.want {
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
