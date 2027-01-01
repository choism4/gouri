package migrate

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// trackStarted prepares cmd, so that end ends what it has left running.
func trackStarted(cmd *exec.Cmd) (end func(limit time.Duration) error) {
	mark := "GOURI_TEST_APP=" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	cmd.Env = append(cmd.Environ(), mark)
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	return func(limit time.Duration) error {
		if cmd.Process == nil {
			return nil // it did not start
		}
		return endStarted(cmd.Process.Pid, mark, syscall.SIGKILL, limit)
	}
}

// endStarted ends what an application has left running, and returns when it is gone.
//
// WebKitWebProcess and WebKitNetworkProcess notice the end of the application only some time
// later. Until then they write to its HOME, the first one above all the shader cache of Mesa.
//
// A process belongs to the application if it is in its process group or has mark in its
// environment. The first also finds one that is just starting another program and has no
// environment to read, the second one that has left the group.
func endStarted(group int, mark string, signal syscall.Signal, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	ended := map[startedProcess]bool{} // it may stay in /proc until its parent asks for it
	for {
		var left []startedProcess
		for _, p := range startedProcesses(group, mark) {
			if !ended[p] {
				left = append(left, p)
			}
		}
		if len(left) == 0 {
			return nil
		}
		// Each round looks again, because a process may have started another one.
		var alive []string
		for _, p := range left {
			gone, err := endProcess(p, signal, deadline)
			if err != nil {
				return fmt.Errorf("end %s (%d): %w", p.name, p.pid, err)
			}
			if gone {
				ended[p] = true
			} else {
				alive = append(alive, fmt.Sprintf("%s (%d)", p.name, p.pid))
			}
		}
		if len(alive) > 0 {
			sort.Strings(alive)
			return fmt.Errorf("still running %v after the end of the application: %s", limit, strings.Join(alive, ", "))
		}
	}
}

type startedProcess struct {
	pid   int
	name  string
	start string // with pid, no other process has it
}

func startedProcesses(group int, mark string) (found []startedProcess) {
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, stat := range stats {
		pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(stat)))
		if p, ok := readStarted(pid, group, mark); ok && pid != os.Getpid() {
			found = append(found, p)
		}
	}
	return found
}

// readStarted describes the process and says whether it belongs to the application.
func readStarted(pid, group int, mark string) (startedProcess, bool) {
	dir := filepath.Join("/proc", strconv.Itoa(pid))
	stat, _ := os.ReadFile(filepath.Join(dir, "stat"))
	// The name is in parentheses and may contain anything.
	open, end := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
	if open < 0 || end < open {
		return startedProcess{}, false // it is gone
	}
	fields := strings.Fields(string(stat[end+1:])) // from the third one, the state
	if len(fields) < 20 {
		return startedProcess{}, false
	}
	p := startedProcess{pid: pid, name: string(stat[open+1 : end]), start: fields[19]}
	if fields[2] == strconv.Itoa(group) {
		return p, true
	}
	environ, _ := os.ReadFile(filepath.Join(dir, "environ"))
	for _, v := range bytes.Split(environ, []byte{0}) {
		if string(v) == mark {
			return p, true
		}
	}
	return p, false
}

// endProcess reports whether the process was gone before the deadline.
func endProcess(p startedProcess, signal syscall.Signal, deadline time.Time) (bool, error) {
	const pidfdSendSignal, pidfdOpen = 424, 434 // on every architecture that Gouri supports
	fd, _, errno := syscall.Syscall(pidfdOpen, uintptr(p.pid), 0, 0)
	if errno == syscall.ESRCH {
		return true, nil
	}
	if errno != 0 {
		return false, fmt.Errorf("pidfd_open: %w", errno)
	}
	defer syscall.Close(int(fd))
	// The descriptor keeps the process, but the number may have been another one's before.
	if now, _ := readStarted(p.pid, 0, ""); now.start != p.start {
		return true, nil
	}
	if _, _, errno := syscall.Syscall6(pidfdSendSignal, fd, uintptr(signal), 0, 0, 0, 0); errno != 0 && errno != syscall.ESRCH {
		return false, fmt.Errorf("pidfd_send_signal: %w", errno)
	}
	epoll, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		return false, err
	}
	defer syscall.Close(epoll)
	// Readable when all threads have ended, and so closed their files.
	if err := syscall.EpollCtl(epoll, syscall.EPOLL_CTL_ADD, int(fd), &syscall.EpollEvent{Events: syscall.EPOLLIN}); err != nil {
		return false, err
	}
	for {
		wait := max(0, time.Until(deadline))
		n, err := syscall.EpollWait(epoll, make([]syscall.EpollEvent, 1), int((wait+time.Millisecond-1)/time.Millisecond))
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		return n > 0, err
	}
}
