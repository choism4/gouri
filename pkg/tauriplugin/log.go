// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriplugin

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/fern"
)

// Tauri has these two levels, and log/slog has no names for them.
const (
	LogLevelTrace = slog.LevelDebug - 4
	LogLevelOff   = slog.LevelError + 4 // for LogLevel and LogLevelFor: nothing is written
)

// LogRecord is a line of the log. The Target is the package that writes it, or webview for a page, with the place in its
// script after ::.
type LogRecord struct {
	Level   slog.Level
	Target  string
	Message string
}

// LevelName returns the label used by log::Level in Rust format strings,
// including TRACE below DEBUG.
func (r LogRecord) LevelName() string { return fern.LevelName(r.Level) }

// LogSource carries the optional source fields of a log record. A webview
// can supply File and Line. A Go log call can also have a ModulePath.
type LogSource fern.Source

// KeyValue reads a string attribute supplied by the webview. A formatter
// can distinguish an absent key from an empty value. As in fern, a target
// formatter sees a new record after the application formatter finishes.
func (s LogSource) KeyValue(key string) (string, bool) {
	return fern.Source(s).KeyValue(key)
}

// KeyValueOr returns fallback only for an absent key.
func (s LogSource) KeyValueOr(key, fallback string) string {
	if value, ok := s.KeyValue(key); ok {
		return value
	}
	return fallback
}

// KeyCount returns the number of attributes on this record.
func (s LogSource) KeyCount() int { return fern.Source(s).KeyCount() }

// FileOr returns the file name, including an explicitly supplied empty name.
func (s LogSource) FileOr(fallback string) string {
	if s.HasFile {
		return s.File
	}
	return fallback
}

// LineOr returns the line number, including an explicitly supplied zero.
func (s LogSource) LineOr(fallback uint32) uint32 {
	if s.HasLine {
		return s.Line
	}
	return fallback
}

// ModulePathOr returns the caller package when available.
func (s LogSource) ModulePathOr(fallback string) string {
	if s.HasModulePath {
		return s.ModulePath
	}
	return fallback
}

func messageFormatter(fn func(LogRecord) string) func(LogRecord, LogSource) string {
	if fn == nil {
		return nil
	}
	return func(r LogRecord, _ LogSource) string { return fn(r) }
}

// LogTarget is a place for the log. LogStdout, LogStderr, LogDir, LogFolder, LogWebview and LogHandler make one.
type LogTarget struct {
	kind      logKind
	path      string
	file      string
	handler   slog.Handler
	formatter func(LogRecord, LogSource) string
	filters   []func(level slog.Level, target string) bool
}

type logKind int

const (
	logStdout logKind = iota
	logStderr
	logFolder
	logDir
	logWebview
	logHandler
)

func LogStdout() LogTarget { return LogTarget{kind: logStdout} }

func LogStderr() LogTarget { return LogTarget{kind: logStderr} }

// LogDir is a file in the log folder of the application. An empty name is the name of the application.
func LogDir(file string) LogTarget { return LogTarget{kind: logDir, file: file} }

// LogFolder is a file in another folder, which is made if it does not exist.
func LogFolder(path, file string) LogTarget {
	return LogTarget{kind: logFolder, path: path, file: file}
}

// LogWebview sends the lines to the pages, for attachConsole and attachLogger of @tauri-apps/plugin-log.
func LogWebview() LogTarget { return LogTarget{kind: logWebview} }

// LogHandler gives the lines to a handler of log/slog.
func LogHandler(h slog.Handler) LogTarget { return LogTarget{kind: logHandler, handler: h} }

// Filter lets only the lines through for which fn returns true.
func (t LogTarget) Filter(fn func(level slog.Level, target string) bool) LogTarget {
	t.filters = append(t.filters[:len(t.filters):len(t.filters)], fn)
	return t
}

// Format makes the lines of this place. The message already has the format of LogFormat.
func (t LogTarget) Format(fn func(LogRecord) string) LogTarget {
	return t.FormatWithSource(messageFormatter(fn))
}

// FormatWithSource also gives the target formatter the original source location.
func (t LogTarget) FormatWithSource(fn func(LogRecord, LogSource) string) LogTarget {
	t.formatter = fn
	return t
}

type targetLevel struct {
	target string
	level  slog.Level
}

type logOptions struct {
	targets     *[]LogTarget
	level       *slog.Level
	levels      []targetLevel
	filters     []func(level slog.Level, target string) bool
	formatter   func(LogRecord, LogSource) string
	local       *bool
	colors      *LogColors
	keep        *int
	maxSize     *uint64
	rotateFirst bool
	skipLogger  bool
}

