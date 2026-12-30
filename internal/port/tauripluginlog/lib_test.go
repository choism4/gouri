// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginlog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/fern"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type fakeApp struct {
	dir    string
	events chan string
}

func (fakeApp) name() string              { return "App" }
func (a fakeApp) logDir() (string, error) { return a.dir, nil }
func (a fakeApp) emit(event string, payload any) error {
	b, err := json.Marshal(payload)
	a.events <- event + " " + string(b)
	return err
}

func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		all[e.Name()] = string(b)
	}
	return all
}

func write(t *testing.T, dir string, all map[string]string) {
	t.Helper()
	for name, text := range all {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func (p *plugin) call(t *testing.T, args string) string {
	t.Helper()
	out, err := plugincommand.Command(p.log).Respond(&plugincommand.Call{Invoke: ipc.Invoke{Message: ipc.NewInvokeMessage(nil, "log", ipc.NewInvokeBodyJSON([]byte(args)), nil)}})
	if err != nil {
		return "error " + err.Error()
	}
	return out.JSON
}

func newPlugin(t *testing.T, b *Builder, app fakeApp) *plugin {
	t.Helper()
	d, err := b.acquireLogger(app)
	if err != nil {
		t.Fatal(err)
	}
	return &plugin{d}
}

func TestLogTargetByVersion(t *testing.T) {
	for _, tc := range []struct{ version, want string }{
		{"2.0.0", "edit"}, {"2.0.2", "edit"}, {"2.0.3", "webview:edit"},
		{"2.4.0", "webview:edit"}, {"2.9.1", "webview:edit"},
		{"2.9.2", "webview::edit"}, {"2.10.0", "webview::edit"}, {"", "webview::edit"},
	} {
		location := plugincommand.BorrowedStr("edit")
		if got := webviewTarget(tc.version, &location); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.version, got, tc.want)
		}
		if got := webviewTarget(tc.version, nil); got != "webview" {
			t.Errorf("%q: got %q without a location", tc.version, got)
		}
	}
}

func TestCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "logs")
	app := fakeApp{dir, make(chan string, 10)}
	p := newPlugin(t, NewBuilder().Targets(Target{Kind: LogDir}, Target{Kind: Webview, Filters: []fern.Filter{func(l slog.Level, _ string) bool { return l < slog.LevelError }}}), app)
	for args, want := range map[string]string{
		`{"level":3,"message":"an info"}`:        "null",
		`{"level":3,"message":"","location":[]}`: "error invalid args `location` for command `log`: invalid type: sequence, expected a borrowed string",
		`{"level":3,"message":"","file":42}`:     "error invalid args `file` for command `log`: invalid type: integer `42`, expected a borrowed string",
		`{"level":0,"message":""}`:               "error invalid args `level` for command `log`: invalid value: 0, expected one of: 1, 2, 3, 4, 5",
		`{"level":"info","message":""}`:          "error invalid args `level` for command `log`: invalid type: string \"info\", expected u16",
		`{"level":1.5,"message":""}`:             "error invalid args `level` for command `log`: invalid type: floating point `1.5`, expected u16",
		`{"level":6,"message":""}`:               "error invalid args `level` for command `log`: invalid value: 6, expected one of: 1, 2, 3, 4, 5",
	} {
		if got := p.call(t, args); got != want {
			t.Errorf("%s: %s, want %s", args, got, want)
		}
	}
	p.call(t, `{"level":5,"message":"two\nlines","location":"f@app.js:1:2","file":"app.js","line":1,"keyValues":{"a":"b"}}`)
	p.call(t, `{"level":1,"message":"a trace"}`)
	got := regexp.MustCompile(`(?m)^\[\d{4}-\d\d-\d\d\]\[\d\d:\d\d:\d\d\]`).ReplaceAllString(files(t, dir)["App.log"], "TIME")
	if want := "TIME[webview][INFO] an info\nTIME[webview::f@app.js:1:2][ERROR] two\nlines\nTIME[webview][TRACE] a trace\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	for _, want := range []string{`webview][INFO] an info","level":3}`, `webview][TRACE] a trace","level":1}`} {
		if got := <-app.events; !strings.HasPrefix(got, `log://log {"message":"[`) || !strings.HasSuffix(got, want) {
			t.Errorf("%s, want the end %s", got, want)
		}
	}
}

