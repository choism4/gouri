// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Command runtime-window takes the port of tauri-runtime-wry through a fixed list of steps with real
// windows, and compares its trace with that of the original. See README.md.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

func main() {
	args := os.Args[1:]
	run, scenario := 1, "common"
	if n := len(args); n > 0 && (n == 4 && args[0] == "compare" || n == 3 && args[0] != "compare") {
		args, scenario = args[:n-1], args[n-1]
	}
	if len(args) == 3 && args[0] == "compare" {
		os.Exit(compareDirs(scenarioName(scenario), args[1], args[2]))
	}
	if len(args) == 2 {
		n, err := strconv.Atoi(args[1])
		if err != nil {
			args = nil
		}
		run = n
	}
	if len(args) == 0 || len(args) > 2 {
		fmt.Fprintf(os.Stderr, "usage: %[1]s FILE [RUN [common|states]]\n       %[1]s compare TAURI-DIR GOURI-DIR [common|states]\n", filepath.Base(os.Args[0]))
		os.Exit(2)
	}
	if os.Getenv("GOURI_GUI_TESTS") != "1" {
		fmt.Fprintln(os.Stderr, "this opens windows: set GOURI_GUI_TESTS=1 on a machine that is made for it")
		os.Exit(2)
	}
	record(args[0], run, scenario)
}

// scenarioName gives the name that the traces carry for the one of the command line.
func scenarioName(argument string) string {
	if argument == "common" {
		return "runtime-window"
	}
	return "runtime-window-" + argument
}
