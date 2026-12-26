package main

import (
	"errors"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/tauriplugin"
)

// nativePlugins is what Go code of an application does with the translated plugins. native_plugins of
// src-tauri/src/main.rs does the same.
func nativePlugins(app core.App, step string) (any, error) {
	const keys = "CommandOrControl+Alt+Shift+K"
	switch step {
	case "autostart":
		var seen []bool
		look := func() error {
			on, err := tauriplugin.AutostartEnabled(app)
			seen = append(seen, on)
			return err
		}
		err := look()
		for _, on := range []bool{true, false} {
			err = errors.Join(err, tauriplugin.SetAutostart(app, on), look())
		}
		return seen, err
	case "shortcut":
		return nil, tauriplugin.RegisterShortcut(app, keys, func(pressed bool) {
			host("native-shortcut", map[string]any{"pressed": pressed})
		})
	case "shortcut-end":
		return nil, tauriplugin.UnregisterShortcut(app, keys)
	case "move":
		return nil, tauriplugin.MoveWindow(app, "main", tauriplugin.BottomLeft)
	case "tray":
		if err := tauriplugin.TrayIconAt(app, 700, 40, 24, 22); err != nil {
			return nil, err
		}
		return nil, tauriplugin.MoveWindow(app, "main", tauriplugin.TrayBottomCenter)
	case "tray-constrained":
		return nil, tauriplugin.MoveWindowConstrained(app, "main", tauriplugin.TrayLeft)
	}

	open := func() (tauriplugin.StoreFile, error) {
		return tauriplugin.OpenStore(app, "native.json", tauriplugin.StoreDefaults(map[string]any{"d": 1}), tauriplugin.StoreManualSave())
	}
	store, err := open()
	if err != nil {
		return nil, err
	}
	get := func(key string) (v any) {
		_, e := store.Get(key, &v)
		err = errors.Join(err, e)
		return v
	}
	switch step {
	case "store":
		err = store.Set("k", map[string]any{"a": []any{1, nil, "한국어"}})
		deleted := []bool{store.Delete("d"), store.Delete("d")}
		err = errors.Join(err, store.Save())
		return map[string]any{"k": get("k"), "none": get("none"), "deleted": deleted, "keys": store.Keys()}, err
	case "store-set":
		return nil, store.Set("k", 2.5)
	case "store-reload":
		err = store.Reload()
		return map[string]any{"k": get("k")}, err
	case "store-reset":
		store.Reset()
		return map[string]any{"keys": store.Keys()}, nil
	case "store-close":
		store.Close()
		if store, err = open(); err != nil {
			return nil, err
		}
		return map[string]any{"k": get("k")}, err
	}
	return nil, errors.New("unknown step")
}
