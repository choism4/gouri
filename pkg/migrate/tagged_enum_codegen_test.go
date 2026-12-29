package migrate

import (
	"strings"
	"testing"
)

func TestAppEnumPayloads(t *testing.T) {
	scan := ParseRustSourceWithOptions("lib.rs", `
		mod source {
			#[derive(serde::Serialize,serde::Deserialize)]
			pub struct Entry { pub label: String }
		}
		use source::Entry as Local;
		#[derive(serde::Deserialize)] struct EditReset {n:i8}
		#[derive(serde::Serialize,serde::Deserialize,Default)]
		#[serde(tag="kind",content="payload",rename_all="camelCase",rename_all_fields="camelCase")]
		enum Edit {
			#[default] Reset,
			#[serde(alias="entry")] SetEntry(Local),
			#[serde(rename_all="kebab-case")] MoveTo { x_axis:i8, y_axis: Option<i8> },
			Resize { first_axis: u8, #[serde(default="dimension")] second_axis: u8 },
			Preview(Vec<u8>, (u16,bool)),
		}
		fn dimension()->u8{42}
		#[derive(serde::Deserialize)] struct Batch{#[serde(default)] initial:Edit}
		#[tauri::command] fn update(value:Edit)->Edit { value }
	`, false)
	if len(scan.Enums) != 1 || scan.Enums[0].Tagged == nil {
		t.Fatalf("%+v", scan.Enums)
	}
	l := scan.Enums[0].Tagged
	if l.Tag != "kind" || l.Content != "payload" || len(l.Variants) != 5 {
		t.Fatalf("%+v", l)
	}
	v := l.Variants
	if v[0].Payload != nil || v[1].Payload.Fields[0].GoType != "Entry" || v[2].Payload.Fields[0].JSONName != "x-axis" ||
		v[3].Payload.Fields[0].JSONName != "firstAxis" || v[3].Payload.Fields[1].DefaultJSON != "42" {
		t.Fatalf("%+v", v)
	}
	for _, s := range scan.Structs {
		if s.Name == "Batch" && s.Fields[0].DefaultJSON != `{"kind":"reset"}` {
			t.Fatalf("unit default: %+v", s)
		}
	}
	src, _, err := generateBackendGoWithFallback("main", scan.Structs, scan.Enums, nil, scan.Commands, false, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"type EditReset2 struct", "type EditSetEntry struct", "Value Entry", `variant.Struct("MoveTo", fields...)`, `variant.Tuple("Preview", fields...)`, "tauricmd.Bytes", "MigratedTuple1"} {
		if !strings.Contains(string(src), term) {
			t.Errorf("missing %q", term)
		}
	}
	if v[4].Payload.Fields[0].GoType != "[]byte" || v[1].goName != "" {
		t.Error("the original scan was modified")
	}
	legacy, _, err := GenerateBackendGoWithTypes("lib", scan.Structs, scan.Enums, nil, scan.Commands)
	if err != nil || !strings.Contains(string(legacy), "type Edit = any") || strings.Contains(string(legacy), "tauricmd.") {
		t.Errorf("package generation changed: %v", err)
	}
}

func TestTaggedVariantsAndUnsupportedLayouts(t *testing.T) {
	s := ParseRustSourceWithOptions("lib.rs", `
		#[derive(Deserialize)]
		#[serde(tag="kind")] enum Tab { Home,Files,#[serde(other)] Other }
		#[derive(Serialize,Deserialize)] enum Custom { #[serde(serialize_with="my_fn")] Text(String) }
		#[derive(Deserialize)] #[serde(untagged)] enum Unmarked { A(String), B(u8) }
		mod a { #[derive(Deserialize)] pub enum Duplicate { Text(String) } }
		mod b { #[derive(Deserialize)] pub enum Duplicate { Flag(bool) } }
	`, false)
	if len(s.Enums) != 4 {
		t.Fatalf("%+v", s.Enums)
	}
	for _, e := range s.Enums {
		if (e.Name == "Tab" || e.Name == "Unmarked") != (e.Tagged != nil) {
			t.Errorf("%s tagged = %+v", e.Name, e.Tagged)
		}
	}
	src, _, err := generateBackendGoWithFallback("main", s.Structs, s.Enums, nil, nil, false, true)
	if err != nil || !strings.Contains(string(src), "tauricmd.Enum{") || !strings.Contains(string(src), ".UntaggedValue(data)") || !strings.Contains(string(src), "UnmarshalTauriValue(data tauricmd.Value)") {
		t.Errorf("%v\n%s", err, src)
	}
}

func TestUntaggedVariantOrderAndDefaults(t *testing.T) {
	scan := ParseRustSourceWithOptions("lib.rs", `
	    #[derive(Deserialize,Default)] #[serde(untagged,rename="Wire")]
	    enum Draft { Named {text:String}, Value(String), #[default] None }
	    #[derive(Deserialize)] #[serde(tag="event")]
	    enum Action { Save {name:String}, #[serde(untagged)] Legacy(String), #[serde(untagged)] Missing }
	    #[derive(Deserialize)] struct Page { #[serde(default)] draft:Draft }
	    #[tauri::command] fn save(page:Page,action:Action){}
	`, false)
	if len(scan.Enums) != 2 || len(scan.Structs) != 1 || scan.Structs[0].Fields[0].DefaultJSON != "null" {
		t.Fatalf("missing unit default: %+v", scan.Structs)
	}
	for _, e := range scan.Enums {
		if e.Tagged == nil || len(e.Tagged.Variants) != 3 {
			t.Fatalf("%+v", e)
		}
		for i, v := range e.Tagged.Variants {
			if v.Untagged != (i > 0 || e.Name == "Draft") {
				t.Errorf("%s.%s untagged=%v", e.Name, v.RustName, v.Untagged)
			}
		}
	}
	src, _, err := generateBackendGoWithFallback("main", scan.Structs, scan.Enums, nil, scan.Commands, false, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range [][]string{
		{"var next DraftNamed", "var next DraftValue", "var next DraftNone", "data did not match any variant of untagged enum Draft"},
		{"dst.decodeTagged(data)", "var next ActionLegacy", "var next ActionMissing"},
	} {
		rest := string(src)
		for _, marker := range order {
			var ok bool
			if _, rest, ok = strings.Cut(rest, marker); !ok {
				t.Fatalf("missing or out of order: %q", marker)
			}
		}
	}
}
