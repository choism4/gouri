// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/lib.rs (Windows run_and_detach).
// Lookup and batch quoting follow Rust 1.98.1 std sys/{process,args}/windows.rs.

//go:build windows

package util

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
	"unsafe"
)

func systemDirectory(name string) (string, error) {
	buf := make([]uint16, 32768)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc(name)
	n, _, err := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		return "", err
	}
	return syscall.UTF16ToString(buf[:n]), nil
}

// Rust returns ErrorKind::NotFound with a custom message for a PATH miss.
type programNotFound struct{}

func (programNotFound) Error() string { return "program not found" }
func (programNotFound) Unwrap() error { return os.ErrNotExist }

func resolve(program, system string, env map[string]string) (string, error) {
	if program == "" || strings.HasSuffix(program, "/") || strings.HasSuffix(program, "\\") {
		return "", errors.New("program path has no file name")
	}
	if strings.ContainsAny(program, "/\\:") {
		if !strings.EqualFold(filepath.Ext(program), ".exe") {
			if _, err := os.Lstat(program + ".exe"); err == nil {
				program += ".exe"
			} else if filepath.Ext(program) == "" {
				// os/exec would try PATHEXT even on an absolute path.
				// A final dot denotes the exact extensionless Win32 name.
				if _, err := os.Stat(program); err != nil {
					return "", err
				}
				program += "."
			}
		}
		return filepath.Abs(program)
	}
	if !strings.Contains(program, ".") {
		program += ".exe"
	}
	var dirs []string
	for k, v := range env {
		if strings.EqualFold(k, "PATH") {
			dirs = filepath.SplitList(v)
			break
		}
	}
	if path, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(path))
	}
	dirs = append(dirs, system)
	if win, err := systemDirectory("GetWindowsDirectoryW"); err == nil {
		dirs = append(dirs, win)
	}
	dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, program)
		if _, err := os.Lstat(path); err == nil {
			return filepath.Abs(path)
		}
	}
	return "", programNotFound{}
}

func batchLine(path string, args []string) (string, error) {
	if strings.ContainsAny(path, "\"\r\n\x00") || strings.HasSuffix(path, "\\") {
		return "", errors.New("invalid batch file name")
	}
	var line strings.Builder
	line.WriteString(`cmd.exe /e:ON /v:OFF /d /c ""`)
	line.WriteString(path)
	line.WriteByte('"')
	for _, arg := range args {
		if strings.ContainsAny(arg, "\r\n\x00") {
			return "", errors.New("batch file arguments are invalid")
		}
		quote := arg == "" || strings.HasSuffix(arg, "\\")
		for _, r := range arg {
			if unicode.IsControl(r) || r < 128 && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(`#$*+-./:?@\_`, r) {
				quote = true
			}
		}
		line.WriteByte(' ')
		if quote {
			line.WriteByte('"')
		}
		slashes := 0
		for _, r := range arg {
			if r == '"' {
				line.WriteString(strings.Repeat("\\", slashes))
				line.WriteByte('"')
			}
			if r == '%' {
				line.WriteString("%%cd:~,")
			}
			line.WriteRune(r)
			if r == '\\' {
				slashes++
			} else {
				slashes = 0
			}
		}
		if quote {
			line.WriteString(strings.Repeat("\\", slashes))
			line.WriteByte('"')
		}
	}
	line.WriteByte('"')
	return line.String(), nil
}

func platformCommand(program, dir string, args []string, env map[string]string, detach bool) (*exec.Cmd, error) {
	system, err := systemDirectory("GetSystemDirectoryW")
	if err != nil {
		return nil, err
	}
	path, err := resolve(program, system, env)
	if err != nil {
		return nil, err
	}
	attr := &syscall.SysProcAttr{}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cmd", ".bat":
		attr.CmdLine, err = batchLine(path, args)
		if err != nil {
			return nil, err
		}
		path = filepath.Join(system, "cmd.exe")
	}
	if detach {
		const createNoWindow = 0x08000000
		attr.CreationFlags = syscall.CREATE_NEW_PROCESS_GROUP | createNoWindow
	}
	cmd := exec.Command(path, args...)
	cmd.Args[0] = program
	cmd.SysProcAttr = attr
	return cmd, nil
}
func exitSignal(*os.ProcessState) int { return 0 }
