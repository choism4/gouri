// Copyright (c) 2014-2017 David Ross
// SPDX-License-Identifier: MIT
//
// Translated from fern 0.7.1, src/builders.rs and src/log_impl.rs.

// Package fern translates what tauri-plugin-log uses of fern 0.7.1: lines of a log on their way to several outputs.
package fern

import (
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"os"
	"strings"
	"sync"
)

// The levels that log/slog has no names for.
const (
	LevelTrace = slog.LevelDebug - 4
	LevelOff   = slog.LevelError + 4 // no record has it
)

// LevelName is the Display of log::Level.
func LevelName(l slog.Level) string {
	switch {
	case l < slog.LevelDebug:
		return "TRACE"
	case l < slog.LevelInfo:
		return "DEBUG"
	case l < slog.LevelWarn:
		return "INFO"
	case l < slog.LevelError:
		return "WARN"
	}
	return "ERROR"
}

// Source preserves the optional fields of a log::Record, including explicit
// zero line numbers and empty filenames.
type Source struct {
	File, ModulePath                string
	Line                            uint32
	HasFile, HasModulePath, HasLine bool
	values                          *map[string]string
}

// WithKeyValues supplies the original record's borrowed string attributes.
// A formatter can read them but must not modify them.
func (s Source) WithKeyValues(values *map[string]string) Source {
	s.values = values
	return s
}

func (s Source) KeyValue(key string) (string, bool) {
	if s.values == nil {
		return "", false
	}
	value, ok := (*s.values)[key]
	return value, ok
}

func (s Source) KeyCount() int {
	if s.values == nil {
		return 0
	}
	return len(*s.values)
}

// Record is log::Record. The Message changes on the way when there is a format.
type Record struct {
	Level   slog.Level
	Target  string // the package that has written it, or webview
	Message string
	Source  Source
}

type (
	Filter func(level slog.Level, target string) bool
	Format func(Record) string
	Output func(Record)
)

// Dispatch is Dispatch. The zero value lets everything through.
type Dispatch struct {
	level   *slog.Level
	levels  map[string]slog.Level
	format  Format
	filters []Filter
	outputs []Output
}

// Level is the least level of the targets that LevelFor does not name.
func (d *Dispatch) Level(l slog.Level) { d.level = &l }

func (d *Dispatch) LevelFor(target string, l slog.Level) {
	d.levels = maps.Clone(d.levels)
	if d.levels == nil {
		d.levels = map[string]slog.Level{}
	}
	d.levels[target] = l
}

func (d *Dispatch) Filter(f Filter) { d.filters = append(d.filters, f) }

// Format replaces the format. No output gets the message without it.
func (d *Dispatch) Format(f Format) { d.format = f }

func (d *Dispatch) Chain(o Output) { d.outputs = append(d.outputs, o) }

// Log gives a record to the outputs.
func (d *Dispatch) Log(r Record) {
	if !d.Enabled(r.Level, r.Target) {
		return
	}
	if d.format != nil {
		r.Message = d.format(r)
		// fern builds a new record after finish. It copies the source
		// location and metadata, but not the original key-value source.
		r.Source.values = nil
	}
	for _, o := range d.outputs {
		o(r)
	}
}

func (d *Dispatch) Enabled(level slog.Level, target string) bool {
	least, ok := d.levelOf(target)
	if !ok {
		least = math.MinInt
		if d.level != nil {
			least = *d.level
		}
	}
	if level < least || least >= LevelOff {
		return false
	}
	for _, f := range d.filters {
		if !f(level, target) {
			return false
		}
	}
	return true
}

// levelOf finds the level of the target or of what it belongs to: a::b::c, a::b and then a. The names of packages in Go
// have a slash between their parts.
func (d *Dispatch) levelOf(target string) (slog.Level, bool) {
	// A webview target contains a location, which can be a file path or
	// URL. In a Rust target only :: separates modules. Slashes separate
	// Go import paths, which cannot contain colons.
	goPackage := !strings.Contains(target, ":")
	for len(d.levels) > 0 {
		if l, ok := d.levels[target]; ok {
			return l, true
		}
		i := strings.LastIndex(target, "::")
		if goPackage {
			i = strings.LastIndexByte(target, '/')
		}
		if i < 0 {
			break
		}
		target = target[:i]
	}
	return 0, false
}

// Writer writes lines, one at a time. An error goes to stderr together with the line, as fern does.
func Writer(w io.Writer) Output {
	var mu sync.Mutex
	return func(r Record) {
		mu.Lock()
		defer mu.Unlock()
		if _, err := io.WriteString(w, r.Message+"\n"); err != nil {
			fmt.Fprintf(os.Stderr, "Error performing logging.\n\tattempted to log: %s\n\tlogging error: %v\n", r.Message, err)
		}
	}
}

// Std writes lines to stdout or stderr. An application without a console on Windows has neither, which is not an error.
func Std(f *os.File) Output {
	var mu sync.Mutex
	return func(r Record) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = f.WriteString(r.Message + "\n")
	}
}

// Least is the least level that any target can have, which into_log returns for log::set_max_level.
func (d *Dispatch) Least() slog.Level {
	least := slog.Level(math.MinInt)
	if d.level != nil {
		least = *d.level
	}
	for _, l := range d.levels {
		least = min(least, l)
	}
	return least
}
