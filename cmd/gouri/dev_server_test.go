package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeDevFrontend(t *testing.T, dir, build string, tauri bool) {
	t.Helper()
	writeTestFile(t, filepath.Join(dir, "gouri.conf.json"), fmt.Sprintf(`{"productName":"Notes","version":"0.1.0","identifier":"org.example.notes","build":%s,"app":{"tauriWindowDefaults":%t}}`, build, tauri))
	writeTestFile(t, filepath.Join(dir, "dist", "index.html"), "<html><head></head><body>dev-test-page</body></html>")
}

func TestDevServesTauriFrontend(t *testing.T) {
	dir := t.TempDir()
	writeDevFrontend(t, dir, `{"frontendDist":"dist"}`, true)
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module example.org/notes\n\ngo 1.25.0\n")
	writeTestFile(t, filepath.Join(dir, "main.go"), `package main
import("os";"net/http";"fmt";"io")
func main(){
 u:=os.Getenv("GOURI_DEV_URL")
 if u==""{fmt.Println("embedded");return}
 r,err:=http.Get(u)
 if err!=nil{ panic(err) }
 defer r.Body.Close()
 b,err:=io.ReadAll(r.Body)
 if err!=nil{panic(err)}
 fmt.Println(u)
 fmt.Println(string(b))
}`)
	t.Setenv("TAURI_CLI_PORT", "0")
	t.Setenv("GOURI_DEV_URL", "")
	run := func(extra ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if err := RunDev(append([]string{"--dir", dir, "--no-watch"}, extra...), &out, &stderr); err != nil {
			t.Fatalf("RunDev: %v %s", err, &stderr)
		}
		return out.String()
	}
	got := run()
	if !strings.Contains(got, "http://127.0.0.1:") || !strings.Contains(got, "dev-test-page") || !strings.Contains(got, "/__tauri_cli") {
		t.Fatalf("the application did not receive the development page: %q", got)
	}
	if got := run("--no-dev-server"); !strings.Contains(got, "embedded") {
		t.Fatalf("disabled server: %q", got)
	}
	data, err := os.ReadFile(filepath.Join(dir, "gouri.conf.json"))
	if err != nil || strings.Contains(string(data), "devUrl") {
		t.Fatalf("config changed: %s, %v", data, err)
	}
}

func TestDevServerChoice(t *testing.T) {
	for _, tc := range []struct {
		name, build, url, flag string
		smoke, native          bool
	}{
		{name: "configured", build: `{"frontendDist":"dist","devUrl":"http://localhost:4021"}`, url: "http://localhost:4021"},
		{name: "override", build: `{"frontendDist":"dist","devUrl":"http://localhost:4021"}`, flag: "http://localhost:4023", url: "http://localhost:4023"},
		{name: "url", build: `{"frontendDist":"https://example.com/"}`},
		{name: "list", build: `{"frontendDist":["index.html"]}`},
		{name: "missing", build: `{"frontendDist":"unbuilt"}`},
		{name: "smoke", build: `{"frontendDist":"dist"}`, smoke: true},
		{name: "native", build: `{"frontendDist":"dist"}`, native: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeDevFrontend(t, dir, tc.build, !tc.native)
			s, err := startDevFrontend(t.Context(), devProject{dir: dir}, tc.flag, tc.smoke, false, io.Discard, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			defer s.stop()
			if s.devURL != tc.url {
				t.Fatalf("dev URL = %q, want %q", s.devURL, tc.url)
			}
		})
	}
}

func TestDevPortOption(t *testing.T) {
	t.Setenv("GOURI_DEV_URL", "")
	dir := t.TempDir()
	writeDevFrontend(t, dir, `{"frontendDist":"dist"}`, true)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
	t.Setenv("TAURI_CLI_PORT", port)
	check := func(want string, args ...string) {
		t.Helper()
		err := RunDev(append([]string{"--dir", dir, "--no-watch"}, args...), io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%v: %v, want %q", args, err, want)
		}
	}
	check("Couldn't bind to " + port)
	t.Setenv("TAURI_CLI_PORT", "0")
	check("Couldn't bind to "+port, "--port", port)
	check("port", "--port", "65536")
	t.Setenv("TAURI_CLI_PORT", "invalid")
	check("TAURI_CLI_PORT")
}

func TestDevServedDirectoryOnlyReloadsFrontend(t *testing.T) {
	dir := t.TempDir()
	dist := filepath.Join(dir, "dist")
	page := filepath.Join(dist, "index.html")
	writeDevFrontend(t, dir, `{"frontendDist":"dist"}`, true)
	backend := filepath.Join(dir, "main.go")
	writeTestFile(t, backend, "package main\n")
	regular, err := newSourceWatcher(dir, dist)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := newSourceWatcher(dir, dist, dist)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, page, "small change")
	if changed, err := regular.poll(); err != nil || changed {
		t.Errorf("saving page restarted backend: %t, %v", changed, err)
	}
	if changed, err := selected.poll(); err != nil || !changed {
		t.Errorf("explicit watch folder ignored: %t, %v", changed, err)
	}
	writeTestFile(t, backend, "package main\nfunc main(){}\n")
	if changed, err := regular.poll(); err != nil || !changed {
		t.Errorf("backend edit ignored: %t, %v", changed, err)
	}
}

func TestDevServerRejectsApplicationDirectory(t *testing.T) {
	t.Setenv("GOURI_DEV_URL", "")
	dir := t.TempDir()
	writeDevFrontend(t, dir, `{"frontendDist":"."}`, true)
	s, err := startDevFrontend(t.Context(), devProject{dir: dir}, "", false, false, io.Discard, io.Discard)
	defer s.stop()
	if err == nil || !strings.Contains(err.Error(), "contains application directory") {
		t.Fatalf("got %v", err)
	}
}
