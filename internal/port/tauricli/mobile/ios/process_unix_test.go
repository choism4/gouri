//go:build darwin || linux

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// hostWorld runs real processes through the real host runner. Every tool it can
// reach is a shell script of this test, first in PATH. The one that stands for
// the log reader or the build leaves a child, and that child leaves another.
func hostWorld(t *testing.T) (*world, string) {
	t.Helper()
	bin := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
cd '%s' || exit 1
tree() {
	n=$(ls | grep -c '^tree')
	(sleep 60 & echo $! >"new.$n"; wait) &
	while ! [ -s "new.$n" ]; do [ -e xcrun ] || exit 1; sleep 0.01; done
	echo "$$ $! $(cat "new.$n")" >"new.$n"
	mv "new.$n" "tree.$n"
	[ -e leader-ends ] && exit 0
	wait
}
case "$*" in
"devicectl list"*) for last; do :; done; echo '%s' >"$last" ;;
"simctl list runtimes"*) echo '{"runtimes":[{"name":"iOS 18.0"}]}' ;;
"simctl list"*) echo '%s' ;;
*"log stream"*|hang*) tree ;;
esac
`, bin, noPhones, simulatorList)
	for _, name := range []string{"xcrun", "open", "xcodebuild", "security", "codesign", "brew", "gem", "unzip", "ios-deploy", "idevicesyslog"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Cleanup(func() {
		if left, _ := os.ReadDir(temp); len(left) != 0 {
			t.Errorf("temporary files left: %v", left)
		}
	})
	t.Cleanup(func() {
		files, _ := filepath.Glob(filepath.Join(bin, "tree.*"))
		for n := range files {
			if leader := tree(t, bin, n)[0]; t.Failed() && mobile.ProcessAlive(leader) {
				_ = syscall.Kill(-leader, syscall.SIGKILL)
			}
		}
	})
	w := newWorld(t)
	w.dev.Runner, w.run.Runner = u.Host{}, u.Host{}
	return w, bin
}

// tree waits for the n-th process tree: leader, child, grandchild.
func tree(t *testing.T, bin string, n int) []int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		data, err := os.ReadFile(filepath.Join(bin, "tree."+strconv.Itoa(n)))
		if err != nil {
			continue
		}
		var pids []int
		for _, f := range strings.Fields(string(data)) {
			pid, err := strconv.Atoi(f)
			if err != nil {
				t.Fatal(err)
			}
			pids = append(pids, pid)
		}
		if len(pids) != 3 {
			t.Fatalf("tree %q", data)
		}
		return pids
	}
	t.Fatalf("no process tree %d", n)
	return nil
}

func gone(t *testing.T, pids []int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		alive := 0
		for _, pid := range pids {
			if mobile.ProcessAlive(pid) {
				alive++
			}
		}
		if alive == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of %v are alive", alive, pids)
		}
	}
}

func TestProcessTreeEndsWithTheCommand(t *testing.T) {
	hang := func(capture bool) func(*world) {
		return func(w *world) {
			w.ops.build = func(r u.Runner, _ *cmapplecfg.Config) error {
				c := u.Cmd(u.AddEnv(nil), "xcodebuild", "hang")
				if capture {
					c = u.Command{Program: "xcodebuild", Args: []string{"hang"}}
				}
				_, err := r.Run(c)
				return err
			}
		}
	}
	waits := func(w *world) {
		w.coord.watch = func(ctx context.Context, start func() (mobile.DevProcess, error)) error {
			_, err := start()
			<-ctx.Done()
			return err
		}
		w.run.Watch = func(ctx context.Context, cfg *DevTauriConfig, _ WatcherOptions, start func(*DevTauriConfig) (mobile.DevProcess, error), _ Dirs) error {
			_, err := start(cfg)
			<-ctx.Done()
			return err
		}
	}
	for _, tc := range []struct {
		name    string
		prepare func(*world)
		run     bool
		ended   bool // the leader is gone when the command is cancelled
	}{
		{"dev app", waits, false, false},
		{"dev app without its leader", waits, false, true},
		{"dev build", hang(false), false, false},
		{"dev build without its leader", hang(true), false, true},
		{"dev captured build", hang(true), false, false},
		{"run app", waits, true, false},
		{"run app without its leader", waits, true, true},
		{"run build", hang(false), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, bin := hostWorld(t)
			tc.prepare(w)
			if tc.ended {
				if err := os.WriteFile(filepath.Join(bin, "leader-ends"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := runtime.NumGoroutine()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				if tc.run {
					done <- RunCommand(ctx, RunOptions{}, cm.NoiseLevelPolite, w.run)
				} else {
					done <- DevCommand(ctx, DevOptions{}, cm.NoiseLevelPolite, w.dev)
				}
			}()
			pids := tree(t, bin, 0)
			if !mobile.ProcessAlive(pids[2]) {
				t.Fatal("the descendant did not outlive the start")
			}
			start := time.Now()
			cancel()
			if err := finished(t, done); !errors.Is(err, context.Canceled) {
				t.Errorf("returned %v", err)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("took %v", d)
			}
			gone(t, pids)
			w.released(t)
			sameGoroutines(t, before)
		})
	}
}

// The watcher waits for an app that ends by itself and leaves a descendant.
func TestDescendantOutlivesTheLeader(t *testing.T) {
	w, bin := hostWorld(t)
	if err := os.WriteFile(filepath.Join(bin, "leader-ends"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.coord.watch = func(_ context.Context, start func() (mobile.DevProcess, error)) error {
		app, err := start()
		if err != nil {
			return err
		}
		pids := tree(t, bin, 0)
		if code, err := app.Wait(); code != 0 || err != nil {
			t.Errorf("app: %d, %v", code, err)
		}
		gone(t, pids)
		if app.ManuallyKilledProcess() {
			t.Error("an app that ended by itself counts as killed")
		}
		return nil
	}
	if err := DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev); err != nil {
		t.Fatal(err)
	}
}

func TestRestartEndsTheOldTree(t *testing.T) {
	w, bin := hostWorld(t)
	var last []int
	w.coord.watch = func(_ context.Context, start func() (mobile.DevProcess, error)) error {
		for n := range 3 {
			app, err := start()
			if err != nil {
				return err
			}
			if last != nil {
				gone(t, last)
			}
			last = tree(t, bin, n)
			if n == 1 { // Kill of the watcher, before the next start does the same
				if err := app.Kill(); err != nil {
					t.Error(err)
				}
				if code, err := app.Wait(); code == 0 || err != nil || !app.ManuallyKilledProcess() {
					t.Errorf("killed app: %d, %v", code, err)
				}
			}
		}
		return nil
	}
	if err := DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev); err != nil {
		t.Fatal(err)
	}
	gone(t, last)
	w.released(t)
}

func TestNoWatchReturnsAndLeavesNothing(t *testing.T) {
	w, bin := hostWorld(t)
	before := runtime.NumGoroutine()
	done := make(chan error, 1)
	go func() {
		done <- RunCommand(context.Background(), RunOptions{NoWatch: true}, cm.NoiseLevelPolite, w.run)
	}()
	if err := finished(t, done); err != nil {
		t.Fatal(err)
	}
	// The log reader may have been stopped before it wrote its numbers. One that
	// goes on writes them soon.
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(bin, "tree.0")); err == nil {
			gone(t, tree(t, bin, 0))
			break
		}
	}
	w.released(t)
	sameGoroutines(t, before)
}
