package migrate

import (
	"os"
	"path/filepath"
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

func TestGenericDefaultsAndConstLengths(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
        mod types {
            #[derive(Serialize,Deserialize)] pub struct Item { name: String }
            use self::Item as Local;
            #[derive(Serialize,Deserialize)] pub struct Bucket<T = Local> { item: T }
            #[derive(Serialize,Deserialize)] pub struct Pair<A: Clone, B = Option<A>> { left: A, right: B }
            #[derive(Serialize,Deserialize)] pub struct Buffer<T = u8, const N: usize = 3>
              where [T; N]: serde::Serialize + serde::de::DeserializeOwned,
                    T: Clone + Into<u32>
            { bytes: [T; N] }
        }
        use types::*;
        #[tauri::command] fn bucket(value: Bucket)->Bucket<Item>{value}
        #[tauri::command] fn pair(value: Pair<u16>)->Pair<u16,Option<u16>>{value}
        #[tauri::command] fn small(value: Buffer)->Buffer<u8,3>{value}
        #[tauri::command] fn large(value: Buffer<u16,4>)->Buffer<u16,4>{value}
    `, false)
	if len(scan.Commands) != 4 {
		t.Fatal(scan.Commands, scan.Warnings)
	}
	records := map[string]RustStruct{}
	for _, v := range scan.Structs {
		records[v.Name] = v
	}
	for _, c := range scan.Commands {
		if c.Params[0].GoType != c.GoReturn {
			t.Errorf("%s: argument %s, result %s", c.Name, c.Params[0].GoType, c.GoReturn)
		}
		s := records[c.GoReturn]
		switch c.Name {
		case "bucket":
			if len(s.Fields) != 1 || s.Fields[0].GoType != "Item" {
				t.Errorf("bucket: %+v", s.Fields)
			}
		case "pair":
			if len(s.Fields) != 2 || s.Fields[1].RustType != "Option<u16>" || s.Fields[1].GoType != "*uint" {
				t.Errorf("pair: %+v", s.Fields)
			}
		default:
			want := map[string]string{"small": "[3]byte", "large": "[4]uint"}[c.Name]
			if len(s.Fields) != 1 || (&normalizedCodegenPlan{}).appWireType(s.Fields[0].RustType, s.Fields[0].GoType) != want {
				t.Errorf("%s: %+v, want %s", c.Name, s.Fields, want)
			}
		}
	}
}

func TestGenericTypeAliases(t *testing.T) {
	scan := ParseRustSourceWithOptions("src/lib.rs", `
        mod data {
            #[derive(Serialize,Deserialize)] pub struct Record<T>{ value: T }
            pub type Items<T> = Vec<T>;
            pub type Revisions<T> = Items<Record<T>>;
            pub type Pair<T, const N: usize = 2> = [T; N];
            pub type Fallible<T> = Result<T, String>;
        }
        use data::{Items as Steps, Revisions as Changes};
        #[tauri::command] fn numbers(value: Steps<u8>)->data::Items<u8> {value}
        #[tauri::command] fn letters(value: Steps<char>)->Steps<char> {value}
        #[tauri::command] fn restore(value: Changes<i16>)->data::Fallible<data::Revisions<i16>> {Ok(value)}
        #[tauri::command] fn pair(value:data::Pair<u16>)->data::Pair<u16, 2> {value}
    `, false)
	if len(scan.Commands) != 4 {
		t.Fatal(scan.Commands, scan.Warnings)
	}
	plan := normalizeCodegenInputs(scan.Structs, scan.Enums, scan.TypeAliases, scan.Commands, true)
	plan.useSequenceTypes()
	aliases := map[string]string{}
	for _, a := range plan.typeAliases {
		aliases[a.Name] = a.GoTarget
	}
	for _, cmd := range plan.commands {
		if cmd.Params[0].GoType != cmd.GoReturn || cmd.ReturnsResult != (cmd.Name == "restore") {
			t.Errorf("%s: %s -> %s, result %t", cmd.Name, cmd.Params[0].GoType, cmd.GoReturn, cmd.ReturnsResult)
		}
		typ := cmd.GoReturn
		for i := 0; i < len(aliases) && aliases[typ] != ""; i++ {
			typ = aliases[typ]
		}
		want := map[string]string{"numbers": "tauricmd.Bytes", "letters": "[]string", "restore": "[]RecordI16", "pair": "[2]uint"}[cmd.Name]
		if typ != want {
			t.Errorf("%s: %s, want %s", cmd.Name, typ, want)
		}
		if cmd.Name == "letters" && plan.scalarHint(cmd.Params[0].RustType, cmd.Params[0].GoType) != "char" {
			t.Error("char hint lost")
		}
	}
}

func TestGenericEnumArguments(t *testing.T) {
	scan := ParseRustSourceWithOptions("lib.rs", `
        mod lib {
            #[derive(Deserialize)] pub struct Data<T>{ item:T }
            #[derive(Deserialize)] #[serde(tag="kind",content="value")]
            pub enum Message<T, E=String> {
                Empty,
                One(T),
                Many(Vec<Data<T>>,Option<T>),
                Error{reason:E},
            }
            #[derive(Deserialize)]
            pub enum Tree<T>{ Leaf(T), Branch(Vec<Tree<T>>) }
        }
        use lib::Message as Response;
        #[tauri::command] fn fetch(value:Response<u8>)->lib::Message<u8,String>{value}
        #[tauri::command] fn next(value:Response<String,u16>)->Response<String,u16>{value}
        #[tauri::command] fn tree(value:lib::Tree<char>)->lib::Tree<char>{value}
    `, false)
	if len(scan.Commands) != 3 {
		t.Fatal(scan.Commands, scan.Warnings)
	}
	enums := map[string]RustEnum{}
	for _, decl := range scan.Enums {
		enums[decl.Name] = decl
	}
	for _, cmd := range scan.Commands {
		t.Run(cmd.Name, func(t *testing.T) {
			decl := enums[cmd.GoReturn]
			if cmd.Params[0].GoType != cmd.GoReturn || decl.Tagged == nil {
				t.Fatalf("input %s, output %s, tagged %v", cmd.Params[0].GoType, cmd.GoReturn, decl.Tagged)
			}
			v := decl.Tagged.Variants
			if cmd.Name == "tree" {
				if v[0].Payload.Fields[0].RustType != "char" || v[1].Payload.Fields[0].GoType != "[]"+decl.Name {
					t.Errorf("%+v %+v", v[0].Payload.Fields, v[1].Payload.Fields)
				}
				return
			}
			if decl.RustName != "Message" || len(v) != 4 || v[0].Payload != nil {
				t.Fatal(decl)
			}
			got := []string{v[1].Payload.Fields[0].RustType, v[2].Payload.Fields[0].GoType, v[2].Payload.Fields[1].GoType, v[3].Payload.Fields[0].RustType}
			want := []string{"u8", "[]DataU8", "*uint", "String"}
			if cmd.Name == "next" {
				want = []string{"String", "[]DataString", "*string", "u16"}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%v want %v", got, want)
			}
		})
	}
}

func TestScopedEnumAndAliasTypes(t *testing.T) {
	scan := ParseRustSourceWithOptions("lib.rs", `
        mod one{
            pub type Code=u8;
            #[derive(Deserialize)] pub enum State {Idle,Active}
            #[derive(Deserialize)] pub struct Row{ code:Code, state:State }
        }
        mod two{
            pub type Code=i16;
            #[derive(Deserialize)] pub enum State {Waiting(Code)}
            #[derive(Deserialize)] pub struct Row{ code:Code, state:State }
        }
        mod kinds {
            pub use super::one::Code as Left;
            pub use super::two::{Code as Right,State as Progress};
        }
        use kinds::*;
        #[tauri::command] fn left(value:Left)->one::Code{value}
        #[tauri::command] fn right(value:Right)->two::Code{value}
        #[tauri::command] fn state(value:Progress)->two::State{value}
        #[tauri::command] fn rows(value:two::Row)->two::Row{value}
    `, false)
	if len(scan.Commands) != 4 || len(scan.Enums) != 2 || len(scan.TypeAliases) != 2 {
		t.Fatal(scan.Commands, scan.Enums, scan.TypeAliases, scan.Warnings)
	}
	cmds := map[string]string{}
	for _, c := range scan.Commands {
		if len(c.Params) != 1 || c.GoReturn != c.Params[0].GoType {
			t.Fatalf("%+v", c)
		}
		cmds[c.Name] = c.GoReturn
	}
	aliases := map[string]string{}
	for _, a := range scan.TypeAliases {
		aliases[a.Name] = a.RustTarget
	}
	if aliases[cmds["left"]] != "u8" || aliases[cmds["right"]] != "i16" {
		t.Fatal(cmds, aliases)
	}
	for _, e := range scan.Enums {
		if e.Name == cmds["state"] && (e.Tagged == nil || e.Tagged.Variants[0].Payload.Fields[0].GoType != cmds["right"]) {
			t.Fatalf("%+v", e)
		}
	}
	for _, s := range scan.Structs {
		if s.Name == cmds["rows"] && (s.Fields[0].GoType != cmds["right"] || s.Fields[1].GoType != cmds["state"]) {
			t.Fatalf("%+v", s.Fields)
		}
	}
}

func TestOnlyConcreteGenericsInBackend(t *testing.T) {
	_, _, warnings, out := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json": conf2(""),
		"src-tauri/src/main.rs": `
        #[derive(Deserialize,Serialize)] struct Envelope<T> { body:T }
        #[derive(Deserialize,Serialize)] enum Reply<T> { One(T), All(Vec<T>) }
        type Batch<T>=Vec<Envelope<T>>;
        type Fallible<T>=Result<T,String>;
        #[tauri::command] fn read(value:Reply<Batch<u16>>)->Fallible<Batch<u16>>{todo!()}
        fn main(){tauri::Builder::default().invoke_handler(tauri::generate_handler![read]);}`,
	})
	b, err := os.ReadFile(filepath.Join(out, "backend_migrated.go"))
	if err != nil {
		t.Fatal(err)
	}
	code := string(b)
	for _, s := range []string{"type T = any", "type Result = any", "type Batch =", "type Envelope struct", "type Reply struct"} {
		if strings.Contains(code, s) {
			t.Errorf("unexpected %s", s)
		}
	}
	for _, s := range []string{"type EnvelopeU16 struct", "type BatchU16 = []EnvelopeU16", "type ReplyBatchU16 struct"} {
		if !strings.Contains(code, s) {
			t.Errorf("missing %s", s)
		}
	}
	if strings.Contains(warnings, "unresolved Rust type") {
		t.Error(warnings)
	}
}
