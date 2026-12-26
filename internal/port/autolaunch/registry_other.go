//go:build !windows

package autolaunch

func nativeRegistry() registry { return nil }
