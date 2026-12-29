// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-log 2.10.2, src/lib.rs and src/commands.rs.

// Package tauripluginlog translates tauri-plugin-log 2.10.2. log/slog has the place of the crate log.
package tauripluginlog

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/fern"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

//go:embed api-iife.js
var globalAPI string

// WebviewTarget is WEBVIEW_TARGET, the target of what the pages write. The place in the script follows after ::.
const WebviewTarget = "webview"

// logLevel is LogLevel.
type logLevel uint16

func levelOf(l slog.Level) logLevel {
	return logLevel(slices.Index([]string{"", "TRACE", "DEBUG", "INFO", "WARN", "ERROR"}, fern.LevelName(l))) //nolint:gosec // is 1 to 5
}

func (l logLevel) level() slog.Level {
	return [...]slog.Level{1: fern.LevelTrace, slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError}[l]
}

func (l *logLevel) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	var n uint16
	if err := ipc.DecodeValue(v, &n); err != nil {
		return err
	}
	if n < 1 || n > 5 {
		return fmt.Errorf("invalid value: %d, expected one of: 1, 2, 3, 4, 5", n)
	}
	*l = logLevel(n)
	return nil
}

// Kind is TargetKind.
type Kind int

const (
	Stdout Kind = iota
	Stderr
	Folder // Path
	LogDir
	Webview
	Handler // TargetKind::Dispatch
)

// Target is Target.
type Target struct {
	Kind     Kind
	Path     string
	FileName string // without its extension; empty for the name of the application
	Handler  slog.Handler
	Filters  []fern.Filter
	Format   fern.Format
}

// Builder is Builder.
type Builder struct {
	dispatch    fern.Dispatch
	keep        int
	now         func() time.Time
	rotateFirst bool
	maxSize     uint64
	targets     []Target
	skipLogger  bool
}

const timeFormat = "[2006-01-02][15:04:05]"

func utc() time.Time { return time.Now().UTC() }

func NewBuilder() *Builder {
	b := &Builder{now: utc, maxSize: 40_000, targets: []Target{{Kind: Stdout}, {Kind: LogDir}}}
	return b.Format(func(r fern.Record) string {
		return fmt.Sprintf("%s[%s][%s] %s", utc().Format(timeFormat), r.Target, fern.LevelName(r.Level), r.Message)
	})
}

// Rotation says what happens with a full file: KeepAll, 0 for KeepOne, or the number of files for KeepSome.
func (b *Builder) Rotation(keep int) *Builder { b.keep = keep; return b }

// LocalTime is timezone_strategy. Like upstream it also replaces the format, with one that has the level first.
func (b *Builder) LocalTime(local bool) *Builder {
	b.now = utc
	if local {
		b.now = time.Now
	}
	now := b.now
	return b.Format(func(r fern.Record) string {
		return fmt.Sprintf("%s[%s][%s] %s", now().Format(timeFormat), fern.LevelName(r.Level), r.Target, r.Message)
	})
}

// RotateFirst is file_open_strategy: each start of the application begins a file.
func (b *Builder) RotateFirst(on bool) *Builder { b.rotateFirst = on; return b }

func (b *Builder) MaxFileSize(n uint64) *Builder { b.maxSize = n; return b }

func (b *Builder) Format(f fern.Format) *Builder { b.dispatch.Format(f); return b }

// Colors are the colours of the levels in a terminal, as numbers of ANSI for the foreground. It is
// fern::colors::ColoredLevelConfig, whose own colours stand for 0.
type Colors struct{ Error, Warn, Info, Debug, Trace int }

func (c Colors) paint(l slog.Level) string {
	color, own := c.Trace, 37
	switch {
	case l >= slog.LevelError:
		color, own = c.Error, 31
	case l >= slog.LevelWarn:
		color, own = c.Warn, 33
	case l >= slog.LevelInfo:
		color = c.Info
	case l >= slog.LevelDebug:
		color = c.Debug
	}
	return fmt.Sprintf("\x1b[%dm%s\x1b[0m", cmp.Or(color, own), fern.LevelName(l))
}

// WithColors is with_colors. Like LocalTime it replaces the format; call it after LocalTime.
func (b *Builder) WithColors(c Colors) *Builder {
	enableColors()
	now := b.now
	return b.Format(func(r fern.Record) string {
		return fmt.Sprintf("%s[%s][%s] %s", now().Format(timeFormat), c.paint(r.Level), r.Target, r.Message)
	})
}

func (b *Builder) Level(l slog.Level) *Builder { b.dispatch.Level(l); return b }

func (b *Builder) LevelFor(target string, l slog.Level) *Builder {
	b.dispatch.LevelFor(target, l)
	return b
}

func (b *Builder) Filter(f fern.Filter) *Builder { b.dispatch.Filter(f); return b }

func (b *Builder) Targets(t ...Target) *Builder { b.targets = t; return b }

// SkipLogger is skip_logger: nothing is made, and what the pages write goes to slog.Default().
func (b *Builder) SkipLogger() *Builder { b.skipLogger = true; return b }

// host is what the plugin uses of the application.
type host interface {
	name() string
	logDir() (string, error)
	emit(event string, payload any) error
}

