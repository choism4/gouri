// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Go-only mobile command tests.

package util

import (
	"errors"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestExpressionOrder(t *testing.T) {
	c := Cmd(AddEnv(nil), "xcodebuild").FullEnv(map[string]string{"SDK": "test"}).WithEnv("FORCE_COLOR", "--force-color")
	if !c.ReplaceEnv || !reflect.DeepEqual(c.Env, map[string]string{"SDK": "test"}) {
		t.Fatal(c)
	}
	c = Cmd(AddEnv(nil), "java", "-jar").WithEnv("A", "first").FullEnv(map[string]string{"A": "last", "B": "two"}).FullEnv(nil).
		BeforeSpawn("path").BeforeSpawn("build-apks")
	if !reflect.DeepEqual(c.Argv(), []string{"java", "-jar", "build-apks", "path"}) || !reflect.DeepEqual(c.Env, map[string]string{"A": "first", "B": "two"}) {
		t.Fatal(c)
	}
}

func TestRecorder(t *testing.T) {
	var recorder Recorder
	var r Executor = &recorder
	c := Cmd(AddEnv(nil), "adb", "reverse").Vars(map[string]string{"SDK": "test"}).BeforeSpawn("port")
	c.Stdin, c.Stdout, c.Stderr = Duplicate, Duplicate, ParentStdout
	if _, err := r.Run(c); err != nil {
		t.Fatal(err)
	}
	c.Args[0] = "changed"
	c.Env["SDK"] = "changed"
	c.Hooks[0][0] = "changed"
	c = Cmd(AddEnv(nil), "open", "-Ra").FullEnv(nil)
	c.Stdout, c.Stderr, c.Unchecked = Discard, Discard, true
	gate := make(chan struct{})
	recorder.Respond = func(Invocation) Response { return Response{Until: gate} }
	h, err := r.Start(c)
	if err != nil {
		t.Fatal(err)
	}
	if o, err := h.WaitTimeout(time.Millisecond); o != nil || err != nil {
		t.Fatal(o, err)
	}
	if err := h.Kill(); err != nil {
		t.Fatal(err)
	}
	if o, err := h.Wait(); err != nil || o.ExitCode == 0 {
		t.Fatal(o, err)
	}
	recorder.Respond = func(Invocation) Response { return Response{Output: CommandOutput{Stdout: []byte("ok \r\n\r")}} }
	if s, err := r.Read(Cmd(AddEnv(nil), "gem")); s != "ok " || err != nil {
		t.Fatal(s, err)
	}
	if !reflect.DeepEqual(recorder.Events(), []HandleEvent{{1, "wait-timeout", time.Millisecond}, {1, "kill", 0}, {1, "wait", 0}}) {
		t.Fatal(recorder.Events())
	}
	want := []Invocation{
		{"run", Command{Program: "adb", Args: []string{"reverse"}, Env: map[string]string{"SDK": "test"}, Hooks: [][]string{{"port"}}, Stdin: Duplicate, Stdout: Duplicate, Stderr: ParentStdout}},
		{"start", Command{Program: "open", Args: []string{"-Ra"}, ReplaceEnv: true, Stdin: Inherit, Stdout: Discard, Stderr: Discard, Unchecked: true}},
		{"read", Command{Program: "gem", Stdin: Inherit, Stdout: Capture, Stderr: Inherit}},
	}
	if !reflect.DeepEqual(recorder.Calls(), want) {
		t.Fatalf("got %#v", recorder.Calls())
	}
}

func TestCommandFailures(t *testing.T) {
	var r Executor = Host{}
	_, err := r.Start(Cmd(AddEnv(nil), "./no-such-mobile-tool"))
	var start *StartError
	if !errors.As(err, &start) || !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	c := Cmd(AddEnv(nil), "tool", "a b", "x\n").BeforeSpawn("secret").WithEnv("TOKEN", "secret")
	c.Stderr = Capture
	rec := &Recorder{Respond: func(Invocation) Response {
		return Response{Output: CommandOutput{Stderr: []byte("secret"), ExitCode: 2}}
	}}
	_, err = rec.Run(c)
	var exit *ExitError
	if !errors.As(err, &exit) || err.Error() != `command ["tool", "a b", "x\n"] exited with code 2` {
		t.Fatal(err)
	}
}

func TestDetachStreams(t *testing.T) {
	c := Cmd(AddEnv(nil), "emulator")
	c.Detach = true
	if a, b, d := c.streams(); a != Discard || b != Discard || d != Discard {
		t.Fatal(a, b, d)
	}
	if a, b, d := c.DupStdio().streams(); a != Duplicate || b != Duplicate || d != Duplicate {
		t.Fatal(a, b, d)
	}
}
