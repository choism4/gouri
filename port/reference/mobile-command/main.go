// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Headless Go driver and shared child for the real duct comparison.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func mark(name string) { must(os.WriteFile(name, nil, 0600)) }
func marker(name string) {
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		if _, err := os.Stat(name); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	panic("missing marker " + name)
}

func child(name string) {
	switch name {
	case "lookup":
		exe, err := os.Executable()
		must(err)
		fmt.Print(filepath.Base(filepath.Dir(exe)))
	case "left":
		fmt.Print("pipe")
		mark("left-finished")
		os.Exit(4)
	case "right":
		data, err := io.ReadAll(os.Stdin)
		must(err)
		marker("left-finished")
		fmt.Printf("[%s]", data)
		os.Exit(5)
	case "tree":
		g := exec.Command(os.Args[0], "child", "grandchild")
		g.Stdout = os.Stdout
		must(g.Start())
		time.Sleep(12 * time.Second)
	case "grandchild":
		mark("ready")
		marker("release")
		mark("finished")
	case "kill":
		signal.Ignore(os.Interrupt)
		mark("ready")
		time.Sleep(12 * time.Second)
	case "drop":
		time.Sleep(100 * time.Millisecond)
		mark("finished")
	case "invalid":
		os.Stdout.Write([]byte{255})
	case "read":
		fmt.Print("é \r\n\n\r")
	case "blank":
		fmt.Print("\n")
	default:
		data, err := io.ReadAll(os.Stdin)
		must(err)
		fmt.Printf("%s/%s/%s/%s/%s", os.Getenv("PROBE_AMBIENT"), os.Getenv("PROBE_VALUE"), os.Getenv("FORCE_COLOR"), data, strings.Join(os.Args[3:], " "))
		fmt.Fprint(os.Stderr, "private")
		if name == "fail" || name == "unchecked" {
			os.Exit(17)
		}
	}
}