func TestLocalTimePutsTheLevelFirst(t *testing.T) {
	var b bytes.Buffer
	log := NewBuilder().LocalTime(true)
	d := log.dispatch
	d.Chain(fern.Writer(&b))
	d.Log(fern.Record{Level: slog.LevelWarn, Target: "app", Message: "m"})
	if !strings.HasPrefix(b.String(), time.Now().Format("[2006-01-02]")) || !strings.HasSuffix(b.String(), "[WARN][app] m\n") {
		t.Error(b.String())
	}
}

func TestColors(t *testing.T) {
	var b bytes.Buffer
	log := NewBuilder().WithColors(Colors{Info: 32})
	log.dispatch.Chain(fern.Writer(&b))
	for _, l := range []slog.Level{slog.LevelError, slog.LevelWarn, slog.LevelInfo, slog.LevelDebug, slog.LevelDebug - 4} {
		log.dispatch.Log(fern.Record{Level: l, Target: "app", Message: "m"})
	}
	var got string
	for line := range strings.Lines(b.String()) {
		got += line[len(timeFormat):]
	}
	if want := "[\x1b[31mERROR\x1b[0m][app] m\n[\x1b[33mWARN\x1b[0m][app] m\n[\x1b[32mINFO\x1b[0m][app] m\n[\x1b[37mDEBUG\x1b[0m][app] m\n[\x1b[37mTRACE\x1b[0m][app] m\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestLogSourceThroughDispatch(t *testing.T) {
	d := fern.Dispatch{}
	var parent, child fern.Source
	d.Format(func(r fern.Record) string { parent = r.Source; return "[" + r.Message + "]" })
	next := fern.Dispatch{}
	next.Format(func(r fern.Record) string { child = r.Source; return r.Message })
	next.Chain(func(r fern.Record) {
		if r.Message != "[page]" {
			t.Errorf("wrong child record %q", r.Message)
		}
	})
	d.Chain(next.Log)
	p := plugin{&d}
	for _, tc := range []struct {
		args string
		want fern.Source
	}{
		{`,"file":"페이지.ts","line":4294967295,"location":"app"`, fern.Source{File: "페이지.ts", Line: 4294967295, HasFile: true, HasLine: true}},
		{`,"file":"","line":0`, fern.Source{HasFile: true, HasLine: true}},
		{`,"file":null,"line":null`, fern.Source{}},
	} {
		if got := p.call(t, `{"level":3,"message":"page"`+tc.args+`}`); got != "null" {
			t.Fatal(got)
		}
		if parent != tc.want || child != tc.want {
			t.Fatalf("%s: parent %+v, child %+v", tc.args, parent, child)
		}
	}
}

func TestLogKeyValues(t *testing.T) {
	var before, after fern.Source
	d := fern.Dispatch{}
	d.Format(func(r fern.Record) string { before = r.Source; return r.Message })
	d.Chain(func(r fern.Record) { after = r.Source })
	p := plugin{&d}
	if got := p.call(t, `{"level":3,"message":"page","line":0,"keyValues":{"empty":"","tag":"한글"}}`); got != "null" {
		t.Fatal(got)
	}
	if value, ok := before.KeyValue("empty"); !ok || value != "" {
		t.Fatal("missing explicit empty field")
	}
	if _, ok := before.KeyValue("missing"); ok {
		t.Fatal("made up a key")
	}
	if value, ok := before.KeyValue("tag"); !ok || value != "한글" || before.KeyCount() != 2 {
		t.Errorf("tag %q count %d", value, before.KeyCount())
	}
	if _, ok := after.KeyValue("tag"); ok || after.KeyCount() != 0 || !after.HasLine {
		t.Error("finish must rebuild with line and without key values")
	}
}

func TestLogSourceFromSlog(t *testing.T) {
	var got fern.Source
	d := fern.Dispatch{}
	d.Chain(func(r fern.Record) { got = r.Source })
	slog.New(&handler{log: &d}).Info("caller")
	if !got.HasFile || !strings.HasSuffix(got.File, "lib_test.go") || !got.HasLine || got.Line == 0 || !got.HasModulePath || !strings.HasSuffix(got.ModulePath, "/tauripluginlog") {
		t.Errorf("caller %+v", got)
	}
	if sourceOf(0) != (fern.Source{}) {
		t.Error("made up a caller for a missing PC")
	}
}

