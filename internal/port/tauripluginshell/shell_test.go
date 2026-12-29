package tauripluginshell

import (
	"encoding/json"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

func TestShellScopeSecurityBorders(t *testing.T) {
	scope := ShellScope{
		Scopes: []ScopeAllowedCommand{
			{
				Name:    "echo-fixed",
				Command: "echo",
				Args:    []ScopeAllowedArg{{IsFixed: true, Fixed: "hello"}},
			},
			{
				Name:    "echo-var",
				Command: "echo",
				Args: []ScopeAllowedArg{
					{IsFixed: true, Fixed: "-n"},
					{IsFixed: false, Validator: regexp.MustCompile(`^[a-z0-9_-]+$`)},
				},
			},
			{
				Name:    "no-args",
				Command: "true",
				Args:    []ScopeAllowedArg{},
			},
			{
				Name:    "any-args",
				Command: "sh",
				Args:    nil,
			},
			{
				Name:    "sidecar-only",
				Command: "helper",
				Args:    nil,
				Sidecar: true,
			},
		},
	}

	// Program names with paths must be refused when not explicitly scoped.
	for _, bad := range []string{"not-in-scope", "/bin/sh", "../sh", "./echo-fixed", `C:\Windows\System32\cmd.exe`} {
		_, _, err := prepareCmd(nil, bad, ExecuteArgs{Kind: ArgsNone}, CommandOptions{}, scope, nil)
		want := "program not allowed on the configured shell scope: " + bad
		if err == nil || err.Error() != want {
			t.Fatalf("prepareCmd(%q) err=%v, want %q", bad, err, want)
		}
	}

	// Sidecar flag mismatch.
	if _, err := scope.Prepare("sidecar-only", ExecuteArgs{Kind: ArgsNone}); err == nil || !strings.Contains(err.Error(), "improper sidecar flag") {
		t.Fatalf("expected BadSidecarFlag, got %v", err)
	}
	if _, err := scope.PrepareSidecar("echo-fixed", "echo-fixed", ExecuteArgs{Kind: ArgsNone}); err == nil || !strings.Contains(err.Error(), "improper sidecar flag") {
		t.Fatalf("expected BadSidecarFlag for non-sidecar, got %v", err)
	}

	// Fixed-only args allow empty input and expand fixed values.
	cmd, err := scope.Prepare("echo-fixed", ExecuteArgs{Kind: ArgsNone})
	if err != nil || len(cmd.args) != 1 || cmd.args[0] != "hello" {
		t.Fatalf("echo-fixed got cmd=%+v err=%v", cmd, err)
	}

	// Upstream quirk (shell 2.6.0 scope.rs:285): Flag(false) with List drops extra args; Single returns InvalidInput.
	if cmd, err := scope.Prepare("no-args", ExecuteArgs{Kind: ArgsList, List: []string{"x"}}); err != nil || len(cmd.args) != 0 {
		t.Fatalf("no-args list got cmd=%+v err=%v", cmd, err)
	}
	if _, err := scope.Prepare("no-args", ExecuteArgs{Kind: ArgsSingle, Single: "x"}); err == nil || !strings.Contains(err.Error(), "unexpected format") {
		t.Fatalf("no-args single expected InvalidInput, got %v", err)
	}

	// Validator regex rejects shell metacharacters and missing vars.
	if _, err := scope.Prepare("echo-var", ExecuteArgs{Kind: ArgsList, List: []string{"-n"}}); err == nil || !strings.Contains(err.Error(), "but it was not found") {
		t.Fatalf("echo-var missing var got %v", err)
	}
	if _, err := scope.Prepare("echo-var", ExecuteArgs{Kind: ArgsList, List: []string{"-n", "a;id"}}); err == nil || !strings.Contains(err.Error(), "failed regex validation") {
		t.Fatalf("echo-var bad var got %v", err)
	}
	if okCmd, err := scope.Prepare("echo-var", ExecuteArgs{Kind: ArgsList, List: []string{"ignored", "ok_1-2"}}); err != nil || okCmd.args[0] != "-n" || okCmd.args[1] != "ok_1-2" {
		t.Fatalf("echo-var valid got %+v err=%v", okCmd, err)
	}

	// Unconfigured sidecar refused with exact upstream text.
	_, _, err = prepareCmd(nil, "missing-sidecar", ExecuteArgs{Kind: ArgsNone}, CommandOptions{Sidecar: true}, scope, nil)
	if err == nil || err.Error() != "sidecar not configured under `tauri.conf.json > bundle > externalBin`: missing-sidecar" {
		t.Fatalf("sidecar error = %v", err)
	}

	// Unknown encoding refused with exact upstream text.
	enc := "bogus-enc"
	_, _, err = prepareCmd(nil, "no-args", ExecuteArgs{Kind: ArgsNone}, CommandOptions{Encoding: &enc}, scope, nil)
	if err == nil || err.Error() != "unknown encoding bogus-enc" {
		t.Fatalf("encoding error = %v", err)
	}
}

func TestOpenScopeAndProgramValidation(t *testing.T) {
	if _, err := ParseProgram("/bin/sh"); err == nil || err.Error() != "unknown program /bin/sh" {
		t.Fatalf("ParseProgram(/bin/sh) = %v", err)
	}
	if p, err := ParseProgram("Google Chrome"); err != nil || p != ProgramChrome {
		t.Fatalf("ParseProgram(Google Chrome) = %q, %v", p, err)
	}
	disabled := openScopeFromConfig(ShellAllowlistOpen{Kind: OpenFlag, Flag: false})
	if err := disabled.Open("https://example.invalid", nil); err == nil || !strings.Contains(err.Error(), "failed regex validation tauri^") {
		t.Fatalf("disabled open err = %v", err)
	}
	def := openScopeFromConfig(ShellAllowlistOpen{Kind: OpenUnset})
	for _, bad := range []string{"javascript:alert(1)", "file:///etc/passwd", "--enable-debugging", "http://"} {
		if err := def.Open(bad, nil); err == nil || !strings.Contains(err.Error(), "failed regex validation") {
			t.Fatalf("default open accepted %q (err=%v)", bad, err)
		}
	}
	for _, good := range []string{"https://한국.example/", "https://example.com", "mailto:ü@example.com"} {
		if !def.OpenRegex.MatchString(good) {
			t.Errorf("default open refuses %q", good)
		}
	}
}

func TestScopeEntryDecodeAndAnchoredValidator(t *testing.T) {
	var raw Entry
	if err := json.Unmarshal([]byte(`{"name":"bad"}`), &raw); err == nil || !strings.Contains(err.Error(), "The shell scope `command` value is required.") {
		t.Fatalf("expected missing cmd error, got %v", err)
	}
	var badArg ShellAllowedArg
	if err := json.Unmarshal([]byte(`{"validator":"a","extra":1}`), &badArg); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected deny_unknown_fields error, got %v", err)
	}
	dec := DecodeScopeAllowedCommand(nil)
	var v acl.Value
	if err := json.Unmarshal([]byte(`{"name":"x","cmd":"echo","args":[{"validator":"[0-9]+"}]}`), &v); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	sc, err := dec(v)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if sc.Args[0].Validator.MatchString("123abc") {
		t.Fatal("expected non-raw validator to be anchored with ^...$")
	}
	if !sc.Args[0].Validator.MatchString("123") {
		t.Fatal("expected anchored validator to match 123")
	}
}

