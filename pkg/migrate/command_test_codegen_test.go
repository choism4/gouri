package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The original command project includes boolean map keys, tagged enums,
// nested arguments, flatten and different input and output fields. The Go
// tests produced by migration must run before any stubs are filled in.
func TestGeneratedCommandProject(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("testdata/invoke")); err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "backend")
	if _, err := Run(Options{SourcePath: root, OutputDir: dir, NoCompat: true, GouriRepoReplace: repo}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-count=1", "-mod=mod", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated backend tests: %v\n%s", err, out)
	}
}
