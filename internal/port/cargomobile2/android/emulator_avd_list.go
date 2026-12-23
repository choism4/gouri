// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/emulator/avd_list.rs.

package android

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// AVDListError mirrors cargo_mobile2::android::emulator::avd_list::Error.
type AVDListError struct {
	Command string
	Err     error
}

func (e *AVDListError) Error() string {
	return fmt.Sprintf("Failed to run %s: %v", e.Command, e.Err)
}

func (e *AVDListError) Unwrap() error { return e.Err }

func isEmulatorLogLine(name string) bool {
	return strings.HasPrefix(name, "INFO    |") ||
		strings.HasPrefix(name, "WARNING |") ||
		strings.HasPrefix(name, "ERROR   |")
}

// AVDList mirrors cargo_mobile2::android::emulator::avd_list using runner.
// Returns sorted deduplicated Emulator entries matching Rust BTreeSet<Emulator>.
func AVDList(runner util.Runner, env *Env) ([]Emulator, error) {
	cmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), util.PrefixPathForOS(env.AndroidHome(), "emulator/emulator", env.goos), "-list-avds")
	cmd.Stdin = util.Discard
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return nil, &AVDListError{Command: cmdStr, Err: err}
	}
	if out.ExitCode != 0 {
		return nil, &AVDListError{Command: cmdStr, Err: fmt.Errorf("exit status %d", out.ExitCode)}
	}
	if !utf8.Valid(out.Stdout) {
		return nil, &AVDListError{Command: cmdStr, Err: fmt.Errorf("invalid utf-8 sequence")}
	}
	return ParseAVDList(string(out.Stdout)), nil
}

// ParseAVDList parses `emulator -list-avds` stdout, filtering log lines,
// trimming whitespace, and returning sorted unique Emulator entries.
func ParseAVDList(rawList string) []Emulator {
	seen := make(map[string]struct{})
	for _, line := range strings.Split(rawList, "\n") {
		if line == "" || isEmulatorLogLine(line) {
			continue
		}
		name := strings.TrimSpace(line)
		seen[name] = struct{}{}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Emulator, len(names))
	for i, name := range names {
		out[i] = NewEmulator(name)
	}
	return out
}