func TestExecuteAndSpawnUnix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sh test")
	}
	stdout, stderr, code, sig, err := NewCommand("sh").Args("-c", "echo bye; echo oops >&2; exit 7").execute()
	if err != nil {
		t.Fatalf("Output: %v", err)
	}
	if code == nil || *code != 7 || sig != nil {
		t.Fatalf("code=%v sig=%v", code, sig)
	}
	if string(stdout) != "bye\n" || string(stderr) != "oops\n" {
		t.Fatalf("stdout=%q stderr=%q", stdout, stderr)
	}
	rx, child, err := NewCommand("sh").Args("-c", "echo out-line; echo err-line >&2; sleep 10").SetProcessGroup(true).Spawn()
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	var gotOut, gotErr string
	var gotTerm bool
	killed := false
	for ev := range rx {
		switch ev.Kind {
		case EventStdout:
			gotOut = string(ev.Data)
		case EventStderr:
			gotErr = string(ev.Data)
		case EventTerminated:
			gotTerm = true
		}
		if !killed && gotOut != "" && gotErr != "" {
			killed = true
			if err := child.Kill(); err != nil {
				t.Fatalf("Kill: %v", err)
			}
		}
	}
	if gotOut != "out-line\n" || gotErr != "err-line\n" || !gotTerm {
		t.Fatalf("out=%q err=%q term=%v", gotOut, gotErr, gotTerm)
	}
}
