package log

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestPluginLogFilteringAndWriter(t *testing.T) {
	var buf bytes.Buffer
	var records []Record

	p := New(
		WithLevel(LevelInfo),
		WithWriter(&buf),
		WithSink(func(r Record) { records = append(records, r) }),
	)
	r := ipc.NewRouter()
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter failed: %v", err)
	}

	// Debug should be filtered out at LevelInfo.
	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "1",
		Cmd:  CmdLog,
		Args: json.RawMessage(`{"level":2,"message":"hidden debug","file":"frontend"}`),
	})
	if !resp.OK {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	if len(records) != 0 {
		t.Fatalf("expected 0 records at INFO for debug log, got %d", len(records))
	}

	// Error should pass and include file metadata.
	resp = r.Handle(context.Background(), core.InvokeRequest{
		ID:   "2",
		Cmd:  CmdLog,
		Args: json.RawMessage(`{"level":5,"message":"boom","file":"frontend","line":42}`),
	})
	if !resp.OK {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	if len(records) != 1 || records[0].Level != LevelError || records[0].Message != "boom" {
		t.Fatalf("unexpected records: %+v", records)
	}
	if !strings.Contains(buf.String(), "[ERROR] [frontend:42] boom") {
		t.Fatalf("unexpected formatted line: %q", buf.String())
	}

	// Dynamic SetLevel enables debug.
	p.SetLevel(LevelDebug)
	if p.Level() != LevelDebug {
		t.Fatalf("expected LevelDebug, got %v", p.Level())
	}
	resp = r.Handle(context.Background(), core.InvokeRequest{
		ID:   "3",
		Cmd:  CmdLog,
		Args: json.RawMessage(`{"level":2,"message":"now visible"}`),
	})
	if !resp.OK || len(records) != 2 {
		t.Fatalf("expected 2 records after SetLevel(Debug), got %d (ok=%v)", len(records), resp.OK)
	}
}

func TestPluginLogFileRotation(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "logs", "app.log")
	p := New(WithLevel(LevelTrace), WithFile(logPath, 64, 2))
	defer func() { _ = p.Close() }()

	for i := 0; i < 6; i++ {
		p.Log(Record{Level: LevelInfo, Message: "0123456789abcdefghijklmnopqrstuvwxyz"})
	}

	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("expected active log file: %v", err)
	}
	if _, err := os.Stat(logPath + ".1"); err != nil {
		t.Fatalf("expected rotated backup .1: %v", err)
	}
}

func TestParseLevel(t *testing.T) {
	if ParseLevel("TRACE") != LevelTrace || ParseLevel("warn") != LevelWarn || ParseLevel("off") != LevelOff {
		t.Fatalf("unexpected ParseLevel results")
	}
	if ParseLevel("unknown") != LevelInfo {
		t.Fatalf("expected fallback LevelInfo")
	}
}
