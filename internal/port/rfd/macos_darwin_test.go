//go:build darwin && !ios

// SPDX-License-Identifier: MIT

package rfd

import (
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

// What newAlert and newPanel call has to be there, and the functions of C have to bind. This asks classes and
// makes no object of AppKit.
func TestMacOSBindings(t *testing.T) {
	guitest.Headless(t, "it only asks whether classes have methods")
	if userNotificationDisplayAlert() == nil || shieldingWindowLevel() == nil {
		t.Error("a function of C is missing")
	}
	savePanel := []string{"beginSheetModalForWindow:completionHandler:", "runModal", "setAllowedFileTypes:", "setDirectoryURL:",
		"setNameFieldStringValue:", "setMessage:", "setCanCreateDirectories:", "setLevel:", "URL"}
	for name, selectors := range map[string][]string{
		"NSAlert": {"beginSheetModalForWindow:completionHandler:", "runModal", "setAlertStyle:", "addButtonWithTitle:",
			"setMessageText:", "setInformativeText:"},
		"NSSavePanel":   savePanel,
		"NSOpenPanel":   append([]string{"setCanChooseDirectories:", "setCanChooseFiles:", "setAllowsMultipleSelection:", "URLs"}, savePanel...),
		"NSApplication": {"isRunning", "mainWindow", "keyWindow", "windows", "activationPolicy", "setActivationPolicy:"},
		"NSWindow":      {"makeKeyAndOrderFront:", "contentView"},
		"NSView":        {"window"},
	} {
		for _, sel := range selectors {
			if !pureobjc.Send[bool](class(name), objc.Sel("instancesRespondToSelector:"), objc.Sel(sel)) {
				t.Errorf("%s has no %s", name, sel)
			}
		}
	}
	// The completion handler gets an NSModalResponse.
	var got int
	block := pureobjc.NewBlock(func(_ pureobjc.Block, result int) { got = result })
	defer block.Release()
	block.Invoke(alertFirstButtonReturn + 1)
	if got != 1001 {
		t.Errorf("the completion handler got %d", got)
	}
}

func TestPanelPath(t *testing.T) {
	dir, name, absolute := t.TempDir(), "name", "/etc/hosts"
	for _, tc := range []struct {
		path string
		name *string
		want string
	}{
		{dir, nil, dir},
		{dir, &name, dir + "/name"},
		{dir + "/", &name, dir + "/name"},
		{dir, &absolute, absolute},
		{filepath.Join(dir, "gone"), &name, filepath.Join(dir, "gone")},
	} {
		if got := panelPath(tc.path, tc.name); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.path, got, tc.want)
		}
	}
}
