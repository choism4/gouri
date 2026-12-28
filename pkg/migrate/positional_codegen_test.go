package migrate

import (
	"strings"
	"testing"
)

func TestPositionalWireTypes(t *testing.T) {
	scan := ParseRustSourceWithOptions("lib.rs", `
		#[derive(serde::Serialize, serde::Deserialize)]
		pub struct Marker;
		#[derive(serde::Serialize, serde::Deserialize)]
		pub struct Empty();
		#[derive(serde::Serialize, serde::Deserialize)]
		pub struct Key(pub(crate) u16);
		#[derive(serde::Serialize, serde::Deserialize)]
		pub struct Label(pub (String, u8));
		#[derive(serde::Serialize, serde::Deserialize)]
		#[serde(transparent)]
		struct Title { #[serde(skip)] cached: bool, value: String }
		#[derive(serde::Serialize, serde::Deserialize)]
		#[serde(rename="Point")]
		struct Cursor(pub i16, pub(super) Option<u16>, #[serde(default)] bool);
		#[tauri::command] fn save(id: Key, label: Label, point: Cursor) -> Marker { Marker }
	`, false)
	want := map[string]string{"Marker": "unit", "Empty": "tuple", "Key": "newtype", "Label": "newtype", "Title": "transparent", "Cursor": "tuple"}
	for _, s := range scan.Structs {
		if s.Shape != want[s.Name] {
			t.Errorf("shape %s = %q", s.Name, s.Shape)
		}
		delete(want, s.Name)
		switch s.Name {
		case "Key", "Label":
			if len(s.Fields) != 1 || s.Fields[0].GoName != "Value" || s.Fields[0].RustType != map[string]string{"Key": "u16", "Label": "(String, u8)"}[s.Name] {
				t.Errorf("%s: %+v", s.Name, s.Fields)
			}
		case "Cursor":
			if len(s.Fields) != 3 || !s.Fields[2].Default || s.Fields[1].RustType != "Option<u16>" || s.SerdeName != "Cursor" {
				t.Errorf("%+v", s)
			}
		}
	}
	if len(want) != 0 || len(scan.Commands) != 1 {
		t.Fatalf("missing %v, commands %v", want, scan.Commands)
	}
	src, _, err := generateBackendGoWithFallback("main", scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, false, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`DecodeUnitStructValue(data, "Marker")`, `DecodeTupleStructValue(data, "Empty"`, `DecodeTupleStructValue(data, "Cursor"`, `ipc.MarshalTauriJSON(src.Value)`, `tauricmd.DecodeTupleValue(data,`} {
		if !strings.Contains(string(src), want) {
			t.Errorf("missing %q in\n%s", want, src)
		}
	}
}

func TestTupleStructTargetShape(t *testing.T) {
	res := ParseRustSourceWithOptions("lib.rs", `
		#[derive(serde::Serialize, serde::Deserialize)]
		struct Placement(pub String, #[cfg(windows)] i16);
	`, false)
	src, _, err := generateBackendGoWithFallback("main", res.Structs, res.Enums, res.TypeAliases, nil, false, true)
	for _, part := range []string{`runtime.GOOS == "windows"`, `DecodeNewtypeValue(data,`, `DecodeTupleStructValue(data, "Placement"`, `ipc.MarshalTauriJSON(src.Item0)`} {
		if err != nil || !strings.Contains(string(src), part) {
			t.Fatalf("missing %s: %v\n%s", part, err, src)
		}
	}
}
