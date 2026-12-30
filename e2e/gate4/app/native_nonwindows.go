//go:build !darwin && !windows

package main

import "runtime"

func probeState() (any, error) {
	return map[string]any{"os": runtime.GOOS}, nil
}
