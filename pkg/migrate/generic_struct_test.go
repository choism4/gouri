package migrate

import (
	"slices"
	"strings"
	"testing"
)

func TestConcreteStructArguments(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
        mod model {
            #[derive(Serialize,Deserialize)] pub struct Pair<Z: Clone, A> { pub first:Z, pub second:A }
            #[derive(Serialize,Deserialize)] pub struct List<T>{ pub rows:Vec<T> }
        }
        use model::{Pair as Entry,List};
        #[derive(Serialize,Deserialize)] struct PairU8String { other:bool }
        type Selected = List<Entry<u8, String>>;
        #[tauri::command] fn one(value:Entry<u8,String>) -> model::Pair<u8,String> {value}
        #[tauri::command] fn two(value:model::Pair<String,Option<u16>>) {}
        #[tauri::command] fn batch(value: Vec<List<Entry<u8, String>>>) -> Selected {todo!()}
    `, false)
	if len(scan.Commands) != 3 || len(scan.TypeAliases) != 1 {
		t.Fatal(scan.Commands, scan.TypeAliases, scan.Warnings)
	}
	decl := map[string]RustStruct{}
	for _, s := range scan.Structs {
		decl[s.Name] = s
	}
	batch, one, two := scan.Commands[0], scan.Commands[1], scan.Commands[2]
	key := one.Params[0].GoType
	if key == two.Params[0].GoType || key == "PairU8String" || key != one.GoReturn {
		t.Fatalf("%+v %+v", one, two)
	}
	check := func(name string, want []string) {
		t.Helper()
		s := decl[name]
		var got []string
		for _, f := range s.Fields {
			got = append(got, f.GoType)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v want %v", name, got, want)
		}
	}
	check("PairU8String", []string{"bool"})
	check(key, []string{"uint", "string"})
	check(two.Params[0].GoType, []string{"string", "*uint"})
	a := scan.TypeAliases[0]
	if batch.Params[0].GoType != "[]"+a.GoTarget || batch.GoReturn != "Selected" {
		t.Errorf("%+v %+v", batch, a)
	}
	check(a.GoTarget, []string{"[]" + key})
	if s := decl[key]; s.SerdeName != "Pair" || len(s.Fields) != 2 || s.Fields[0].RustType != "u8" {
		t.Errorf("%+v", s)
	}
}

func TestGenericRecursion(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
        #[derive(Serialize,Deserialize)] struct Tree<V> { value:V, children:Vec<Tree<V>> }
        #[tauri::command] fn echo(tree: Tree<u16>) -> Tree<u16> {tree}
    `, false)
	if len(scan.Commands) != 1 {
		t.Fatal(scan.Commands)
	}
	c := scan.Commands[0]
	for _, s := range scan.Structs {
		if s.Name != c.GoReturn {
			continue
		}
		if len(s.Fields) != 2 || s.Fields[0].RustType != "u16" || s.Fields[1].GoType != "[]"+s.Name || !strings.HasPrefix(s.Name, "Tree") {
			t.Fatalf("%+v", s)
		}
		return
	}
	t.Fatalf("definition missing for %s", c.GoReturn)
}
