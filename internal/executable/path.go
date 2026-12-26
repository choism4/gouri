// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package executable finds the program that is running.
package executable

// Path is what os.Executable should be. On some Macs os.Executable fails with "cannot find executable path".
func Path() (string, error) { return path() }
