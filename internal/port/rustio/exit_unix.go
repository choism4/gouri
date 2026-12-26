//go:build !windows

package rustio

import (
	"fmt"
	"os"
	"syscall"
)

// ExitStatus is the text of a std::process::ExitStatus.
func ExitStatus(s *os.ProcessState) string {
	w, ok := s.Sys().(syscall.WaitStatus)
	if !ok || !w.Signaled() {
		return fmt.Sprintf("exit status: %d", s.ExitCode())
	}
	text := fmt.Sprintf("signal: %d", int(w.Signal()))
	// A signal that no program of a desktop ends with has no name here.
	if name := map[syscall.Signal]string{
		syscall.SIGHUP: "SIGHUP", syscall.SIGINT: "SIGINT", syscall.SIGQUIT: "SIGQUIT", syscall.SIGILL: "SIGILL", syscall.SIGTRAP: "SIGTRAP",
		syscall.SIGABRT: "SIGABRT", syscall.SIGFPE: "SIGFPE", syscall.SIGKILL: "SIGKILL", syscall.SIGSEGV: "SIGSEGV", syscall.SIGPIPE: "SIGPIPE",
		syscall.SIGALRM: "SIGALRM", syscall.SIGTERM: "SIGTERM", syscall.SIGBUS: "SIGBUS", syscall.SIGSYS: "SIGSYS",
	}[w.Signal()]; name != "" {
		text += " (" + name + ")"
	}
	if w.CoreDump() {
		text += " (core dumped)"
	}
	return text
}
