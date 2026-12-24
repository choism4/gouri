// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// The application that finds out who may call a command, with the real web view of the simulator.
package main

import (
	"os"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	rw "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/port/reference/runtime-window/document"
)

func runDocument() {
	log := func(line string) {
		record(line)
		// tao ignores a request to exit on iOS, and the test waits for the end of the application.
		if _, step, _ := strings.Cut(line, " "); strings.HasPrefix(step, "values") {
			os.Exit(0)
		}
	}
	created := func(c *tauri.Context) { c.IOSWebviewCreated = func(any) {} } // no plugin wants the handles
	if _, err := document.Run(rw.Type{System: rw.NativeSystem(loop)}, created, document.Check(log)); err != nil {
		panic(err)
	}
}
