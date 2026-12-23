//go:build gouri_port

// SPDX-License-Identifier: Apache-2.0 OR MIT
package main

import (
	"github.com/choism4/gouri/internal/mobilecli"
	"io"
	"os"
)

func init() {
	for _, target := range []string{"android", "ios"} {
		subcommands[target] = func(args []string, out, diagnostics io.Writer) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}
			return mobilecli.Run(target, args, root, out, diagnostics)
		}
	}
	subcommands["icon"] = func(args []string, out, _ io.Writer) error {
		root, err := os.Getwd()
		if err != nil {
			return err
		}
		return mobilecli.RunIcon(args, root, out)
	}
}
