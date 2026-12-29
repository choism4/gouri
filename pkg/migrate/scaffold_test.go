package migrate

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMigrateAgainKeepsPortedCommands(t *testing.T) {
	const first = "#[tauri::command]\nfn store() {}\n"
	const second = first + "#[tauri::command]\nfn next(value: String) -> String { value }\n"
	report, _ := pluginApp(t, `{"identifier":"org.example.rerun"}`, "", first)
	dir := report.OutputDir
	src := filepath.Join(report.SrcTauriDir, "src", "lib.rs")
	backend := filepath.Join(dir, "backend_migrated.go")
	tests := filepath.Join(dir, "backend_migrated_test.go")
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	rerun := func() Report {
		t.Helper()
		r, err := Run(Options{SourcePath: report.SourcePath, OutputDir: dir, NoCompat: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// Stubs can still be updated, including after a Windows checkout.
	writeFile(t, backend, strings.ReplaceAll(read(backend), "\n", "\r\n"))
	writeFile(t, src, second)
	r := rerun()
	if !slices.Contains(r.FilesWritten, backend) || !strings.Contains(read(backend), "func (b *MigratedBackend) Next(") || !strings.Contains(read(tests), "TestNextCommand") {
		t.Fatal("unchanged scaffold did not track the Rust commands")
	}
	// A real handler may need the application's runtime. It must never run
	// as a side effect of checking generated argument types.
	port := strings.Replace(read(backend), `return fmt.Errorf("not implemented: store")`, `panic("store requires a running app")`, 1)
	if !strings.Contains(port, "store requires") {
		t.Fatal("missing store stub")
	}
	originalTests := read(tests)
	writeFile(t, backend, port)
	writeFile(t, src, first)
	r = rerun()
	for file, want := range map[string]string{backend: port, tests: originalTests} {
		if read(file) != want || !slices.Contains(r.FilesKept, file) || slices.Contains(r.FilesWritten, file) {
			t.Fatalf("did not keep %s", file)
		}
	}
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "--out") {
		t.Fatal("missing merge guidance")
	}
	cmd := exec.Command("go", "test", "-mod=mod", "-count=1", ".")
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("testing a port: %v\n%s", err, out)
	}
}

func TestScaffoldKeepsEditedTestsAndLegacyFiles(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		dir := t.TempDir()
		body := []byte("package backend\n")
		files, _, err := writeScaffold(dir, body, body)
		if err != nil {
			t.Fatal(err)
		}
		if legacy {
			writeFile(t, files[0], string(body))
		} else {
			writeFile(t, files[1], string(body)+"// added my tests\n")
		}
		written, kept, err := writeScaffold(dir, bytes.Repeat(body, 2), body)
		if err != nil || len(written) != 0 || !slices.Equal(kept, files) {
			t.Fatalf("legacy=%t: %v %v %v", legacy, written, kept, err)
		}
	}
}
