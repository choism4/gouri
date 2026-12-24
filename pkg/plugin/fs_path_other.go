//go:build !darwin && !windows

package plugin

func diskPath(path string) (string, error) { return path, nil }
func validFSPath(string) bool              { return true }
