// Package log implements Gouri's Tauri v2 compatible logging plugin (`plugin:log|log`)
// in Pure Go (CGO_ENABLED=0) with level filtering, rotating file output, and custom sinks.
package log

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// PluginName is the identifier of the log plugin.
	PluginName = "log"

	// CmdLog is the standard Tauri v2 plugin-log IPC command.
	CmdLog = "plugin:log|log"
)

// Level matches Tauri v2 `@tauri-apps/plugin-log` LogLevel numeric values.
type Level int

const (
	// LevelTrace is the most verbose log level (1).
	LevelTrace Level = 1
	// LevelDebug is the debug log level (2).
	LevelDebug Level = 2
	// LevelInfo is the informational log level (3).
	LevelInfo Level = 3
	// LevelWarn is the warning log level (4).
	LevelWarn Level = 4
	// LevelError is the error log level (5).
	LevelError Level = 5
	// LevelOff disables log emission (6).
	LevelOff Level = 6
)

// String returns the uppercase name of the log level.
func (l Level) String() string {
	switch l {
	case LevelTrace:
		return "TRACE"
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return "OFF"
	}
}

// ParseLevel parses a case-insensitive level string ("trace".."error", "off").
func ParseLevel(s string) Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "trace":
		return LevelTrace
	case "debug":
		return LevelDebug
	case "info":
		return LevelInfo
	case "warn", "warning":
		return LevelWarn
	case "error":
		return LevelError
	case "off", "none":
		return LevelOff
	default:
		return LevelInfo
	}
}

// Record represents a structured log entry received from frontend or Go callers.
type Record struct {
	Timestamp time.Time         `json:"timestamp"`
	Level     Level             `json:"level"`
	Message   string            `json:"message"`
	Location  string            `json:"location,omitempty"`
	File      string            `json:"file,omitempty"`
	Line      int               `json:"line,omitempty"`
	KeyValues map[string]string `json:"keyValues,omitempty"`
}

// Sink receives structured log records after level filtering.
type Sink func(Record)

// Option configures a log Plugin.
type Option func(*Plugin)

// WithLevel sets the minimum log level emitted by the plugin (default LevelInfo).
func WithLevel(level Level) Option {
	return func(p *Plugin) {
		p.level = level
	}
}

// WithWriter configures an io.Writer destination (defaults to os.Stderr when no writer/file/sink is set).
func WithWriter(w io.Writer) Option {
	return func(p *Plugin) {
		if w != nil {
			p.writers = append(p.writers, w)
		}
	}
}

// WithFile appends formatted log lines to path with simple size-based rotation.
// If maxBytes <= 0, no rotation is performed. If maxBackups < 1, 1 backup is kept.
func WithFile(path string, maxBytes int64, maxBackups int) Option {
	return func(p *Plugin) {
		if trimmed := strings.TrimSpace(path); trimmed != "" {
			p.filePath = trimmed
			p.maxBytes = maxBytes
			p.maxBackups = maxBackups
		}
	}
}

// WithSink registers a structured callback invoked for every accepted log record.
func WithSink(sink Sink) Option {
	return func(p *Plugin) {
		if sink != nil {
			p.sinks = append(p.sinks, sink)
		}
	}
}

// Plugin implements Tauri v2 `plugin:log|log` IPC logging.
type Plugin struct {
	mu         sync.Mutex
	level      Level
	writers    []io.Writer
	sinks      []Sink
	filePath   string
	maxBytes   int64
	maxBackups int
	file       *os.File
	fileBytes  int64
	app        core.App
}

// New creates a new log Plugin configured with opts.
func New(opts ...Option) *Plugin {
	p := &Plugin{
		level: LevelInfo,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	if len(p.writers) == 0 && p.filePath == "" && len(p.sinks) == 0 {
		p.writers = []io.Writer{os.Stderr}
	}
	return p
}

// Name returns "log".
func (p *Plugin) Name() string {
	return PluginName
}

// Level returns the current minimum log level.
func (p *Plugin) Level() Level {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.level
}

// SetLevel updates the minimum log level at runtime.
func (p *Plugin) SetLevel(level Level) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.level = level
}

