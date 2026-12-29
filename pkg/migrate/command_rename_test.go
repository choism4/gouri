package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// generate_handler! names the Rust function. tauri-macros matches the
// invocation on the renamed string and applies rename_all to the arguments.
func TestGeneratedRenamedCommands(t *testing.T) {
	report, _ := pluginApp(t, `{"identifier":"com.example.renamed"}`, "", `
        use tauri::command as invoke;
        #[invoke(rename_all = "snake_case", rename="open-item")]
        fn open_record(item_id:u32) -> u32 {item_id}
        #[invoke(rename=r##"한글 "quoted" 100%"##)]
        fn display() {}
        #[invoke] fn hidden() {}
        fn run(){app.invoke_handler(tauri::generate_handler![open_record,display]);}
    `)
	if len(report.Commands) != 2 || report.Commands[0].Name != "open-item" || report.Commands[0].GoMethodName != "OpenRecord" || report.Commands[0].Params[0].JSONName != "item_id" || report.Commands[1].Name != `한글 "quoted" 100%` {
		t.Fatalf("commands: %+v", report.Commands)
	}
	p := filepath.Join(report.OutputDir, "backend_migrated.go")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(data), `var zero uint
	return zero, fmt.Errorf("not implemented: open-item")`, `return args.ItemID,nil`, 1)
	if body == string(data) {
		t.Fatal("no implementation placeholder for open-item")
	}
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	const probe = `package main

import (
    "context"
    "strings"
    "testing"
    "github.com/choism4/gouri/pkg/core"
    "github.com/choism4/gouri/pkg/ipc"
)
func TestWire(t *testing.T) {
    r:=ipc.NewRouter()
    if err:=RegisterMigratedCommands(r,&MigratedBackend{});err!=nil{t.Fatal(err)}
    if r.Has("hidden") || r.Has("open_record"){t.Fatal("unexpected binding")}
    resp:=r.Handle(context.Background(),core.InvokeRequest{Cmd:"open-item",Args:[]byte("{\"item_id\":37}")})
    if !resp.OK||resp.Data!=uint(37){t.Fatalf("open-item: %+v",resp)}
    name:="한글 \"quoted\" 100%"
    resp=r.Handle(context.Background(),core.InvokeRequest{Cmd:name,Args:[]byte("{}")})
    if resp.OK||!strings.Contains(resp.Error,"not implemented: "+name){t.Fatalf("display: %+v",resp)}
}
`
	if err := os.WriteFile(filepath.Join(report.OutputDir, "wire_test.go"), []byte(probe), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-mod=mod", "-run", "^TestWire$", ".")
	cmd.Dir = report.OutputDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
