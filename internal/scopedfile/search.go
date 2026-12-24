//go:build (darwin && !ios) || linux

package scopedfile

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// os.OpenRoot requires read permission. For a search-only directory keep
// the search descriptor and operate on a single entry relative to it.
type searchDir struct{ *os.File }

func searchParent(f *os.File, err error) (parent, error) {
	if !errors.Is(err, os.ErrPermission) {
		f.Close()
		return nil, err
	}
	return &searchDir{f}, nil
}

func (d *searchDir) Rename(old, name string) error { return renameBetween(d.File, old, d.File, name) }
func (d *searchDir) Remove(name string) error {
	err := d.unlink(name, false)
	if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EISDIR) {
		if info, e := d.Lstat(name); e == nil && info.IsDir() {
			return d.unlink(name, true)
		}
	}
	return err
}

func (d *searchDir) RemoveAll(name string) error {
	err := d.Remove(name)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if !errors.Is(err, syscall.ENOTEMPTY) {
		return err
	}
	child, err := d.openChild(name)
	if err != nil {
		return err
	}
	defer child.Close()
	dir, err := checkedRoot(filepath.Join(d.Name(), name), child)
	if err != nil {
		return err
	}
	defer dir.Close()
	entries, err := child.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := dir.RemoveAll(entry); err != nil {
			return err
		}
	}
	return d.unlink(name, true)
}

func (d *searchDir) openChild(name string) (*os.File, error) {
	return d.OpenFile(name, directoryFlag|syscall.O_NOFOLLOW, 0)
}
