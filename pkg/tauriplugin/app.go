package tauriplugin

import (
	"errors"
	"time"
)

// The functions of this file are for Go code of an application that has added the plugins, as StoreExt, GlobalShortcutExt
// and WindowExt are for Rust code. They need an application that is built: call them after its first CreateWindow, or
// while it runs.

// ErrNotBuilt means that the application has nothing native yet.
var ErrNotBuilt = errors.New("tauriplugin: the application is not built yet; call this after its first CreateWindow or while it runs")

// StoreFile is a store of the plugin Store. Pages that load the same path have the same values, and get an event for
// each change. The file is written shortly after a change, and when the application ends.
type StoreFile interface {
	// Get puts the value of the key into the variable that into points to, as json.Unmarshal does. It returns false if
	// there is no such key.
	Get(key string, into any) (bool, error)
	// Set keeps what json.Marshal makes of value.
	Set(key string, value any) error
	// Delete reports whether the key was there.
	Delete(key string) bool
	// Clear deletes all keys. Reset goes back to the defaults, or clears a store that has none.
	Clear()
	Reset()
	// Keys returns the keys in their alphabetical order.
	Keys() []string
	// Save writes the file now. Reload reads it again.
	Save() error
	Reload() error
	// Close saves what is not saved yet and lets the store go. OpenStore then reads the file again.
	Close()

	sealed()
}

// StoreOption is an option of OpenStore.
type StoreOption func(*storeOptions)

type storeOptions struct {
	defaults map[string]any
	autoSave *time.Duration
	manual   bool
}

// StoreDefaults are the values of the keys that the file does not have.
func StoreDefaults(defaults map[string]any) StoreOption {
	return func(o *storeOptions) { o.defaults = defaults }
}

// StoreAutoSave says how long after the last change the file is written. The default is 100 ms, and 0 writes it with each
// change.
func StoreAutoSave(after time.Duration) StoreOption {
	return func(o *storeOptions) { o.autoSave, o.manual = &after, false }
}

// StoreManualSave leaves writing the file to Save and to the end of the application.
func StoreManualSave() StoreOption {
	return func(o *storeOptions) { o.manual = true }
}

// Arguments are what the plugin CLI has found in a command line. Args has an entry for each argument of plugins.cli, or
// only "help" with the text as its value, or only "version".
type Arguments struct {
	Args       map[string]Argument
	Subcommand *Subcommand // nil if there was none
}

// Argument is an argument of a command line. Value is a bool for one that takes no value, a []string for one with
// "multiple", and else a string, or nil if it was not there.
type Argument struct {
	Value       any
	Occurrences int
}

// Subcommand is the subcommand of a command line with its own arguments.
type Subcommand struct {
	Name string
	Arguments
}

// Position is a place for a window, see MoveWindow.
type Position uint16

// The positions of Tray are beside the icon in the tray, the others are on the screen that has the window.
const (
	TopLeft Position = iota
	TopRight
	BottomLeft
	BottomRight
	TopCenter
	BottomCenter
	LeftCenter
	RightCenter
	Center
	TrayLeft
	TrayBottomLeft
	TrayRight
	TrayBottomRight
	TrayCenter
	TrayBottomCenter
)
