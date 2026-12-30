package tauriplugin

import (
	"log/slog"
	"testing"
)

func TestLogOptionsPreserveTargetOrder(t *testing.T) {
	check := func(want []logKind, opts ...LogOption) {
		t.Helper()
		o := collect(opts)
		if o.targets == nil || len(*o.targets) != len(want) {
			t.Fatalf("wrong target list for %v", want)
		}
		for i, target := range *o.targets {
			if target.kind != want[i] {
				t.Errorf("destination %d = %d, want %d", i, target.kind, want[i])
			}
		}
	}
	check([]logKind{logStdout, logDir, logWebview}, AddLogTarget(LogWebview()))
	check([]logKind{logStderr}, LogTargets(), AddLogTarget(LogStderr()))
	check([]logKind{logDir}, AddLogTarget(LogWebview()), LogTargets(LogDir("daily")))
	// Applying an option more than once must not affect earlier lists or write
	// into spare capacity in the caller's slice.
	originals := []LogTarget{LogStdout(), LogStderr()}
	first := LogTargets(originals[:1]...)
	a := collect([]LogOption{first, AddLogTarget(LogFolder("test", "daily"))})
	check([]logKind{logStdout, logWebview}, first, AddLogTarget(LogWebview()))
	if originals[1].kind != logStderr || (*a.targets)[1].file != "daily" {
		t.Error("log targets were overwritten by a later builder")
	}
}

func TestLogFormatterOrder(t *testing.T) {
	custom := LogFormat(func(LogRecord) string { return "custom" })
	colors := LogInColors(LogColors{})
	for _, opts := range [][]LogOption{{custom, LogUTC()}, {LogClearFormat(), LogUTC()}, {colors, LogUTC()}} {
		o := collect(opts)
		if o.local == nil || *o.local || o.formatter != nil || o.colors != nil {
			t.Fatal("timezone did not replace the earlier format")
		}
	}
	o := collect([]LogOption{LogLocalTime(), custom, colors, LogClearFormat()})
	r := LogRecord{Target: "webview::app", Message: "  50% 화면 🦀\n"}
	if o.local == nil || !*o.local || o.colors != nil || o.formatter == nil || o.formatter(r, LogSource{}) != r.Message {
		t.Fatal("clear_format lost the original text or time zone")
	}
	colored := collect([]LogOption{custom, colors})
	if colored.colors == nil || colored.formatter != nil {
		t.Fatal("late colors were ignored")
	}
}

func TestLogOptionImplicitAndExplicitUTC(t *testing.T) {
	implicit := collect([]LogOption{})
	utc := collect([]LogOption{LogLocalTime(), LogUTC()})
	local := collect([]LogOption{LogUTC(), LogLocalTime()})
	if implicit.local != nil || utc.local == nil || *utc.local || local.local == nil || !*local.local {
		t.Fatal("timezone strategy lost")
	}
}

func TestLogFormatWithSource(t *testing.T) {
	fn := func(r LogRecord, s LogSource) string {
		if s.LineOr(123) != 0 || s.FileOr("missing") != "" || s.ModulePathOr("unknown") != "unknown" {
			t.Errorf("unexpected location %+v", s)
		}
		return r.Message
	}
	src := LogSource{HasLine: true, HasFile: true}
	r := LogRecord{Message: "raw"}
	o := collect([]LogOption{LogUTC(), LogFormatWithSource(fn)})
	if o.formatter(r, src) != "raw" || LogWebview().FormatWithSource(fn).formatter(r, src) != "raw" {
		t.Error("lost original message")
	}
	if LogWebview().FormatWithSource(fn).Format(nil).formatter != nil {
		t.Error("old formatter retained")
	}
	if collect([]LogOption{LogFormatWithSource(fn), LogUTC()}).formatter != nil {
		t.Error("UTC left the old formatter installed")
	}
}

func TestLogRecordLevelName(t *testing.T) {
	for level, want := range map[slog.Level]string{LogLevelTrace: "TRACE", slog.LevelDebug: "DEBUG", slog.LevelInfo: "INFO", slog.LevelWarn: "WARN", slog.LevelError: "ERROR"} {
		if got := (LogRecord{Level: level}).LevelName(); got != want {
			t.Errorf("%d = %q, want %q", level, got, want)
		}
	}
}