// Close closes any open rotating log file handle.
func (p *Plugin) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.file != nil {
		err := p.file.Close()
		p.file = nil
		return err
	}
	return nil
}

// Register binds plugin:log|log on app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", ipc.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
	portcommand.Plugin{To: app}.Bind(CmdLog, p.handleLog)
	return nil
}

// RegisterOnRouter binds plugin:log|log on r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", ipc.ErrCodeInvalidArgs)
	}
	portcommand.Plugin{To: r}.Bind(CmdLog, p.handleLog)
	return nil
}

type logArgs struct {
	Level     int               `json:"level"`
	Message   string            `json:"message"`
	Location  string            `json:"location"`
	File      string            `json:"file"`
	Line      int               `json:"line"`
	KeyValues map[string]string `json:"keyValues"`
}

func (p *Plugin) handleLog(_ context.Context, raw json.RawMessage) (any, error) {
	var args logArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, fmt.Errorf("%s: log arguments: %v", ipc.ErrCodeInvalidArgs, err)
		}
	}
	lvl := Level(args.Level)
	if lvl < LevelTrace || lvl > LevelError {
		lvl = LevelInfo
	}
	rec := Record{
		Timestamp: time.Now(),
		Level:     lvl,
		Message:   args.Message,
		Location:  args.Location,
		File:      args.File,
		Line:      args.Line,
		KeyValues: args.KeyValues,
	}
	p.Log(rec)
	return nil, nil
}

// Log writes a structured log record if rec.Level >= p.Level().
func (p *Plugin) Log(rec Record) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if rec.Level < p.level || p.level >= LevelOff {
		return
	}
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now()
	}

	line := formatRecord(rec)
	for _, w := range p.writers {
		_, _ = io.WriteString(w, line)
	}
	if p.filePath != "" {
		p.writeFileLocked(line)
	}
	for _, sink := range p.sinks {
		sink(rec)
	}
	if p.app != nil {
		_ = p.app.Emit("log://log", map[string]any{
			"level":   int(rec.Level),
			"message": rec.Message,
		})
	}
}

func formatRecord(rec Record) string {
	var b strings.Builder
	b.WriteString(rec.Timestamp.Format(time.RFC3339))
	b.WriteString(" [")
	b.WriteString(rec.Level.String())
	b.WriteByte(']')
	if rec.File != "" {
		b.WriteString(" [")
		b.WriteString(rec.File)
		if rec.Line > 0 {
			b.WriteString(fmt.Sprintf(":%d", rec.Line))
		}
		b.WriteByte(']')
	} else if rec.Location != "" {
		b.WriteString(" [")
		b.WriteString(rec.Location)
		b.WriteByte(']')
	}
	b.WriteByte(' ')
	b.WriteString(rec.Message)
	if !strings.HasSuffix(rec.Message, "\n") {
		b.WriteByte('\n')
	}
	return b.String()
}

func (p *Plugin) writeFileLocked(line string) {
	if p.file == nil {
		if err := os.MkdirAll(filepath.Dir(p.filePath), 0o755); err != nil {
			return
		}
		f, err := os.OpenFile(p.filePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		p.file = f
		if info, err := f.Stat(); err == nil {
			p.fileBytes = info.Size()
		}
	}
	if p.maxBytes > 0 && p.fileBytes+int64(len(line)) > p.maxBytes {
		p.rotateLocked()
	}
	if p.file == nil {
		return
	}
	n, err := io.WriteString(p.file, line)
	if err == nil {
		p.fileBytes += int64(n)
	}
}

func (p *Plugin) rotateLocked() {
	if p.file != nil {
		_ = p.file.Close()
		p.file = nil
	}
	backups := p.maxBackups
	if backups < 1 {
		backups = 1
	}
	for i := backups - 1; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", p.filePath, i)
		dst := fmt.Sprintf("%s.%d", p.filePath, i+1)
		_ = os.Rename(src, dst)
	}
	_ = os.Rename(p.filePath, fmt.Sprintf("%s.1", p.filePath))
	f, err := os.OpenFile(p.filePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	p.file = f
	p.fileBytes = 0
}
