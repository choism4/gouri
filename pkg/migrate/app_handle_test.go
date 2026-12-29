package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedAppHandle(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"org.example.store"}`, "", `
#[tauri::command]
fn read_store(app: tauri::AppHandle, path: String) -> String { path }
`)
	if !strings.Contains(main, "backend.app = app") {
		t.Fatal("the router has no application handle")
	}
	file := filepath.Join(report.OutputDir, "backend_migrated.go")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Use b.app for the injected AppHandle app") {
		t.Fatal("AppHandle was not injected")
	}
	source := strings.Replace(string(data), `return zero, fmt.Errorf("not implemented: read_store")`, `if b.app == nil {return zero, fmt.Errorf("missing app")};return args.Path,nil`, 1)
	if err := os.WriteFile(file, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	// The direct core.App registration and the generated router both carry
	// the host application. The page only supplies the path.
	const test = `package main

import (
	"context"
	"testing"
	"github.com/choism4/gouri/pkg/core"
)

type handlerApp struct {
	core.App
	handle core.InvokeHandler
}

func (a *handlerApp) Bind(command string, handler core.InvokeHandler) {
	if command=="read_store" {a.handle=handler}
}

func TestHandle(t *testing.T) {
	app:=new(handlerApp)
	backend:=new(MigratedBackend)
	if err:=RegisterMigratedCommands(app,backend);err!=nil {t.Fatal(err)}
	if backend.app!=app || app.handle==nil {t.Fatal("wrong host")}
	for _,payload:= range []string{"{\"path\":\"prefs\"}", "{\"path\":\"prefs\",\"app\":\"other\"}"} {
		got,err:=app.handle(context.Background(),[]byte(payload))
		if got!="prefs" || err!=nil || backend.app!=app {t.Fatal(got,err)}
	}
}
`
	if err := os.WriteFile(filepath.Join(report.OutputDir, "handle_test.go"), []byte(test), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-mod=mod", "-run", "^TestHandle$", ".")
	cmd.Dir = report.OutputDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
