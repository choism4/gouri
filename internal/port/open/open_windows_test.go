package open

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestShellExecuteInfoSize(t *testing.T) {
	want := uintptr(112)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 60
	}
	if got := unsafe.Sizeof(shellExecuteInfo{}); got != want {
		t.Errorf("%d bytes, want %d", got, want)
	}
}

func TestMissing(t *testing.T) {
	file, err := wide(filepath.Join(t.TempDir(), "missing.exe"))
	if err != nil {
		t.Fatal(err)
	}
	// With the mask of the original, Windows shows a message and waits until somebody closes it.
	const noUI = 0x400
	if err := execute(shellExecuteInfo{mask: noUI, file: file}); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Error(err)
	}
}

// writer is a program that writes its arguments into the file next to it.
const writer = `package main

import (
	"os"
	"strings"
)

func main() {
	name := os.Args[0] + ".txt"
	_ = os.WriteFile(name+".tmp", []byte(strings.Join(os.Args[1:], "\n")), 0o600)
	_ = os.Rename(name+".tmp", name)
}
`

// The program gets the target as one argument, and no shell takes a part of it for a command.
func TestTargetIsOneArgument(t *testing.T) {
	dir := t.TempDir()
	source, program := filepath.Join(dir, "writer.go"), filepath.Join(dir, "a writer.exe")
	if err := os.WriteFile(source, []byte(writer), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", program, source).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	target := `https://example.invalid/?a=1&echo.>` + filepath.Join(dir, "injected") + ` --b "c`
	if err := WithDetached(target, program); err != nil {
		t.Fatal(err)
	}
	var got []byte
	var err error
	for range 200 {
		if got, err = os.ReadFile(program + ".txt"); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if string(got) != target {
		t.Errorf("got %q, want %q (%v)", got, target, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "injected")); err == nil {
		t.Error("a shell ran a part of the target")
	}
}
