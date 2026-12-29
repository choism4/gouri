package migrate

import (
	"strings"
	"testing"
)

func TestBindAppTuples(t *testing.T) {
	res := ParseRustSourceWithOptions("lib.rs", `
		#[derive(serde::Serialize)] struct MigratedTuple1 { id: u64 }
		mod a { #[derive(serde::Serialize,serde::Deserialize)] pub struct Item { pub title: String } }
		mod b { #[derive(serde::Serialize,serde::Deserialize)] pub struct Item { pub number: i8 } }
		use a::Item as First;
		use b::Item as Second;
		type Entry = (First, Second, Option<u16>);
		#[tauri::command]
		fn echo(value: Vec<(First,Second,Option<u16>)>)->Result<Vec<Entry>,String>{}
		#[tauri::command]
		fn singleton(value: (i8,)) -> (i8,) {}
		#[tauri::command]
		fn index(value: (u16,i8)) -> (u16,i16) {}
	`, false)
	plan := normalizeCodegenInputs(res.Structs, res.Enums, res.TypeAliases, res.Commands, true)
	if len(plan.unresolved) != 0 || len(plan.typeAliases) != 1 || len(plan.commands) != 3 {
		t.Fatalf("unresolved %v, aliases %v, commands %d", plan.unresolved, plan.typeAliases, len(plan.commands))
	}
	ts := map[string][]RustField{}
	for _, s := range plan.structs {
		if s.tuple {
			ts[s.Name] = s.Fields
		}
	}
	entry := plan.typeAliases[0].GoTarget
	if fields := ts[entry]; entry == "MigratedTuple1" || len(ts) != 4 || len(fields) != 3 || fields[0].GoType == fields[1].GoType || fields[2].GoType != "*uint" {
		t.Fatalf("alias %s tuples %+v", entry, ts)
	}
	for _, cmd := range plan.commands {
		got := cmd.Params[0].GoType
		switch cmd.Name {
		case "echo":
			if got != "[]"+entry || cmd.GoReturn != "[]Entry" {
				t.Errorf("echo %s -> %s", got, cmd.GoReturn)
			}
		case "singleton":
			if len(ts[got]) != 1 || got != cmd.GoReturn {
				t.Errorf("singleton %s -> %s", got, cmd.GoReturn)
			}
		case "index":
			if got == cmd.GoReturn {
				t.Errorf("lost integer widths in %s", got)
			}
		}
	}
	source, _, err := generateBackendGoWithFallback("main", res.Structs, res.Enums, res.TypeAliases, res.Commands, false, true)
	if err != nil || strings.Count(string(source), "tauricmd.DecodeTupleValue(") != 4 {
		t.Fatalf("generated tuple decoders: %v\n%s", err, source)
	}
	if res.TypeAliases[0].GoTarget != "[]any" {
		t.Fatal("mutated source alias")
	}
}

func TestTupleWithoutCommands(t *testing.T) {
	res := ParseRustSourceWithOptions("lib.rs", "type Pair = (u16, String);", false)
	src, _, err := generateBackendGoWithFallback("main", nil, nil, res.TypeAliases, nil, false, true)
	if err != nil || strings.Contains(string(src), `"encoding/json"`) || !strings.Contains(string(src), "tauricmd.DecodeTupleValue(") {
		t.Fatalf("tuple without handlers: %v\n%s", err, src)
	}
}
