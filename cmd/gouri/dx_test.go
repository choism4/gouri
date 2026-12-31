package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunDoctorJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := RunDoctor([]string{"--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunDoctor(--json) failed: %v\nstderr: %s", err, stderr.String())
	}
	var rep DoctorReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("invalid doctor JSON: %v\n%s", err, stdout.String())
	}
	if !rep.OK || rep.OS == "" || rep.Arch == "" {
		t.Fatalf("unexpected doctor report: %+v", rep)
	}
	foundZeroCgo := false
	for _, c := range rep.Checks {
		if c.Name == "zero-cgo" && c.Status == "ok" {
			foundZeroCgo = true
		}
	}
	if !foundZeroCgo {
		t.Fatalf("expected zero-cgo ok check in %+v", rep.Checks)
	}
}

func TestRunGenerateBindingsFromHelloWorldAndCustomDir(t *testing.T) {
	tmp := t.TempDir()
	src := `package main

import (
	"context"
	"github.com/choism4/gouri/pkg/gouri"
)

type UserInput struct {
	Name  string   ` + "`json:\"name\"`" + `
	Tags  []string ` + "`json:\"tags,omitempty\"`" + `
	Skip  string   ` + "`json:\"-\"`" + `
}

type UserReply struct {
	ID    int64             ` + "`json:\"id\"`" + `
	Meta  map[string]string ` + "`json:\"meta\"`" + `
}

func main() {
	var app *gouri.App
	gouri.Handle(app, "create_user", func(_ context.Context, in UserInput) (UserReply, error) {
		return UserReply{}, nil
	})
	gouri.HandleNoArgsValue(app, "ping", func(_ context.Context) string {
		return "pong"
	})
	gouri.HandleVoid(app, "deleteUser", func(_ context.Context, id int) error {
		return nil
	})
}
`
	if err := os.WriteFile(filepath.Join(tmp, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	outFile := filepath.Join(tmp, "src", "gouri.gen.ts")
	var stdout, stderr bytes.Buffer
	if err := RunGenerate([]string{"bindings", "--dir", tmp, "--out", outFile, "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunGenerate failed: %v\nstderr: %s", err, stderr.String())
	}

	var rep GenerateBindingsReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("invalid generate JSON: %v", err)
	}
	if len(rep.Commands) != 3 || len(rep.Interfaces) != 2 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	genBytes, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	got := string(genBytes)
	for _, want := range []string{
		"export interface UserInput {",
		"name: string;",
		"tags?: string[];",
		"export interface UserReply {",
		"meta: Record<string, string>;",
		`"create_user": { args: UserInput; result: UserReply };`,
		`"ping": { args: void; result: string };`,
		`"deleteUser": { args: number; result: void };`,
		"export const commands = {",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated TS missing %q\n--- full output ---\n%s", want, got)
		}
	}
	if strings.Contains(got, "Skip") {
		t.Errorf("generated TS should omit json:\"-\" field:\n%s", got)
	}
}

func TestParseVerifyOutput(t *testing.T) {
	passRaw := []byte("noise\n{\"event\":\"verify.pass\",\"ok\":true,\"domTitle\":\"Hello\",\"imagesChecked\":3,\"mediaChecked\":1}\n")
	rep := parseVerifyOutput(passRaw, "/app", 120, 450, nil)
	if !rep.OK || rep.DOMTitle != "Hello" || rep.ImagesChecked != 3 {
		t.Fatalf("unexpected pass report: %+v", rep)
	}

	failRaw := []byte("{\"event\":\"verify.fail\",\"ok\":false,\"jsErrors\":[\"boom\"],\"reason\":\"1 uncaught JS error(s)\"}\n")
	rep = parseVerifyOutput(failRaw, "/app", 120, 450, errors.New("exit status 1"))
	if rep.OK || len(rep.JSErrors) != 1 || rep.Reason == "" {
		t.Fatalf("unexpected fail report: %+v", rep)
	}

	missing := parseVerifyOutput([]byte("plain log\n"), "/app", 100, 200, nil)
	if missing.OK || missing.Reason == "" {
		t.Fatalf("expected failure when no verify event was emitted: %+v", missing)
	}
}