func TestSlog(t *testing.T) {
	var b bytes.Buffer
	log := NewBuilder().Format(func(r fern.Record) string { return r.Target + "|" + fern.LevelName(r.Level) + "|" + r.Message }).Level(slog.LevelInfo).LevelFor("other", fern.LevelTrace)
	d := log.dispatch
	d.Chain(fern.Writer(&b))
	l := slog.New(&handler{log: &d})
	l.Info("plain")
	l.Debug("no")
	l.With("a", 1).WithGroup("g").With("b", "x y").Error("both", "c", true, "msg", "m")
	const me = "github.com/choism4/gouri/internal/port/tauripluginlog"
	if want := me + "|INFO|plain\n" + me + "|ERROR|both a=1 g.b=\"x y\" g.c=true g.msg=m\n"; b.String() != want {
		t.Errorf("%q, want %q", b.String(), want)
	}
}

// The logger of the builder in a real application becomes that of the program.
func TestPlugin(t *testing.T) {
	old := slog.Default()
	defer slog.SetDefault(old)
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.log": "of the last start\n"})
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "App"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	message := func(r fern.Record) string { return r.Message }
	noDebug := func(l slog.Level, _ string) bool { return l > slog.LevelDebug }
	b := NewBuilder().Format(message).Rotation(1).RotateFirst(true).MaxFileSize(12).
		Filter(func(_ slog.Level, target string) bool { return target != "quiet" }).
		Targets(Target{Kind: Folder, Path: dir, FileName: "a", Filters: []fern.Filter{noDebug}},
			Target{Kind: Folder, Path: dir, Format: func(r fern.Record) string { return "<" + r.Message + ">" }})
	p := b.Build()
	if err := p.Initialize(app.Handle(), nil); err != nil {
		t.Fatal(err)
	}
	slog.Info("info")
	slog.Debug("debug")
	slog.Default().Handler().(*handler).log.Log(fern.Record{Level: slog.LevelError, Target: "quiet", Message: "quiet"})
	got := files(t, dir)
	if got["a.log"] != "info\n" || got["App.log"] != "<debug>\n" {
		t.Errorf("%q", got)
	}
	// Each file keeps one older one: that of the last start, and the one that was full.
	var older []string
	for name, text := range got {
		if name != "a.log" && name != "App.log" {
			older = append(older, text)
		}
	}
	slices.Sort(older)
	if want := []string{"<info>\n", "of the last start\n"}; !slices.Equal(older, want) {
		t.Errorf("older files %q, want %q", older, want)
	}

	if err := NewBuilder().SkipLogger().Build().Initialize(app.Handle(), nil); err != nil {
		t.Fatal(err)
	}
	if h, ok := slog.Default().Handler().(*handler); !ok || h.log == nil {
		t.Error("a plugin without a logger took that of the program away")
	}
}

func TestSkipLogger(t *testing.T) {
	var b bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}})))
	p := &plugin{}
	p.call(t, `{"level":2,"message":"no"}`)
	p.call(t, `{"level":4,"message":"m","file":"app.js","line":7,"keyValues":{"b":"2","a":"1"}}`)
	if want := "level=WARN msg=m target=webview file=app.js line=7 a=1 b=2\n"; b.String() != want {
		t.Errorf("%q, want %q", b.String(), want)
	}
}

func newFile(t *testing.T, dir string, f rotatingFile) *rotatingFile {
	t.Helper()
	f.dir, f.name = dir, "repro"
	if f.now == nil {
		f.now = func() time.Time { return time.Date(2026, 10, 14, 12, 38, 20, 0, time.UTC) }
	}
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if f.file != nil {
			_ = f.file.Close()
		}
	})
	return &f
}

