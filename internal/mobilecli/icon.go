// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package mobilecli

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/tauricli/icon"
)

// RunIcon dispatches `gouri icon` (tauri-cli 2.12.6 src/icon.rs) behind gouri_port.
func RunIcon(args []string, root string, out io.Writer) error {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, err := fmt.Fprintln(out, "gouri icon [input] [-o|--output <dir>] [-p|--png <sizes>] [--ios-color <color>] [--fit <cover|contain>]")
			return err
		}
	}
	opts, err := icon.ParseOptions(args)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(opts.Input) {
		opts.Input = filepath.Join(root, opts.Input)
	}
	if opts.Output != "" && !filepath.IsAbs(opts.Output) {
		opts.Output = filepath.Join(root, opts.Output)
	}
	return icon.Run(opts, filepath.Join(root, "icons"), func(action, msg string) {
		fmt.Fprintf(out, "gouri icon [%s]: %s\n", action, msg)
	})
}
