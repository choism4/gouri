// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Go-only mobile command tests.

package util

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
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
		t.Fatal("wait result")
	}
	if err := h.Kill(); err != nil {
		t.Fatal(err)
	}
	if o, err := h.Wait(); err != nil || o.ExitCode == 0 {
		t.Fatal("wait result")
	}
	recorder.Respond = func(Invocation) Response { return Response{Output: CommandOutput{Stdout: []byte("ok \r\n\r")}} }
	if s, err := r.Read(Cmd(AddEnv(nil), "gem")); s != "ok " || err != nil {
		t.Fatal("read result")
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
		compareCalls(t, recorder.Calls(), want)
	}
}

func TestCommandFailures(t *testing.T) {
	var r Executor = Host{}
	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".CMD")
		path := filepath.Join(t.TempDir(), "no-such-mobile-tool")
		if err := os.WriteFile(path+".cmd", []byte("@exit /b 0\r\n"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"no-such-mobile-gradle.bat", path} {
			_, err := r.Run(Cmd(AddEnv(nil), name))
			var failure *StartError
			if !errors.As(err, &failure) || !errors.Is(err, os.ErrNotExist) {
				t.Fatal("expected not-found start failure")
			}
			if name != path && err.Error() != "program not found" {
				t.Fatal("unexpected bare program diagnostic")
			}
		}
	}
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

func compareCalls(t *testing.T, got, want []Invocation) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatal("call count")
	}
	for i, c := range got {
		if c.Operation != want[i].Operation {
			t.Errorf("call %d Operation", i)
		}
		a, b := reflect.ValueOf(c.Command), reflect.ValueOf(want[i].Command)
		for j := 0; j < a.NumField(); j++ {
			if !reflect.DeepEqual(a.Field(j).Interface(), b.Field(j).Interface()) {
				t.Errorf("call %d %s", i, a.Type().Field(j).Name)
			}
		}
	}
}

func TestCopiedHandle(t *testing.T) {
	gate := make(chan struct{})
	r := Recorder{Respond: func(Invocation) Response {
		return Response{Until: gate, Output: CommandOutput{Stdout: []byte("done"), Stderr: []byte("err"), PipeExitCodes: []int{7, 8}}}
	}}
	c := Cmd(AddEnv(nil), "left").Pipe(Cmd(FullEnv(map[string]string{"key": "value"}), "right"))
	c.Stdout, c.Stderr = Capture, Capture
	h, err := r.Start(c)
	if err != nil {
		t.Fatal("start")
	}
	copyHandle := *h
	close(gate)
	out, err := copyHandle.Wait()
	var exit *ExitError
	if !errors.As(err, &exit) || exit.ExitCode != 8 || out.ExitCode != 8 || exit.Command.Program != "right" {
		t.Fatal("right checked status")
	}
	out.PipeExitCodes[1] = 0
	out.Stdout[0] = 'X'
	out.Stderr[0] = 'Y'
	exit.Output.Stdout[0] = 'Z'
	exit.Command.Env["key"] = "changed"
	exit.ExitCode = 0
	again, err := h.WaitTimeout(time.Second)
	if again == nil || !errors.As(err, &exit) || exit.ExitCode != 8 || exit.Command.Env["key"] != "value" || string(exit.Output.Stdout) != "done" || string(again.Stdout) != "done" || string(again.Stderr) != "err" || again.PipeExitCodes[1] != 8 {
		t.Fatal("completion snapshot")
	}
}

func TestRecorderShapes(t *testing.T) {
	const secret = "hidden-value"
	r := Recorder{}
	detached := Cmd(AddEnv(nil), "emulator").DupStdio()
	detached.Detach = true
	gate := make(chan struct{})
	defer close(gate)
	r.Respond = func(Invocation) Response { return Response{Until: gate} }
	if _, err := r.Run(detached); err != nil {
		t.Fatal("detach")
	}
	done := make(chan bool, 1)
	go func() { s, err := r.Read(detached); done <- s == "" && err == nil }()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("detached read")
		}
	case <-time.After(time.Second):
		t.Fatal("detached read blocked")
	}
	left := Cmd(AddEnv(map[string]string{"TOKEN": secret}), "logcat")
	right := Cmd(FullEnv(map[string]string{"PATH": "bin"}), "ndk-stack")
	right.Unchecked = true
	r.Respond = func(Invocation) Response { return Response{Output: CommandOutput{PipeExitCodes: []int{7, 8}}} }
	_, err := r.Run(left.Pipe(right))
	var exit *ExitError
	if !errors.As(err, &exit) || exit.ExitCode != 7 {
		t.Fatal("left checked status")
	}
	r.Respond = func(Invocation) Response { return Response{StartErr: os.ErrNotExist} }
	failed := Cmd(AddEnv(nil), "missing").BeforeSpawn(secret)
	failed.Stdin = Capture
	failed.Input = []byte(secret)
	if _, err := r.Start(failed); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("StartErr")
	}
	read := detached
	read.Stdout = Capture
	compareCalls(t, r.Calls(), []Invocation{{"run", detached}, {"read", read}, {"run", left.Pipe(right)}, {"start", failed}})
	if strings.Contains(fmt.Sprintf("%#v %+v", r.Calls(), r.Calls()), secret) {
		t.Fatal("recorder leaked a field")
	}
	r.Respond = nil
	if _, err := r.Run(left.Pipe(right)); err == nil {
		t.Fatal("ambiguous pipeline response")
	}
	if _, err := r.Start(left.Pipe(right.Pipe(left))); err == nil {
		t.Fatal("nested pipe")
	}
}
