package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A missing property is undefined in JavaScript. A regular Option::None
// reaches a Tauri page as null. Test the generated Go types, not just the
// scanner metadata or a string in the generated source.
func TestGeneratedSerdeFieldPresence(t *testing.T) {
	report, _ := pluginApp(t, `{"identifier":"org.example.settings"}`, "", `
        #[derive(serde::Serialize,serde::Deserialize)]
        #[serde(rename_all="camelCase")]
        struct Settings {
            proxy: Option<String>,
            proxy_rules: Vec<String>,
            #[serde(default, skip_serializing_if = "Option::is_none")]
            filter: Option<Vec<String>>,
            #[serde(skip_serializing_if = "Vec::is_empty")]
            tags: Vec<String>,
            #[serde(skip_serializing_if = "String::is_empty")]
            title: String,
            #[serde(skip_serializing_if = "std::collections::BTreeMap::is_empty")]
            counts: std::collections::BTreeMap<String, i32>,
            #[serde(skip_serializing_if = "std::ops::Not::not")]
            disabled: bool,
            #[serde(skip)]
            local: String,
            #[serde(rename = "skip")]
            skip_label: Option<i32>,
        }

        #[serde_with::skip_serializing_none]
        #[derive(serde::Serialize)]
        struct Sparse {
           hidden: Option<bool>,
           #[serialize_always]
           explicit: Option<i32>,
        }
        #[tauri::command]
        fn get_settings() -> Settings { todo!() }
    `)
	const verify = `package main

import (
    "encoding/json"
    "testing"
    "github.com/choism4/gouri/pkg/ipc"
)

func TestWire(t *testing.T) {
    check := func(v any, want string) {
        t.Helper()
        got,err:=json.Marshal(ipc.NormalizeNilSlices(v))
        if err!=nil || string(got)!=want { t.Errorf("got %s (%v), want %s", got,err,want) }
    }
    check(Settings{Local:"private"}, ` + "`" + `{"proxy":null,"proxyRules":[],"skip":null}` + "`" + `)
    var filters []string
    blank := ""
    check(Settings{Proxy:&blank, Filter:&filters, Tags:[]string{"x"}, Title:"a", Counts:map[string]int{"one":1}, Disabled:true},
       ` + "`" + `{"proxy":"","proxyRules":[],"filter":[],"tags":["x"],"title":"a","counts":{"one":1},"disabled":true,"skip":null}` + "`" + `)
    check(Sparse{}, ` + "`" + `{"explicit":null}` + "`" + `)
    v:=false
    check(Sparse{Hidden:&v}, ` + "`" + `{"hidden":false,"explicit":null}` + "`" + `)
}
`
	if err := os.WriteFile(filepath.Join(report.OutputDir, "wire_test.go"), []byte(verify), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-mod=mod", "-run", "^TestWire$", ".")
	cmd.Dir = report.OutputDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestCustomSkipPredicateWarns(t *testing.T) {
	structs, cmds := ParseRustSource("src/lib.rs", `
        #[derive(Serialize)]
        struct Document {
           #[serde(skip_serializing_if = "custom::is_hidden")]
           visibility: Option<u32>,
        }
    `)
	_, warnings, err := GenerateBackendGoWithTypes("main", structs, nil, nil, cmds)
	if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "Document.Visibility") || !strings.Contains(warnings[0], "custom::is_hidden") {
		t.Fatalf("custom serializer must be flagged for the port: %v %v", warnings, err)
	}
}

func TestStandaloneLiteralKeys(t *testing.T) {
	structs, commands := ParseRustSource("src/lib.rs", `
     #[derive(Serialize, Deserialize)]
     struct Doc {
         #[serde(rename="a,b")]
         author: String,
         #[serde(rename="-",skip_serializing_if="Option::is_none")]
         code: Option<String>,
         #[serde(rename="")]
         visible: bool,
         #[serde(flatten)]
         rest: std::collections::HashMap<String,String>,
     }
 `)
	generated, err := GenerateBackendGo("plain", structs, commands)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "plain.go")
	check := filepath.Join(dir, "plain_test.go")
	if err := os.WriteFile(file, generated, 0644); err != nil {
		t.Fatal(err)
	}
	const source = `package plain
import ("encoding/json"; "testing")
func TestDoc(t *testing.T){
 var v Doc
 if err:=json.Unmarshal([]byte("{\"a,b\":\"a\",\"\":true,\"more\":\"v\"}"),&v);err!=nil{ t.Fatal(err) }
 if v.Author!="a" || !v.Visible || len(v.Rest)!=1 || v.Rest["more"]!="v" {t.Fatalf("%+v",v)}
 out,err:=json.Marshal(v)
 if err!=nil || string(out)!="{\"a,b\":\"a\",\"\":true,\"more\":\"v\"}"{t.Fatal(string(out),err)}
}`
	if err := os.WriteFile(check, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", file, check)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
