package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type testCommandPipe func([]byte)

func (p testCommandPipe) Write(b []byte) (int, error) { p(b); return len(b), nil }
func (testCommandPipe) Close() error                  { return nil }

func TestNewWindowPageQuery(t *testing.T) {
	for _, mode := range []string{"late listener", "no listener", "no answer"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stale := message{Kind: "page", Label: "second", Event: "ready", Doc: "old"}
				a := &app{messages: []message{stale, {Kind: "page", Label: "main", Event: "ready"}}, cutMessages: 1}
				start := time.Now()
				sends := 0
				a.stdin = testCommandPipe(func(data []byte) {
					sends++
					var cmd message
					if err := json.Unmarshal(data, &cmd); err != nil {
						t.Fatal(err)
					}
					// emit_to does not queue commands for a future listener.
					if time.Since(start) < time.Second || mode != "late listener" {
						return
					}
					a.mu.Lock()
					a.messages = append(a.messages, message{Kind: "reply", ID: cmd.ID, OK: true, Data: json.RawMessage("true")})
					a.mu.Unlock()
				})
				if mode != "no listener" {
					go func() {
						time.Sleep(time.Second)
						a.mu.Lock()
						a.messages = append(a.messages, message{Kind: "page", Label: "second", Event: "ready", Doc: "new"})
						a.mu.Unlock()
					}()
				}
				got, err := a.askNewWindow("second", "dom", 4*time.Second)
				if mode == "late listener" {
					if got != true || err != nil || sends != 1 {
						t.Fatalf("sent %d, reply %v, error %v", sends, got, err)
					}
				} else if err == nil || time.Since(start) > 4*time.Second+20*time.Millisecond || sends > 1 || (mode == "no listener" && sends != 0) {
					t.Fatalf("sent %d, error %v after %v", sends, err, time.Since(start))
				}
			})
		})
	}
}

// launchScript lets a shell script stand in for the app: it speaks the protocol of the
// app on its output and opens nothing. It returns when the end of the script was seen.
func launchScript(t *testing.T, o options, unix, windows string) *app {
	t.Helper()
	name, text, shell := "app.sh", unix, []string{"sh"}
	if runtime.GOOS == "windows" {
		name, text, shell = "app.bat", "@echo off\r\n"+strings.ReplaceAll(windows, "\n", "\r\n"), []string{"cmd", "/d", "/c"}
	}
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	a := &app{opts: o, cmd: exec.Command(shell[0], append(shell[1:], file)...), exited: make(chan struct{})}
	if err := a.launch(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.cmd.Process.Kill() })
	select {
	case <-a.exited:
	case <-time.After(20 * time.Second):
		t.Fatal("the end of the app was not seen")
	}
	return a
}

// A relaunched app has the pipes of the one before, for 40 seconds here. The runner must
// see that one end, with all its messages and none of the successor, also when the
// successor speaks first.
func TestExitIsSeenAlthoughASuccessorHasThePipes(t *testing.T) {
	const (
		words = `{"kind":"host","event":"started","data":{}}
{"kind":"host","event":"exit-requested","data":{"code":2147483647}}
{"kind":"host","event":"exit","data":{}}`
		successor = `{"kind":"host","event":"started","data":{"pid":1}}`
	)
	var before string
	for _, linger := range []bool{false, true} {
		unix := "echo 'last words' >&2\ncat <<'END'\n" + words + "\nEND\n(echo '" + successor + "'; sleep 40) &\n"
		windows := "echo last words>&2\necho " + strings.ReplaceAll(words, "\n", "\necho ") + "\n" +
			"start /b cmd /d /c \"echo " + successor + "& ping -n 41 127.0.0.1 >nul\"\n"
		if linger {
			unix += "sleep 1\n"
			windows += "ping -n 3 127.0.0.1 >nul\n"
		}
		a := launchScript(t, options{extraEnv: []string{relaunchMarker + "unused"}}, unix+"exit 3\n", windows+"exit 3\n")

		streams, _, problem := a.cut(false)
		var events []string
		for _, e := range streams["host"] {
			events = append(events, e.Name)
		}
		got := strings.Join(events, " ")
		if want := "started exit-requested exit"; got != want || problem != "" {
			t.Errorf("linger %v: host events %q, want %q; %s", linger, got, want, problem)
		}
		if before != "" && got != before {
			t.Errorf("the same app was seen in two ways: %q and %q", before, got)
		}
		before = got
		if text := strings.TrimRight(a.stderr.String(), "\r\n"); text != "last words" {
			t.Errorf("linger %v: stderr %q", linger, text)
		}
		if a.alive() || a.cmd.ProcessState.ExitCode() != 3 {
			t.Errorf("linger %v: alive %v, %v", linger, a.alive(), a.cmd.ProcessState)
		}
	}
}

