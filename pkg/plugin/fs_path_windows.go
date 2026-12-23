package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func validFSPath(path string) bool {
	path = filepath.FromSlash(path)
	vol := filepath.VolumeName(path)
	if strings.HasPrefix(vol, `\\?`) || strings.HasPrefix(vol, `\\.`) || strings.HasPrefix(vol, `\??`) {
		return false
	}
	for _, part := range strings.Split(path[len(vol):], `\`) {
		if part == "" || part == "." || part == ".." {
			continue
		}
		if !filepath.IsLocal(part) || strings.ContainsAny(part, ":*?") || strings.TrimRight(part, " .") != part {
			return false
		}
	}
	return true
}

// FindFirstFile returns the long directory entry name even for an 8.3 lookup.
func diskPath(path string) (string, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	var data syscall.Win32finddata
	handle, err := syscall.FindFirstFile(name, &data)
	if err != nil {
		return "", err
	}
	syscall.FindClose(handle)
	long := syscall.UTF16ToString(data.FileName[:])
	if long == "" {
		return "", os.ErrInvalid
	}
	return filepath.Join(filepath.Dir(path), long), nil
}
