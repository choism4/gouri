package bundletype

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// The compiler could one day put the text elsewhere, or leave it out.
func TestSetChangesTheProgram(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "print.exe")
	if out, err := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", original, "./testdata/print").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	program, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(program, []byte(prefix+"UNK")); n != 1 {
		t.Errorf("the program has the text %d times", n)
	}
	none := ""
	if runtime.GOOS == "darwin" {
		none = "app"
	}
	if got := run(t, original); got != none+" "+prefix+"UNK" {
		t.Errorf("a program of no installer: %q", got)
	}
	for short, name := range names {
		changed := bytes.Clone(program)
		if !Set(changed, name) || len(changed) != len(program) {
			t.Fatal(name, "was not written")
		}
		path := filepath.Join(dir, name+".exe")
		if err := os.WriteFile(path, changed, 0o755); err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "darwin" { // which runs no program whose signature is wrong
			if out, err := exec.Command("codesign", "--force", "--sign", "-", path).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		}
		if got := run(t, path); got != name+" "+prefix+short {
			t.Errorf("%s: %q", name, got)
		}
		if Set(changed, name) {
			t.Error("a program was changed twice")
		}
	}
	if Set(bytes.Clone(program), "zip") || Set([]byte("another program"), "deb") {
		t.Error("something else was changed")
	}
}

func run(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command(path).Output()
	if err != nil {
		t.Fatal(path, err)
	}
	return string(out)
}