// Only a relaunch explains a second process. Anywhere else it must reach the comparison.
func TestASecondAppIsRecordedWithoutARelaunch(t *testing.T) {
	const first, second, last = `{"kind":"host","event":"started","data":{}}`, `{"kind":"host","event":"started","data":{"pid":1}}`, `{"kind":"host","event":"exit","data":{}}`
	unix := "echo '" + first + "'\nsh -c \"echo '" + strings.ReplaceAll(second, `"`, `\"`) + "'\"\necho '" + last + "'\n"
	windows := "echo " + first + "\ncmd /d /c \"echo " + second + "\"\necho " + last + "\n"
	for _, relaunch := range []bool{false, true} {
		o, want := options{}, "started started exit"
		if relaunch {
			o, want = options{extraEnv: []string{relaunchMarker + "unused"}}, "started exit"
		}
		a := launchScript(t, o, unix, windows)
		var events []string
		for _, m := range a.messages {
			events = append(events, m.Event)
		}
		if got := strings.Join(events, " "); got != want || len(a.damaged) != 0 {
			t.Errorf("relaunch %v: %q, want %q; damaged %q", relaunch, got, want, a.damaged)
		}
	}
}

// Whatever the app wrote just before it ended is there when its end is.
func TestExitComesAfterTheLastMessage(t *testing.T) {
	// More than a pipe holds, so that the reader has to catch up at the end.
	a := launchScript(t, options{},
		"awk 'BEGIN { for (i = 1; i <= 5000; i++) printf \"{\\\"kind\\\":\\\"host\\\",\\\"event\\\":\\\"line\\\",\\\"data\\\":%d}\\n\", i }'\n",
		"for /L %%i in (1,1,5000) do @echo {\"kind\":\"host\",\"event\":\"line\",\"data\":%%i}\n")
	if n := len(a.messages); n != 5000 || string(a.messages[n-1].Data) != "5000" {
		t.Fatalf("%d messages", n)
	}
	if len(a.damaged) != 0 || a.stderr.String() != "" {
		t.Fatalf("damaged %q, stderr %q", a.damaged, a.stderr.String())
	}
	a = launchScript(t, options{}, `printf '{"kind":"host","event":'`+"\n", `<nul set /p x={"kind":"host","event":`+"\n")
	if len(a.messages) != 0 || len(a.damaged) != 1 || !strings.Contains(a.damaged[0], "unreadable") {
		t.Fatalf("messages %v, damaged %q", a.messages, a.damaged)
	}
}

// The folder of each app has a random name, which must not tell one from the other.
func TestScratchFolderIsNoDifference(t *testing.T) {
	parent := t.TempDir()
	o := options{scratch: parent, storageToken: "token-1"}
	var texts []string
	for range 2 {
		scratch, err := os.MkdirTemp(parent, "p")
		if err != nil {
			t.Fatal(err)
		}
		a := &app{scratch: scratch, aliases: aliases(o, scratch, "sentinel-1")}
		texts = append(texts, a.tidy(strings.Join([]string{
			"Not allowed to open url https://example.invalid with " + filepath.Join(scratch, "url-recorder.sh"),
			filepath.Join(parent, "other"), "sentinel-1", "token-1",
		}, " ")).(string))
	}
	sep := string(filepath.Separator)
	want := "Not allowed to open url https://example.invalid with <app scratch>" + sep + "url-recorder.sh <scratch>" + sep + "other <clipboard sentinel> <storage token>"
	if texts[0] != texts[1] || texts[0] != want {
		t.Errorf("got  %q\nand  %q\nwant %q", texts[0], texts[1], want)
	}
}
