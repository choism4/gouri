// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not in tauri-plugin-log: in Rust the macros of the crate log make the records.

package tauripluginlog

import (
	"bytes"
	"context"
	"log/slog"
	"runtime"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/fern"
)

// handler gives what the application writes with log/slog to the targets.
type handler struct {
	log *fern.Dispatch
	// with is what WithAttrs and WithGroup have added.
	with []func(slog.Handler) slog.Handler
}

// Enabled knows no target yet: Handle asks again.
func (h *handler) Enabled(_ context.Context, l slog.Level) bool { return h.log.Least() <= l }

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.add(func(to slog.Handler) slog.Handler { return to.WithAttrs(attrs) })
}

func (h *handler) WithGroup(name string) slog.Handler {
	return h.add(func(to slog.Handler) slog.Handler { return to.WithGroup(name) })
}

func (h *handler) add(f func(slog.Handler) slog.Handler) *handler {
	return &handler{h.log, append(slices.Clip(h.with), f)}
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	source := sourceOf(r.PC)
	target := source.ModulePath
	if !h.log.Enabled(r.Level, target) {
		return nil
	}
	// The values stand behind the message as slog.TextHandler writes them.
	var values bytes.Buffer
	var text slog.Handler = slog.NewTextHandler(&values, &slog.HandlerOptions{Level: slog.Level(-1 << 30), ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) == 0 && (a.Key == slog.TimeKey || a.Key == slog.LevelKey || a.Key == slog.MessageKey && a.Value.String() == marker) {
			return slog.Attr{}
		}
		return a
	}})
	for _, f := range h.with {
		text = f(text)
	}
	message := r.Message
	bare := slog.NewRecord(r.Time, r.Level, marker, 0)
	r.Attrs(func(a slog.Attr) bool { bare.AddAttrs(a); return true })
	if err := text.Handle(ctx, bare); err != nil {
		return err
	}
	if v := strings.TrimSpace(values.String()); v != "" {
		message += " " + v
	}
	h.log.Log(fern.Record{Level: r.Level, Target: target, Message: message, Source: source})
	return nil
}

const marker = "\x00"

// The caller package plays the part of module_path! for Go log records.
func sourceOf(pc uintptr) fern.Source {
	if pc == 0 {
		return fern.Source{}
	}
	f, _ := runtime.CallersFrames([]uintptr{pc}).Next()
	name := f.Function
	slash := strings.LastIndexByte(name, '/') + 1
	if i := strings.IndexByte(name[slash:], '.'); i >= 0 {
		name = name[:slash+i]
	}
	return fern.Source{File: f.File, HasFile: f.File != "", Line: uint32(f.Line), HasLine: f.Line > 0, ModulePath: name, HasModulePath: name != ""}
}
