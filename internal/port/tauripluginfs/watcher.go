// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-fs 2.7.1, src/watcher.rs.

package tauripluginfs

import (
	"log/slog"
	"math"
	"time"

	"github.com/choism4/gouri/internal/port/notify"
	"github.com/choism4/gouri/internal/port/notifydebouncerfull"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	fsfile "github.com/choism4/gouri/internal/port/tauripluginfs/filepath"
)

type watchOptions struct {
	baseDir   *baseDir
	recursive bool
	delayMs   *uint64
}

func (o *watchOptions) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeStruct(data, "WatchOptions",
		plugincommand.Option("baseDir", &o.baseDir),
		plugincommand.Default("recursive", &o.recursive),
		plugincommand.Option("delayMs", &o.delayMs))
}

// watcher is WatcherKind.
type watcher struct {
	debounce08 bool
	files      interface {
		Watch(path string, recursive bool) error
		Close()
	}
	onEvent ipc.Channel
}

func (*watcher) ResourceName() string { return "tauri_plugin_fs::watcher::WatcherKind" }

func (w *watcher) Close() {
	if w.files != nil {
		w.files.Close()
	}
	w.onEvent.Close()
}

func (p *plugin) watch(c *call) (_ any, err error) {
	var names []fsfile.SafeFilePath
	var o watchOptions
	w := &watcher{debounce08: p.debounce08}
	defer func() {
		if err != nil {
			w.Close()
		}
	}()
	if err := c.Args("paths", &names, "options", &o, "onEvent", &w.onEvent); err != nil {
		return nil, err
	}
	paths := make([]string, len(names))
	for i, name := range names {
		if paths[i], err = p.resolve(c, "watch", name, o.baseDir); err != nil {
			return nil, err
		}
	}
	if err := w.start(paths, o); err != nil {
		return nil, err
	}
	return c.Table.Add(w), nil
}

func (w *watcher) start(paths []string, o watchOptions) error {
	send := func(e notify.Event, err error) {
		if err != nil {
			slog.Error("file watcher error", "error", err)
			return
		}
		_ = w.onEvent.SendValue(e)
	}
	if o.delayMs != nil {
		delay := time.Duration(min(*o.delayMs, math.MaxInt64/uint64(time.Millisecond))) * time.Millisecond //nolint:gosec // is small enough
		create := notifydebouncerfull.New
		if w.debounce08 {
			create = notifydebouncerfull.New08
		}
		d, err := create(delay, func(events []notifydebouncerfull.Event, errs []error) {
			for _, e := range events {
				send(e.Event, nil)
			}
			for _, err := range errs {
				send(notify.Event{}, err)
			}
		})
		if err != nil {
			return err
		}
		w.files = d
	} else {
		n, err := notify.New(send)
		if err != nil {
			return err
		}
		w.files = n
	}
	for _, path := range paths {
		if err := w.files.Watch(path, o.recursive); err != nil {
			return err
		}
	}
	return nil
}