// LogTargets replaces the places for the log. The default is LogStdout() and LogDir("").
func LogTargets(targets ...LogTarget) LogOption {
	return func(o *logOptions) { o.targets = &targets }
}

// AddLogTarget appends a destination to the current list, including the
// standard destinations if LogTargets has not been called.
func AddLogTarget(target LogTarget) LogOption {
	return func(o *logOptions) {
		var current []LogTarget
		if o.targets == nil {
			current = []LogTarget{LogStdout(), LogDir("")}
		} else {
			current = *o.targets
		}
		targets := append(current[:len(current):len(current)], target)
		o.targets = &targets
	}
}

// LogLevel leaves out what is less important than level. The default is LogLevelTrace.
func LogLevel(level slog.Level) LogOption {
	return func(o *logOptions) { o.level = &level }
}

// LogLevelFor is LogLevel for a package and those below it, or for webview.
func LogLevelFor(target string, level slog.Level) LogOption {
	return func(o *logOptions) { o.levels = append(o.levels, targetLevel{target, level}) }
}

// LogFilter lets only the lines through for which fn returns true.
func LogFilter(fn func(level slog.Level, target string) bool) LogOption {
	return func(o *logOptions) { o.filters = append(o.filters, fn) }
}

// LogFormat makes the lines. The default is [2026-01-31][12:00:00][target][LEVEL] message, with the time in UTC.
func LogFormat(fn func(LogRecord) string) LogOption {
	return LogFormatWithSource(messageFormatter(fn))
}

// LogFormatWithSource gives the formatter the log record and its source location.
func LogFormatWithSource(fn func(LogRecord, LogSource) string) LogOption {
	return func(o *logOptions) { o.formatter, o.colors = fn, nil }
}

// LogClearFormat corresponds to clear_format. It leaves the message
// intact, including whitespace, even when another option set a formatter.
func LogClearFormat() LogOption {
	return LogFormat(func(r LogRecord) string { return r.Message })
}

func logTimezone(local bool) LogOption {
	return func(o *logOptions) {
		// The timezone also sets the line format. A later formatter
		// can replace it without changing file rotation timestamps.
		o.local, o.formatter, o.colors = &local, nil, nil
	}
}

// LogLocalTime uses the time of the computer in the lines and in the names of old files. Like Tauri it also puts the
// level before the target.
func LogLocalTime() LogOption {
	return logTimezone(true)
}

// LogUTC explicitly selects UTC and puts the level before the target,
// matching timezone_strategy(UseUtc). Omitting it uses UTC with target first.
func LogUTC() LogOption {
	return logTimezone(false)
}

// LogColor is a colour in a terminal.
type LogColor int

// The colours have the numbers of ANSI.
const (
	LogBlack LogColor = iota + 30
	LogRed
	LogGreen
	LogYellow
	LogBlue
	LogMagenta
	LogCyan
	LogWhite
)

const (
	LogBrightBlack LogColor = iota + 90
	LogBrightRed
	LogBrightGreen
	LogBrightYellow
	LogBrightBlue
	LogBrightMagenta
	LogBrightCyan
	LogBrightWhite
)

// LogColors are the colours of the levels. The ones that are not set are red for Error, yellow for Warn and white.
type LogColors struct{ Error, Warn, Info, Debug, Trace LogColor }

// LogInColors gives the names of the levels a colour, and puts them before the target. As in Tauri, the file gets the
// codes of the colours too.
func LogInColors(colors LogColors) LogOption {
	return func(o *logOptions) { o.colors, o.formatter = &colors, nil }
}

// LogMaxFileSize is the number of bytes after which a file is full. The default is 40000.
func LogMaxFileSize(bytes uint64) LogOption {
	return func(o *logOptions) { o.maxSize = &bytes }
}

// KeepLogs is the number of full files to keep. With a negative number all of them stay. The default is 0: a new file
// replaces the full one.
func KeepLogs(files int) LogOption {
	return func(o *logOptions) { o.keep = &files }
}

// NewLogOnStart begins a file at each start of the application.
func NewLogOnStart() LogOption {
	return func(o *logOptions) { o.rotateFirst = true }
}

// KeepDefaultLogger leaves slog.Default() as it is and writes to it what comes from the pages. The other options have no
// effect then. It is skip_logger of Tauri.
func KeepDefaultLogger() LogOption {
	return func(o *logOptions) { o.skipLogger = true }
}
