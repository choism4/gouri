//go:build unix

package tauripluginshell

import (
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
)

// os_pipe makes pipes in blocking mode. With os.Pipe one poller waits for both
// streams and mixes up which of them was written first.
func TestPipeBlocks(t *testing.T) {
	r, w, err := pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = r.Close(), w.Close() }()
	for _, f := range []interface {
		SyscallConn() (syscall.RawConn, error)
	}{r, w} {
		conn, err := f.SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.Control(func(fd uintptr) {
			flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFL, 0)
			if errno != 0 || flags&syscall.O_NONBLOCK != 0 {
				t.Errorf("descriptor flags %#x, %v", flags, errno)
			}
			flags, _, errno = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFD, 0)
			if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
				t.Errorf("a child would inherit the descriptor: %#x, %v", flags, errno)
			}
		})
	}
}

// Both readers are threads that block in their own read, so what the child wrote
// first normally arrives first. It is a race, upstream too, so only most of the runs
// count: with os.Pipe most of them came in the wrong order.
func TestSpawnReadsTheFirstStreamFirst(t *testing.T) {
	guitest.Headless(t, "it runs sh, which writes to its streams")
	const runs = 60
	first := 0
	for range runs {
		rx, child, err := NewCommand("sh").Args("-c", "echo out; echo err >&2; sleep 0.02").Spawn()
		if err != nil {
			t.Fatal(err)
		}
		if drain(t, rx)[0].Kind == EventStdout {
			first++
		}
		child.Drop()
	}
	t.Logf("standard output came first in %d of %d runs", first, runs)
	if first < runs/2 {
		t.Errorf("standard output came first in only %d of %d runs", first, runs)
	}
}

// commands::execute runs std::process::Command, for which Command.process_group is
// nothing; only Command::spawn makes a group.
func TestOnlySpawnMakesAProcessGroup(t *testing.T) {
	guitest.Headless(t, "it runs sh and ps, which print a number")
	command := func() *Command {
		return NewCommand("sh").Args("-c", "ps -o pgid= -p $$").SetProcessGroup(true)
	}
	group := func(text string) int {
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	out, _, _, _, err := command().execute()
	if err != nil {
		t.Fatal(err)
	}
	if got := group(string(out)); got != syscall.Getpgrp() {
		t.Errorf("Output put the child into group %d, not into ours, %d", got, syscall.Getpgrp())
	}
	rx, child, err := command().Spawn()
	if err != nil {
		t.Fatal(err)
	}
	defer child.Drop()
	if got := group(strings.Join(payloads(t, drain(t, rx), EventStdout), "")); got != int(child.PID()) {
		t.Errorf("Spawn put the child %d into group %d", child.PID(), got)
	}
}
