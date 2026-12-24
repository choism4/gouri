// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Command runtime-window takes the port of tauri-runtime-wry through a fixed list of steps with real
// windows, and compares its trace with that of the original. See README.md.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
)

// scenarioNames are the names in the traces.
var scenarioNames = map[string]string{"common": "runtime-window", "macos": "runtime-window-macos", "document": "runtime-window-document-macos"}

func scenarioName() string {
	if runtime.GOOS == "linux" && os.Getenv("GOURI_PROBE_WEBKITGTK") == "1" {
		return "runtime-window-webkitgtk"
	}
	return "runtime-window"
}

func resolvedScenarioName(scenario string) string {
	if scenario == "common" {
		return scenarioName()
	}
	return scenarioNames[scenario]
}

func main() {
	args := os.Args[1:]
	scenario := "common"
	if n := len(args) - 1; n >= 2 && scenarioNames[args[n]] != "" {
		args, scenario = args[:n], args[n]
	}
	if len(args) == 3 && args[0] == "compare" {
		os.Exit(compareDirs(resolvedScenarioName(scenario), args[1], args[2]))
	}
	run := 1
	if len(args) == 2 {
		n, err := strconv.Atoi(args[1])
		if err != nil {
			args = nil
		}
		run = n
	}
	if len(args) == 0 || len(args) > 2 {
		fmt.Fprintf(os.Stderr, "usage: %[1]s FILE [RUN [common|macos|document]]\n       %[1]s compare TAURI-DIR GOURI-DIR [common|macos|document]\n", filepath.Base(os.Args[0]))
		os.Exit(2)
	}
	if os.Getenv("GOURI_GUI_TESTS") != "1" {
		fmt.Fprintln(os.Stderr, "this opens windows: set GOURI_GUI_TESTS=1 on a machine that is made for it")
		os.Exit(2)
	}
	record(args[0], run, scenario)
}