func line(t *testing.T, f *rotatingFile, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if _, err := fmt.Fprintln(f, l); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRotation(t *testing.T) {
	const now = "repro_2026-10-14_12-38-20"
	for name, c := range map[string]struct {
		f            rotatingFile
		before, want map[string]string
		lines        []string
	}{
		"one": {rotatingFile{maxSize: 8}, map[string]string{"repro.log": "old\n"}, map[string]string{"repro.log": "3\n"}, []string{"1", "2", "3"}},
		"all": {rotatingFile{maxSize: 4, keep: KeepAll}, nil, map[string]string{now + ".log": "1\n2\n", now + "_1.log": "3\n4\n", "repro.log": "5\n"}, []string{"1", "2", "3", "4", "5"}},
		"some": {rotatingFile{maxSize: 2, keep: 2}, map[string]string{"repro_2025-01-01_00-00-00.log": "a", "repro_2025-01-02_00-00-00.log.bak": "b", "repro_2025-01-03_00-00-00.log": "c", "other.log": "d", "repro2.log": "e"},
			map[string]string{now + ".log": "1\n", now + "_1.log": "2\n", "repro.log": "3\n", "other.log": "d", "repro2.log": "e"}, []string{"1", "2", "3"}},
		// remove_old_files_counts_log_bak_files
		"at the start":     {rotatingFile{maxSize: 100, keep: 2}, map[string]string{"repro.log": "x", "repro_2026-10-14_12-38-13.log": "x", "repro_2026-10-14_12-38-14.log.bak": "x", "repro_2026-10-14_12-38-19.log": "x"}, map[string]string{"repro.log": "x", "repro_2026-10-14_12-38-14.log.bak": "x", "repro_2026-10-14_12-38-19.log": "x"}, nil},
		"full before":      {rotatingFile{maxSize: 4, keep: KeepAll}, map[string]string{"repro.log": "1234"}, map[string]string{now + ".log": "1234", "repro.log": ""}, nil},
		"each start":       {rotatingFile{maxSize: 100, keep: KeepAll, rotateFirst: true}, map[string]string{"repro.log": "1"}, map[string]string{now + ".log": "1", "repro.log": "2\n"}, []string{"2"}},
		"each start empty": {rotatingFile{maxSize: 100, keep: KeepAll, rotateFirst: true}, map[string]string{"repro.log": ""}, map[string]string{"repro.log": "2\n"}, []string{"2"}},
		"a long line":      {rotatingFile{maxSize: 3}, nil, map[string]string{"repro.log": "2\n"}, []string{"1234567", "2"}},
		// same_second_rotation_never_overwrites
		"same second": {rotatingFile{maxSize: 100, keep: 10, rotateFirst: true}, map[string]string{"repro.log": "second", now + ".log": "first"}, map[string]string{"repro.log": "", now + ".log": "first", now + "_1.log": "second"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, c.before)
			line(t, newFile(t, dir, c.f), c.lines...)
			if got := files(t, dir); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
}

// with_extension takes a dot in the name of the application for the begin of an extension.
// Somebody may clear the logs while the application runs, on Windows too.
func TestFileInUseCanBeRemoved(t *testing.T) {
	dir := t.TempDir()
	f := newFile(t, dir, rotatingFile{maxSize: 100})
	line(t, f, "one")
	if err := os.Rename(filepath.Join(dir, "repro.log"), filepath.Join(dir, "b")); err != nil {
		t.Error(err)
	}
	line(t, f, "two")
	if got := files(t, dir); len(got) != 1 || got["b"] != "one\ntwo\n" {
		t.Errorf("%q", got)
	}
	if err := os.Remove(filepath.Join(dir, "b")); err != nil {
		t.Error(err)
	}
	line(t, f, "three")
}

func TestFileName(t *testing.T) {
	for name, want := range map[string]string{"App": "App.log", "App 1.5": "App 1.log", ".app": ".app.log"} {
		dir := t.TempDir()
		f := rotatingFile{dir: dir, name: name, maxSize: 1}
		if err := f.start(); err != nil {
			t.Fatal(err)
		}
		_ = f.file.Close()
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Error(name, err)
		}
	}
}

// What could not be written comes with the next line.
func TestLineAfterError(t *testing.T) {
	dir := t.TempDir()
	f := newFile(t, dir, rotatingFile{maxSize: 100})
	_ = f.file.Close()
	if _, err := fmt.Fprintln(f, "1"); err == nil {
		t.Fatal("a closed file took a line")
	}
	f.file = nil
	line(t, f, "2")
	if got := files(t, dir)["repro.log"]; got != "1\n2\n" {
		t.Errorf("%q", got)
	}
}
