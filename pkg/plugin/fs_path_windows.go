package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/choism4/gouri/internal/scopedfile"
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

func canonicalRoot(root string) (string, error) {
	if filepath.VolumeName(root) == "" {
		return root, nil
	}
	return scopedfile.FinalDirectory(root)
}

func findEntry(path string) (syscall.Win32finddata, error) {
	var data syscall.Win32finddata
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return data, err
	}
	handle, err := syscall.FindFirstFile(name, &data)
	if err != nil {
		return data, err
	}
	syscall.FindClose(handle)
	return data, nil
}

const mountPointTag = 0xa0000003

func volumeMount(path string, data syscall.Win32finddata) (bool, error) {
	if data.Reserved0 != mountPointTag {
		return false, nil
	}
	target, err := os.Readlink(path)
	return strings.HasPrefix(target, `\\?\Volume{`), err
}

// Only name-surrogate tags redirect lookup. Cloud placeholders can be
// ordinary files or directories even when Go sets ModeIrregular.
func entryMode(path string, mode os.FileMode) (os.FileMode, error) {
	if mode&os.ModeIrregular == 0 {
		return mode, nil
	}
	data, err := findEntry(path)
	if err != nil {
		return 0, err
	}
	mounted, err := volumeMount(path, data)
	if err != nil {
		return 0, err
	}
	return reparseMode(mode, data.Reserved0, data.FileAttributes, mounted), nil
}

func reparseMode(mode os.FileMode, tag, attrs uint32, mounted bool) os.FileMode {
	const nameSurrogate = 0x20000000
	mode &^= os.ModeIrregular | os.ModeDir
	if tag&nameSurrogate != 0 && !mounted {
		return mode | os.ModeSymlink
	}
	if attrs&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return mode | os.ModeDir
	}
	return mode
}

// watchEntryInfo reuses the directory listing metadata (WIN32_FIND_DATA on
// Windows) so scanning a network share does not reopen every file via parentRoot.
func watchEntryInfo(_ string, entry os.DirEntry) (os.FileInfo, error) {
	return entry.Info()
}

// FindFirstFile returns the long directory entry name even for an 8.3 lookup.
func diskPath(path string) (string, error) {
	data, err := findEntry(path)
	if err != nil {
		return "", err
	}
	mounted, err := volumeMount(path, data)
	if err != nil {
		return "", err
	}
	if mounted {
		return scopedfile.FinalDirectory(path)
	}
	long := syscall.UTF16ToString(data.FileName[:])
	if long == "" {
		return "", os.ErrInvalid
	}
	return filepath.Join(filepath.Dir(path), long), nil
}