func probe(name, exe string) error {
	host := u.Host{}
	c := u.Cmd(u.AddEnv(nil), exe, "child", name)
	c.Stdout, c.Stderr = u.Capture, u.Capture
	switch name {
	case "lookup", "batch", "batch-invalid":
		path := os.Getenv("PROBE_TOOLS")
		env := u.AddEnv(map[string]string{"Path": path, "PATH": "unused"})
		c = u.Cmd(env, "sample-tool", "child", "lookup")
		if name == "batch" {
			c = u.Cmd(env, "gradlew.bat", "assemble", "project folder", "", `trailing\`, "50%", "a&b", `one"two`)
		}
		if name == "batch-invalid" {
			c = u.Cmd(env, "gradlew.bat", "line\nbreak")
		}
		c.Stdout, c.Stderr = u.Capture, u.Capture
	case "pipe", "dup-pipe":
		c = u.Cmd(u.AddEnv(nil), exe, "child", "left")
		right := u.Cmd(u.AddEnv(nil), exe, "child", "right")
		if name == "dup-pipe" {
			c = c.DupStdio()
			right = right.DupStdio()
		}
		c = c.Pipe(right)
	case "replace":
		c = c.FullEnv(map[string]string{"PROBE_VALUE": "inner"}).WithEnv("FORCE_COLOR", "--force-color")
	case "overlay":
		c = c.WithEnv("PROBE_VALUE", "inner").FullEnv(map[string]string{"PROBE_VALUE": "outer"})
	case "vars":
		c = c.WithEnv("PROBE_VALUE", "inner").WithEnv("PROBE_VALUE", "outer")
	case "hooks", "fail":
		c = c.BeforeSpawn("hidden").BeforeSpawn("outer")
	case "missing":
		c = u.Cmd(u.AddEnv(nil), "./no-such-mobile-tool", "hidden")
	case "unchecked":
		c.Unchecked = true
	case "input":
		c.Stdin = u.Capture
		c.Input = []byte("sent")
	case "null":
		c.Stdin = u.Discard
	case "ignore":
		c.Stdout, c.Stderr = u.Discard, u.Discard
	case "inherit":
		c.Stdout, c.Stderr = u.Inherit, u.Inherit
	case "reverse":
		c.Stdout, c.Stderr = u.Duplicate, u.ParentStdout
	case "mixed":
		c.Stderr = u.Inherit
	case "read", "blank", "invalid":
		c.Stdout = u.Inherit
		s, err := host.Read(c)
		if err != nil {
			return err
		}
		fmt.Printf("read %x\n", s)
		return nil
	case "drop":
		c.Stdin, c.Stdout, c.Stderr = u.Discard, u.Discard, u.Discard
		_, err := host.Start(c)
		must(err)
		marker("finished")
		fmt.Println("dropped")
		return nil
	case "kill", "tree":
		h, err := host.Start(c)
		must(err)
		marker("ready")
		out, err := h.WaitTimeout(5 * time.Millisecond)
		must(err)
		if out != nil {
			panic("early exit")
		}
		must(h.Kill())
		if name == "tree" {
			mark("release")
		}
		_, err = h.Wait()
		if _, again := h.Wait(); err == nil || again == nil || again.Error() != err.Error() {
			panic("wait")
		}
		if name == "tree" {
			_, e := os.Stat("finished")
			must(e)
		}
		fmt.Println("killed", err)
		return nil
	default:
		panic(name)
	}
	if name == "missing" {
		_, err := host.Start(c)
		fmt.Println("start", err)
		return nil
	}
	o, err := host.Run(c)
	if c.PipeTo != nil && fmt.Sprint(o.PipeExitCodes) != "[4 5]" {
		panic("missing statuses")
	}
	if err != nil {
		return err
	}
	fmt.Printf("exit %d %x %x\n", o.ExitCode, o.Stdout, o.Stderr)
	return nil
}

func run(bin string, args ...string) [2]string {
	dir, err := os.MkdirTemp("", "mobile-probe")
	must(err)
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PROBE_AMBIENT=yes", "PROBE_VALUE=ambient", "FORCE_COLOR=ambient")
	if runtime.GOOS == "windows" {
		exe, err := os.Executable()
		must(err)
		data, err := os.ReadFile(exe)
		must(err)
		for _, folder := range []string{"parent", "child"} {
			destination := filepath.Join(dir, folder)
			must(os.Mkdir(destination, 0700))
			must(os.WriteFile(filepath.Join(destination, "sample-tool.exe"), data, 0700))
			must(os.WriteFile(filepath.Join(destination, "gradlew.bat"), []byte("@echo off\r\necho "+folder+" %*\r\n"), 0600))
		}
		cmd.Env = append(cmd.Env, "PATH="+filepath.Join(dir, "parent"), "PROBE_TOOLS="+filepath.Join(dir, "child"))
	}
	cmd.Stdin = strings.NewReader("parent")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		panic("comparison driver failed")
	}
	return [2]string{stdout.String(), stderr.String()}
}

func main() {
	switch os.Args[1] {
	case "child":
		child(os.Args[2])
	case "probe":
		if err := probe(os.Args[2], os.Args[3]); err != nil {
			fmt.Println("error", err)
		}
	default:
		reference, err := filepath.Abs(os.Args[1])
		must(err)
		exe, err := os.Executable()
		must(err)
		failed := false
		cases := strings.Fields("replace overlay vars hooks fail unchecked missing input null ignore inherit reverse mixed read blank invalid drop kill tree pipe dup-pipe")
		if runtime.GOOS == "windows" {
			cases = append(cases, "lookup", "batch", "batch-invalid")
		}
		for _, name := range cases {
			want := run(reference, name, exe)
			got := run(exe, "probe", name, exe)
			if got != want {
				for i, stream := range []string{"stdout", "stderr"} {
					if got[i] != want[i] {
						fmt.Println("FAIL", name, stream)
					}
				}
				failed = true
			} else {
				fmt.Println("ok", name)
			}
		}
		if failed {
			os.Exit(1)
		}
	}
}
