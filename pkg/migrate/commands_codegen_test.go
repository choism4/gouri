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
