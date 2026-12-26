// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-log 2.10.2, src/lib.rs (RotatingFile and what its settings are).

package tauripluginlog

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// KeepAll is RotationStrategy::KeepAll. Zero is KeepOne, and another number is KeepSome.
const KeepAll = -1

// rotatingFile is RotatingFile: it begins a new file when the old one would get too large.
type rotatingFile struct {
	dir, name   string
	path        string
	maxSize     uint64
	size        uint64
	keep        int
	now         func() time.Time
	rotateFirst bool // FileOpenStrategy::Rotate
	file        *os.File
	buffer      []byte
}

func (f *rotatingFile) open() error {
	file, err := os.OpenFile(f.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return errors.Join(err, file.Close())
	}
	f.file, f.size = file, uint64(max(info.Size(), 0)) //nolint:gosec // is not negative
	return nil
}

// start is what RotatingFile::new does with the file.
func (f *rotatingFile) start() error {
	// with_extension: a name with a dot loses what comes after its last one.
	stem := f.name
	if i := strings.LastIndexByte(stem, '.'); i > 0 {
		stem = stem[:i]
	}
	f.path = filepath.Join(f.dir, stem+".log")
	if err := f.open(); err != nil {
		return err
	}
	if f.size >= f.maxSize || f.size > 0 && f.rotateFirst {
		if err := f.rotate(); err != nil {
			return err
		}
	}
	if f.keep > 0 {
		return f.removeOld(f.keep)
	}
	return nil
}

func (f *rotatingFile) rotate() error {
	if f.file != nil {
		_ = f.file.Close()
		f.file = nil
	}
	if _, err := os.Stat(f.path); err == nil {
		if f.keep > 0 {
			// removeOld does not count the file in use: this makes room for it.
			if err := f.removeOld(f.keep - 1); err != nil {
				return err
			}
		}
		if f.keep == 0 {
			err = os.Remove(f.path)
		} else {
			err = f.rename()
		}
		if err != nil {
			return err
		}
	}
	return f.open()
}

// removeOld removes the oldest files, without the one in use, until there are only keep.
func (f *rotatingFile) removeOld(keep int) error {
	entries, err := os.ReadDir(f.dir)
	if err != nil {
		return err
	}
	type old struct{ name, date string }
	var files []old
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), f.name+"_")
		if !ok || e.Name() == f.name+".log" {
			continue
		}
		date, ok := strings.CutSuffix(rest, ".log")
		if !ok {
			date, ok = strings.CutSuffix(rest, ".log.bak") // of older versions
		}
		if ok {
			files = append(files, old{e.Name(), date})
		}
	}
	slices.SortStableFunc(files, func(a, b old) int { return cmp.Compare(a.date, b.date) })
	for _, o := range files[:max(len(files)-keep, 0)] {
		if err := removeFile(filepath.Join(f.dir, o.name)); err != nil {
			return err
		}
	}
	return nil
}

// removeFile is fs::remove_file, which does not take a folder.
func removeFile(path string) error {
	if info, err := os.Lstat(path); err == nil && info.IsDir() {
		return &fs.PathError{Op: "remove", Path: path, Err: errors.New("is a directory")}
	}
	return os.Remove(path)
}

func (f *rotatingFile) rename() error {
	date := f.now().Format("2006-01-02_15-04-05")
	to := filepath.Join(f.dir, f.name+"_"+date+".log")
	if info, err := os.Stat(to); err == nil && info.Mode().IsRegular() {
		// Two in one second: the older one stays.
		for n := 1; ; n++ {
			to = filepath.Join(f.dir, fmt.Sprintf("%s_%s_%d.log", f.name, date, n))
			if _, err := os.Stat(to); err != nil {
				break
			}
		}
	}
	return os.Rename(f.path, to)
}

// Write writes a line. What could not be written comes with the next one.
func (f *rotatingFile) Write(line []byte) (int, error) {
	f.buffer = append(f.buffer, line...)
	if f.file == nil {
		if err := f.open(); err != nil {
			return 0, err
		}
	}
	if f.size != 0 && f.size+uint64(len(f.buffer)) > f.maxSize {
		if err := f.rotate(); err != nil {
			return 0, err
		}
	}
	if _, err := f.file.Write(f.buffer); err != nil {
		return 0, err
	}
	f.size += uint64(len(f.buffer))
	f.buffer = f.buffer[:0]
	return len(line), nil
}
