// Package scopedfile performs file operations on checked absolute names.
package scopedfile

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type parent interface {
	Close() error
	Mkdir(string, os.FileMode) error
	Lstat(string) (os.FileInfo, error)
	OpenFile(string, int, os.FileMode) (*os.File, error)
	Rename(string, string) error
	Remove(string) error
	RemoveAll(string) error
}

func parentRoot(dir string) (parent, error) {
	f, err := Open(dir, searchFlag, 0)
	if err != nil {
		return nil, err
	}
	root, err := checkedRoot(dir, f)
	if err != nil {
		return searchParent(f, err)
	}
	f.Close()
	return root, nil
}

// os.Root has no constructor taking an open descriptor. Compare identities
// before using the root so a second lookup cannot silently change parents.
func checkedRoot(dir string, f *os.File) (*os.Root, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	actual, err := root.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		root.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("directory identity changed")
	}
	return root, nil
}

func Mkdir(path string, mode os.FileMode, recursive bool) error {
	if recursive {
		f, err := Open(path, searchFlag, 0)
		if err == nil {
			defer f.Close()
			info, e := f.Stat()
			if e != nil {
				return e
			}
			if info.IsDir() {
				return nil
			}
			return os.ErrExist
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	dir := filepath.Dir(path)
	if dir == path {
		return os.ErrExist
	}
	if recursive {
		if err := Mkdir(dir, mode, true); err != nil {
			return err
		}
	}
	parent, err := parentRoot(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	err = parent.Mkdir(filepath.Base(path), mode)
	if recursive && errors.Is(err, os.ErrExist) {
		info, e := parent.Lstat(filepath.Base(path))
		if e == nil && info.IsDir() {
			return nil
		}
	}
	return err
}

func Remove(path string, recursive bool) error {
	if filepath.Dir(path) == path {
		return os.ErrPermission
	}
	root, err := parentRoot(filepath.Dir(path))
	if err != nil {
		if recursive && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer root.Close()
	if recursive {
		return root.RemoveAll(filepath.Base(path))
	}
	return root.Remove(filepath.Base(path))
}

func Rename(old, name string) error {
	a, b := filepath.Dir(old), filepath.Dir(name)
	if a == old || b == name {
		return os.ErrPermission
	}
	if a == b {
		root, err := parentRoot(a)
		if err != nil {
			return err
		}
		defer root.Close()
		return root.Rename(filepath.Base(old), filepath.Base(name))
	}
	from, err := Open(a, searchFlag, 0)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := Open(b, searchFlag, 0)
	if err != nil {
		return err
	}
	defer to.Close()
	return renameBetween(from, filepath.Base(old), to, filepath.Base(name))
}

func WriteAtomic(path string, data []byte, mode os.FileMode) error {
	root, err := parentRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	name := ".gouri-fs-" + rand.Text()
	tmp, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = root.Remove(name)
		}
	}()
	if err = verifyName(tmp, filepath.Join(filepath.Dir(path), name)); err != nil {
		tmp.Close()
		return err
	}
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(mode)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = root.Rename(name, filepath.Base(path))
	}
	return err
}

// Lstat uses the checked parent even for metadata-only operations.
func Lstat(path string) (os.FileInfo, error) {
	dir := filepath.Dir(path)
	if dir == path {
		return os.Lstat(path)
	}
	root, err := parentRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Lstat(filepath.Base(path))
}

func ReadDir(path string) ([]os.DirEntry, error) {
	f, err := Open(path, os.O_RDONLY|directoryFlag, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, err
}
