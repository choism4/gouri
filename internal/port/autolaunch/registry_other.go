//go:build !windows

package autolaunch

func nativeRegistry(Version) registry { return nil }
