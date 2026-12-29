// Copyright (c) 2014-2017 David Ross
// SPDX-License-Identifier: MIT

package fern

import (
	"bytes"
	"errors"
	"log/slog"
	"reflect"
	"testing"
)

func collect(d *Dispatch) *[]string {
	var got []string
	d.Chain(func(r Record) { got = append(got, r.Message) })
	return &got
}

func TestLevelsForWebviewLocations(t *testing.T) {
	d := &Dispatch{}
	d.Level(slog.LevelError)
	d.LevelFor("webview::app", slog.LevelDebug)
	d.LevelFor("webview::app/file.js", slog.LevelDebug)
	d.LevelFor("webview:legacy", slog.LevelDebug)
	for _, suffix := range []string{"", "::status", "::/path", "/file.js", "/file.js::ui"} {
		if !d.Enabled(slog.LevelDebug, "webview::app"+suffix) {
			t.Errorf("missed module %q", suffix)
		}
	}
	for _, target := range []string{"webview::app/path", "webview::app/file.js:24:2", "webview::app/part::file", "webview::app/file.js/index", "webview::app:::test", "webview:legacy/file"} {
		if d.Enabled(slog.LevelDebug, target) {
			t.Errorf("inherited level from a file name in %q", target)
		}
	}
}

func TestLevels(t *testing.T) {
	d := &Dispatch{}
	got := collect(d)
	d.Level(slog.LevelInfo)
	d.LevelFor("hyper", slog.LevelWarn)
	d.LevelFor("hyper::http", LevelTrace)
	d.LevelFor("example.com/a", LevelOff)
	d.LevelFor("hyper", slog.LevelError) // replaces the first one
	for _, r := range []Record{
		{slog.LevelInfo, "app", "1"},
		{slog.LevelDebug, "app", "-"},
		{slog.LevelWarn, "hyper", "-"},
		{slog.LevelError, "hyper::server", "2"},
		{LevelTrace, "hyper::http::h1", "3"},
		{slog.LevelInfo, "hyperion", "4"},
		{slog.LevelError, "example.com/a/b", "-"},
		{slog.LevelError, "example.com/ab", "5"},
	} {
		d.Log(r)
	}
	if want := []string{"1", "2", "3", "4", "5"}; !reflect.DeepEqual(*got, want) {
		t.Errorf("%q, want %q", *got, want)
	}
	if d.Least() != LevelTrace {
		t.Error(d.Least())
	}
}

func TestFormatsAndFilters(t *testing.T) {
	child := &Dispatch{}
	got := collect(child)
	child.Format(func(r Record) string { return "<" + r.Message + ">" })
	child.Filter(func(l slog.Level, _ string) bool { return l != slog.LevelError })
	d := &Dispatch{}
	all := collect(d)
	d.Chain(child.Log)
	d.Filter(func(_ slog.Level, target string) bool { return target != "no" })
	d.Format(func(r Record) string { return "[" + LevelName(r.Level) + "] " + r.Message })
	d.Log(Record{slog.LevelWarn, "a", "one"})
	d.Log(Record{slog.LevelError, "a", "two"})
	d.Log(Record{slog.LevelWarn, "no", "three"})
	if want := []string{"<[WARN] one>"}; !reflect.DeepEqual(*got, want) {
		t.Errorf("%q, want %q", *got, want)
	}
	if want := []string{"[WARN] one", "[ERROR] two"}; !reflect.DeepEqual(*all, want) {
		t.Errorf("%q, want %q", *all, want)
	}
}

func TestLevelName(t *testing.T) {
	for level, want := range map[slog.Level]string{-12: "TRACE", LevelTrace: "TRACE", slog.LevelDebug: "DEBUG", -1: "DEBUG", slog.LevelInfo: "INFO", slog.LevelWarn: "WARN", slog.LevelError: "ERROR", 12: "ERROR"} {
		if got := LevelName(level); got != want {
			t.Errorf("%d: %s, want %s", level, got, want)
		}
	}
}

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("broken") }

func TestWriter(t *testing.T) {
	var b bytes.Buffer
	w := Writer(&b)
	w(Record{Message: "a"})
	w(Record{Message: "b"})
	if b.String() != "a\nb\n" {
		t.Errorf("%q", b.String())
	}
	Writer(broken{})(Record{Message: "goes to stderr"})
}