type appHost struct{ app *tauri.AppHandle }

func (h appHost) name() string                         { return h.app.PackageInfo().Name }
func (h appHost) logDir() (string, error)              { return h.app.Path().AppLogDir() }
func (h appHost) emit(event string, payload any) error { return h.app.Emit(event, payload) }

// acquireLogger is acquire_logger.
func (b *Builder) acquireLogger(app host) (*fern.Dispatch, error) {
	all := b.dispatch
	for _, t := range b.targets {
		one := &fern.Dispatch{}
		for _, f := range t.Filters {
			one.Filter(f)
		}
		one.Format(t.Format)
		switch t.Kind {
		case Stdout:
			one.Chain(fern.Std(os.Stdout))
		case Stderr:
			one.Chain(fern.Std(os.Stderr))
		case Folder, LogDir:
			dir := t.Path
			if t.Kind == LogDir {
				var err error
				if dir, err = app.logDir(); err != nil {
					return nil, err
				}
			}
			if err := os.MkdirAll(dir, 0o777); err != nil {
				return nil, err
			}
			file := &rotatingFile{dir: dir, name: cmp.Or(t.FileName, app.name()), maxSize: b.maxSize, keep: b.keep, now: b.now, rotateFirst: b.rotateFirst}
			if err := file.start(); err != nil {
				return nil, err
			}
			one.Chain(fern.Writer(file))
		case Webview:
			one.Chain(webview(app))
		case Handler:
			one.Chain(func(r fern.Record) { pass(t.Handler, r) })
		}
		all.Chain(one.Log)
	}
	return &all, nil
}

type recordPayload struct {
	Message string   `json:"message"`
	Level   logLevel `json:"level"`
}

// webview sends the event log://log. Whoever writes a line does not wait for it, and the events keep their order.
func webview(app host) fern.Output {
	var mu sync.Mutex
	var waiting []recordPayload
	sending := false
	send := func() {
		for {
			mu.Lock()
			if len(waiting) == 0 {
				sending = false
				mu.Unlock()
				return
			}
			next := waiting[0]
			waiting = waiting[1:]
			mu.Unlock()
			_ = app.emit("log://log", next)
		}
	}
	return func(r fern.Record) {
		mu.Lock()
		defer mu.Unlock()
		waiting = append(waiting, recordPayload{r.Message, levelOf(r.Level)})
		if !sending {
			sending = true
			go send()
		}
	}
}

func pass(h slog.Handler, r fern.Record, args ...any) {
	if ctx := context.Background(); h.Enabled(ctx, r.Level) {
		record := slog.NewRecord(time.Now(), r.Level, r.Message, 0)
		record.Add("target", r.Target)
		record.Add(args...)
		_ = h.Handle(ctx, record)
	}
}

func (b *Builder) Build() *tauri.Plugin {
	p := &plugin{}
	return &tauri.Plugin{
		Name:      "log",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{"log": p.log}, "log"),
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			if b.skipLogger {
				return nil
			}
			var err error
			if p.logger, err = b.acquireLogger(appHost{app}); err == nil {
				slog.SetDefault(slog.New(&handler{log: p.logger})) // attach_logger
			}
			return err
		},
	}
}

type plugin struct {
	logger *fern.Dispatch // nil after SkipLogger
}

// The target is visible in the default log format and in target filters.
func webviewTarget(version string, location *plugincommand.BorrowedStr) string {
	if location == nil {
		return WebviewTarget
	}
	if v, err := semver.ParseVersion(version); err == nil && v.Major == 2 {
		switch {
		case v.Minor == 0 && v.Patch < 3:
			return string(*location)
		case v.Minor < 9 || v.Minor == 9 && v.Patch < 2:
			return WebviewTarget + ":" + string(*location)
		}
	}
	return WebviewTarget + "::" + string(*location)
}

func (p *plugin) log(c *plugincommand.Call) (any, error) {
	var level logLevel
	var message string
	var location, file *plugincommand.BorrowedStr
	var line *uint32
	var keyValues *map[string]string
	if err := c.Args("level", &level, "message", &message, "location", &location, "file", &file, "line", &line, "keyValues", &keyValues); err != nil {
		return nil, err
	}
	var version string
	if c.App != nil {
		version = c.App.PluginVersion("log")
	}
	r := fern.Record{Level: level.level(), Target: webviewTarget(version, location), Message: message}
	if p.logger != nil {
		r.Source = r.Source.WithKeyValues(keyValues)
		// location contributes to target. The JS command does not set module_path.
		if file != nil {
			r.Source.File, r.Source.HasFile = string(*file), true
		}
		if line != nil {
			r.Source.Line, r.Source.HasLine = *line, true
		}
		p.logger.Log(r)
		return nil, nil
	}
	var args []any
	if file != nil {
		args = append(args, "file", string(*file))
	}
	if line != nil {
		args = append(args, "line", *line)
	}
	if keyValues != nil {
		for _, k := range slices.Sorted(maps.Keys(*keyValues)) {
			args = append(args, k, (*keyValues)[k])
		}
	}
	pass(slog.Default().Handler(), r, args...)
	return nil, nil
}
