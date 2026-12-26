package open

import (
	"errors"
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestInteropPath(t *testing.T) {
	for path, want := range map[string]string{
		"https://example.com":        "https://example.com",
		"/home/alice/doc.pdf":        `\\wsl$\Ubuntu\home\alice\doc.pdf`,
		"/mnt/c/Users/alice/doc.pdf": `C:\Users\alice\doc.pdf`,
		"/mnt/d":                     `D:\`,
		"/mnt/data/x":                `\\wsl$\Ubuntu\mnt\data\x`,
		"/mnt/1/x":                   `\\wsl$\Ubuntu\mnt\1\x`,
	} {
		if got := interopPath(path, "Ubuntu"); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
	if got := interopPath("/home/x", ""); got != "/home/x" {
		t.Error(got)
	}
	if got := wslenvWithTarget("RUST_LOG/u:PATH/l"); got != "OPEN_RS_TARGET:RUST_LOG/u:PATH/l" {
		t.Error(got)
	}
	l := wslCommand("https://example.com/a'b;c")
	if l.env[0] != "OPEN_RS_TARGET=https://example.com/a'b;c" || strings.Contains(strings.Join(l.cmd.Args, " "), "example.com") {
		t.Error("the target is in the program", l.env, l.cmd.Args)
	}
}

func shell(script string) launcher { return launcher{cmd: exec.Command("/bin/sh", "-c", script)} }

func TestTryLaunchers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows opens without a launcher")
	}
	retry := func(l launcher) launcher { l.retry = true; return l }
	missing := func() launcher { return launcher{cmd: exec.Command("gouri-test-no-such-program")} }

	if err := tryLaunchers([]launcher{missing(), retry(shell("exit 3")), shell("exit 0")}, status); err != nil {
		t.Error("a later launcher worked:", err)
	}
	err := tryLaunchers([]launcher{retry(shell("exit 3")), missing()}, status)
	if want := `Launcher "/bin/sh" "-c" "exit 3" failed with ExitStatus(unix_wait_status(768))`; err == nil || err.Error() != want {
		t.Errorf("%v, want %s", err, want)
	}
	err = tryLaunchers([]launcher{shell("exit 1"), shell("exit 0")}, status)
	if err == nil || !strings.Contains(err.Error(), "unix_wait_status(256)") {
		t.Error("a launcher without retry must be the last one:", err)
	}
	err = tryLaunchers([]launcher{missing()}, status)
	if !errors.Is(err, syscall.ENOENT) || err.Error() != "No such file or directory (os error 2)" {
		t.Error(err)
	}
	l := shell(`test "$GOURI_TEST_TARGET" = "a b"`)
	l.env = []string{"GOURI_TEST_TARGET=a b"}
	if err := tryLaunchers([]launcher{l}, status); err != nil {
		t.Error(err)
	}

	start := time.Now()
	if err := tryLaunchers([]launcher{retry(shell("sleep 2; exit 1")), shell("exit 5")}, statusWithTimeout(50*time.Millisecond)); err != nil {
		t.Error("a launcher that still runs has the target:", err)
	}
	if time.Since(start) > time.Second {
		t.Error("waited for the launcher")
	}
	if err := tryLaunchers([]launcher{shell("exit 4")}, statusWithTimeout(5*time.Second)); err == nil {
		t.Error("the failure within the time is lost")
	}
	if err := spawnDetached(exec.Command("gouri-test-no-such-program", "x")); !errors.Is(err, syscall.ENOENT) {
		t.Error(err)
	}
}

func args(l []launcher) (all [][]string) {
	for _, l := range l {
		all = append(all, l.cmd.Args)
	}
	return
}

func same(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
