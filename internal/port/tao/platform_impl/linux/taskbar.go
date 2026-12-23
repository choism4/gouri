// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/taskbar.rs.
//
// Note on D-Bus:
// Upstream taskbar.rs does NOT talk to D-Bus directly; it loads libunity
// (libunity.so.4, then libunity.so.6, then libunity.so.9), which internally
// emits com.canonical.Unity.LauncherEntry Update signals on the session bus.
//
// Ownership:
// - UnityLib handle stays open for the process lifetime (or until unloaded).
// - unity_inspector_get_default returns a borrowed singleton; never unreffed.
// - unity_launcher_entry_get_for_desktop_id transfers a full reference (Unity-7.0.gir).

package linux

import (
	"strings"

	"github.com/choism4/gouri/internal/port/tao"
)

// UnityLibNames lists the shared library names tried in exact upstream order.
var UnityLibNames = []string{"libunity.so.4", "libunity.so.6", "libunity.so.9"}

// UnityLib abstracts the libunity C API used by taskbar.rs.
type UnityLib interface {
	Unref(uintptr)
	// InspectorGetDefault returns a borrowed UnityInspector* (0 if unavailable).
	InspectorGetDefault() uintptr
	// InspectorGetUnityRunning returns true when the inspector reports Unity running (== 1).
	InspectorGetUnityRunning(inspector uintptr) bool
	// LauncherEntryGetForDesktopID returns an owned UnityLauncherEntry* for desktopID.
	LauncherEntryGetForDesktopID(desktopID string) uintptr
	// SetProgress sets progress in [0.0, 1.0].
	SetProgress(entry uintptr, value float64)
	// SetProgressVisible toggles progress bar visibility (1 or 0).
	SetProgressVisible(entry uintptr, visible int32)
	// SetCount sets the badge count.
	SetCount(entry uintptr, value int64)
	// SetCountVisible toggles badge visibility.
	SetCountVisible(entry uintptr, visible int32)
}

// UnityLoader loads libunity (trying libunity.so.4, .6, .9 in order).
// A missing library returns an error naming the library instead of crashing.
type UnityLoader func() (UnityLib, error)

// TaskbarIndicator mirrors tao::platform_impl::linux::taskbar::TaskbarIndicator.
type TaskbarIndicator struct{ *indicatorOwner }

// Close on the GTK thread. The inspector is borrowed, the entry is owned.
func (t *TaskbarIndicator) Close() {
	if t == nil || t.indicatorOwner == nil || t.closed {
		return
	}
	t.closed = true
	if e := t.unityEntry; e != 0 {
		t.unityEntry = 0
		t.unityLib.Unref(e)
	}
}

type indicatorOwner struct {
	closed          bool
	desktopFilename string
	hasDesktopFile  bool

	loader         UnityLoader
	unityLib       UnityLib
	attemptedLoad  bool
	loadErr        error
	unityInspector uintptr // borrowed singleton; never freed
	unityEntry     uintptr // owned until Close
}

// NewTaskbarIndicator mirrors TaskbarIndicator::new.
func NewTaskbarIndicator(loader UnityLoader) *TaskbarIndicator {
	return &TaskbarIndicator{&indicatorOwner{loader: loader}}
}

// LoadError returns the error recorded when libunity could not be loaded (if any).
func (t *TaskbarIndicator) LoadError() error {
	if t == nil || t.indicatorOwner == nil || t.closed {
		return nil
	}
	return t.loadErr
}

func (t *TaskbarIndicator) ensureLibLoad() {
	if t.attemptedLoad {
		return
	}
	t.attemptedLoad = true
	if t.loader == nil {
		return
	}
	lib, err := t.loader()
	if err != nil {
		t.loadErr = err
		return
	}
	if lib == nil {
		return
	}
	t.unityLib = lib
	if h := lib.InspectorGetDefault(); h != 0 {
		t.unityInspector = h
	}
}

func (t *TaskbarIndicator) ensureEntryLoad() {
	if t.unityLib == nil || !t.hasDesktopFile {
		return
	}
	id := t.desktopFilename
	if strings.IndexByte(id, 0) >= 0 {
		id = ""
	}
	if h := t.unityLib.LauncherEntryGetForDesktopID(id); h != 0 {
		t.unityEntry = h
	}
}

func (t *TaskbarIndicator) isUnityRunning() bool {
	if t.unityInspector == 0 || t.unityLib == nil {
		return false
	}
	return t.unityLib.InspectorGetUnityRunning(t.unityInspector)
}

// Update mirrors TaskbarIndicator::update.
// Call Update on the GTK thread.
func (t *TaskbarIndicator) Update(progress tao.ProgressBarState) {
	if t == nil || t.indicatorOwner == nil || t.closed {
		return
	}
	if progress.DesktopFilename != nil {
		t.desktopFilename = *progress.DesktopFilename
		t.hasDesktopFile = true
	}
	t.ensureLibLoad()
	if !t.isUnityRunning() {
		return
	}
	if t.unityEntry == 0 {
		t.ensureEntryLoad()
	}
	if t.unityLib == nil || t.unityEntry == 0 {
		return
	}
	if progress.Progress != nil {
		p := *progress.Progress
		if p > 100 {
			p = 100
		}
		t.unityLib.SetProgress(t.unityEntry, float64(p)/100.0)
	}
	if progress.State != nil {
		var vis int32
		if *progress.State != tao.ProgressStateNone {
			vis = 1
		}
		t.unityLib.SetProgressVisible(t.unityEntry, vis)
	}
}

// UpdateCount mirrors TaskbarIndicator::update_count.
// Call UpdateCount on the GTK thread.
func (t *TaskbarIndicator) UpdateCount(count *int64, desktopFilename *string) {
	if t == nil || t.indicatorOwner == nil || t.closed {
		return
	}
	if desktopFilename != nil {
		t.desktopFilename = *desktopFilename
		t.hasDesktopFile = true
	}
	t.ensureLibLoad()
	if !t.isUnityRunning() {
		return
	}
	if t.unityEntry == 0 {
		t.ensureEntryLoad()
	}
	if t.unityLib == nil || t.unityEntry == 0 {
		return
	}
	if count != nil {
		t.unityLib.SetCount(t.unityEntry, *count)
		t.unityLib.SetCountVisible(t.unityEntry, 1)
	} else {
		t.unityLib.SetCount(t.unityEntry, 0)
		t.unityLib.SetCountVisible(t.unityEntry, 0)
	}
}
