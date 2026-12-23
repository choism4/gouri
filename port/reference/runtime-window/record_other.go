// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (!linux || android) && !windows && (!darwin || ios)

package main

import (
	"fmt"
	"os"
)

func record(string, int, string) {
	fmt.Fprintln(os.Stderr, "the runtime is for Linux, macOS and Windows so far")
	os.Exit(2)
}
