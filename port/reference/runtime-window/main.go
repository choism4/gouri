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
	if len(args) == 3 && args[0] == "compare" {
		os.Exit(compareDirs(args[1], args[2]))
	}
	run, scenario := 1, "common"
	if len(args) == 3 && (args[2] == "common" || args[2] == "macos") {
		args, scenario = args[:2], args[2]
	}
	if len(args) == 2 {
		n, err := strconv.Atoi(args[1])
		if err != nil {
			args = nil
		}
		run = n
	}
	if len(args) == 0 || len(args) > 2 {
		fmt.Fprintf(os.Stderr, "usage: %[1]s FILE [RUN [common|macos]]\n       %[1]s compare TAURI-DIR GOURI-DIR\n", filepath.Base(os.Args[0]))
		os.Exit(2)
	}
	if os.Getenv("GOURI_GUI_TESTS") != "1" {
		fmt.Fprintln(os.Stderr, "this opens windows: set GOURI_GUI_TESTS=1 on a machine that is made for it")
		os.Exit(2)
	}
	record(args[0], run, scenario)
}
