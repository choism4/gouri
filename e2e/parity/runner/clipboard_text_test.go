package main

import (
	"errors"
	"strings"
	"testing"
)

type fakeClipboardOps struct {
	writeResults []struct {
		seq uint32
		err error
	}
	readResults []struct {
		snap clipboardSnapshot
		err  error
	}
	writes   int
	reads    int
	warnings []string
}

func (f *fakeClipboardOps) write(string) (uint32, error) {
	i := f.writes
	f.writes++
	return f.writeResults[i].seq, f.writeResults[i].err
}

func (f *fakeClipboardOps) read() (clipboardSnapshot, error) {
	i := f.reads
	f.reads++
	return f.readResults[i].snap, f.readResults[i].err
}

func (f *fakeClipboardOps) warn(msg string) {
	f.warnings = append(f.warnings, msg)
}

func TestSetClipboardVerifiedSuccessFirstTry(t *testing.T) {
	ops := &fakeClipboardOps{
		writeResults: []struct {
			seq uint32
			err error
		}{{seq: 10}},
		readResults: []struct {
			snap clipboardSnapshot
			err  error
		}{{snap: clipboardSnapshot{Text: "hello", Seq: 10}}},
	}
	if err := setClipboardVerified("hello", ops); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ops.writes != 1 || ops.reads != 1 || len(ops.warnings) != 0 {
		t.Fatalf("writes=%d reads=%d warnings=%v", ops.writes, ops.reads, ops.warnings)
	}
}

func TestSetClipboardVerifiedMismatchSameSeqNoRetry(t *testing.T) {
	longGot := strings.Repeat("가", 95)
	ops := &fakeClipboardOps{
		writeResults: []struct {
			seq uint32
			err error
		}{{seq: 42}},
		readResults: []struct {
			snap clipboardSnapshot
			err  error
		}{{snap: clipboardSnapshot{
			Text: longGot,
			Formats: []clipboardFormatInfo{
				{Name: "CF 13", Length: 192},
				{Name: "CF 1", Length: 96},
				{Name: "CF 2", Length: -1},
				{Name: "HTML Format", Length: -1, Note: "error: access denied"},
			},
			Seq:    42,
			Owner:  "other.exe (pid=1234)",
			OpenBy: "holder.exe (pid=5678)",
		}}},
	}
	err := setClipboardVerified("expected-text", ops)
	if err == nil {
		t.Fatalf("expected error")
	}
	if ops.writes != 1 || ops.reads != 1 || len(ops.warnings) != 0 {
		t.Fatalf("expected no retry when seq unchanged: writes=%d reads=%d warnings=%v", ops.writes, ops.reads, ops.warnings)
	}
	msg := err.Error()
	wantParts := []string{
		strings.Repeat("가", 80) + "...",
		`want "expected-text"`,
		"formats=[CF 1=96, CF 13=192, CF 2=handle, HTML Format=error: access denied]",
		"seq_after_write=42 seq_now=42",
		"owner=other.exe (pid=1234)",
		"open_by=holder.exe (pid=5678)",
	}
	for _, part := range wantParts {
		if !strings.Contains(msg, part) {
			t.Errorf("error message missing %q:\n  %s", part, msg)
		}
	}
	if strings.Contains(msg, strings.Repeat("가", 81)) {
		t.Errorf("expected got text to be truncated to 80 runes:\n  %s", msg)
	}
}

func TestSetClipboardVerifiedRetriesOnceWhenSeqMoved(t *testing.T) {
	ops := &fakeClipboardOps{
		writeResults: []struct {
			seq uint32
			err error
		}{{seq: 100}, {seq: 102}},
		readResults: []struct {
			snap clipboardSnapshot
			err  error
		}{
			{snap: clipboardSnapshot{Text: "intruder", Seq: 101, Owner: "sync.exe (pid=99)"}},
			{snap: clipboardSnapshot{Text: "sentinel", Seq: 102}},
		},
	}
	if err := setClipboardVerified("sentinel", ops); err != nil {
		t.Fatalf("expected retry to succeed: %v", err)
	}
	if ops.writes != 2 || ops.reads != 2 {
		t.Fatalf("writes=%d reads=%d, want 2/2", ops.writes, ops.reads)
	}
	if len(ops.warnings) != 1 || !strings.Contains(ops.warnings[0], "seq 100 -> 101") || !strings.Contains(ops.warnings[0], "sync.exe (pid=99)") {
		t.Fatalf("unexpected warnings: %v", ops.warnings)
	}
}

func TestSetClipboardVerifiedFailsAfterSingleRetry(t *testing.T) {
	ops := &fakeClipboardOps{
		writeResults: []struct {
			seq uint32
			err error
		}{{seq: 1}, {seq: 3}},
		readResults: []struct {
			snap clipboardSnapshot
			err  error
		}{
			{snap: clipboardSnapshot{Text: "a", Seq: 2}},
			{snap: clipboardSnapshot{Text: "b", Seq: 4, Formats: []clipboardFormatInfo{{Name: "CF 13", Length: 4}}}},
		},
	}
	err := setClipboardVerified("want", ops)
	if err == nil {
		t.Fatalf("expected error after single retry")
	}
	if ops.writes != 2 || ops.reads != 2 || len(ops.warnings) != 1 {
		t.Fatalf("writes=%d reads=%d warnings=%v", ops.writes, ops.reads, ops.warnings)
	}
	msg := err.Error()
	for _, part := range []string{"seq_after_write=3 seq_now=4", "formats=[CF 13=4]", "owner=none", "open_by=none"} {
		if !strings.Contains(msg, part) {
			t.Errorf("error missing %q:\n  %s", part, msg)
		}
	}
}

func TestSetClipboardVerifiedPropagatesErrorsWithoutRetry(t *testing.T) {
	writeErr := errors.New("write boom")
	wops := &fakeClipboardOps{
		writeResults: []struct {
			seq uint32
			err error
		}{{err: writeErr}},
	}
	if err := setClipboardVerified("x", wops); !errors.Is(err, writeErr) || wops.writes != 1 || wops.reads != 0 {
		t.Fatalf("write err = %v, writes=%d reads=%d", err, wops.writes, wops.reads)
	}

	readErr := errors.New("read boom")
	rops := &fakeClipboardOps{
		writeResults: []struct {
			seq uint32
			err error
		}{{seq: 7}},
		readResults: []struct {
			snap clipboardSnapshot
			err  error
		}{{err: readErr}},
	}
	if err := setClipboardVerified("x", rops); !errors.Is(err, readErr) || rops.writes != 1 || rops.reads != 1 {
		t.Fatalf("read err = %v, writes=%d reads=%d", err, rops.writes, rops.reads)
	}
}

func TestTruncateClipboardTextBoundary(t *testing.T) {
	exact := strings.Repeat("a", 80)
	if got := truncateClipboardText(exact, 80); got != exact {
		t.Fatalf("80-rune string truncated: %q", got)
	}
	over := strings.Repeat("😀", 81)
	if got := truncateClipboardText(over, 80); got != strings.Repeat("😀", 80)+"..." {
		t.Fatalf("81-rune string = %q", got)
	}
}
