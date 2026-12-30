//go:build (darwin && !ios) || windows || (linux && !android)

package desktopdialog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/port/rfd"
)

// What @tauri-apps/plugin-dialog sends for its buttons, and the answers it compares with.
func TestDialogButtonsOfTheGuest(t *testing.T) {
	result := func(kind rfd.ResultKind) rfd.MessageDialogResult { return rfd.MessageDialogResult{Kind: kind} }
	custom := func(label string) rfd.MessageDialogResult {
		return rfd.MessageDialogResult{Kind: rfd.ResultCustom, Label: label}
	}
	for _, tc := range []struct {
		buttons string
		want    rfd.MessageButtons
		answers map[rfd.MessageDialogResult]string
	}{
		{`"Ok"`, rfd.MessageButtons{Kind: rfd.Ok}, map[rfd.MessageDialogResult]string{result(rfd.ResultOk): "Ok"}},
		{`"OkCancel"`, rfd.MessageButtons{Kind: rfd.OkCancel}, map[rfd.MessageDialogResult]string{result(rfd.ResultCancel): "Cancel"}},
		{`"YesNo"`, rfd.MessageButtons{Kind: rfd.YesNo}, map[rfd.MessageDialogResult]string{result(rfd.ResultNo): "No", result(rfd.ResultCancel): "Cancel"}},
		{`"YesNoCancel"`, rfd.MessageButtons{Kind: rfd.YesNoCancel}, map[rfd.MessageDialogResult]string{result(rfd.ResultYes): "Yes"}},
		{`{"OkCustom":"Fine"}`, rfd.ButtonOkCustom("Fine"), map[rfd.MessageDialogResult]string{result(rfd.ResultOk): "Fine", custom("Fine"): "Fine", result(rfd.ResultCancel): "Cancel"}},
		{`{"OkCancelCustom":["Save","Discard"]}`, rfd.ButtonOkCancelCustom("Save", "Discard"),
			map[rfd.MessageDialogResult]string{result(rfd.ResultOk): "Save", result(rfd.ResultCancel): "Discard", custom("Discard"): "Discard"}},
		{`{"YesNoCancelCustom":["Save","Discard","Stay"]}`, rfd.ButtonYesNoCancelCustom("Save", "Discard", "Stay"),
			map[rfd.MessageDialogResult]string{result(rfd.ResultYes): "Save", result(rfd.ResultNo): "Discard", result(rfd.ResultCancel): "Stay"}},
		{`{"ok":"Save","cancel":"Discard"}`, rfd.ButtonOkCancelCustom("Save", "Discard"), nil},
	} {
		got := dialogButtons(MessageDialogOptions{Buttons: json.RawMessage(tc.buttons)}.ResolveButtons())
		if got != tc.want {
			t.Errorf("%s = %v, want %v", tc.buttons, got, tc.want)
		}
		for answer, want := range tc.answers {
			if label := dialogLabel(answer, got); label != want {
				t.Errorf("%s: %v is %q, want %q", tc.buttons, answer, label, want)
			}
		}
	}
}

type fakeOwner struct {
	parent string
	here   bool
	err    error
}

func (f *fakeOwner) Call(fn func()) error {
	if f.err == nil {
		fn()
	}
	return f.err
}

func (f *fakeOwner) Parent(label string) uintptr { f.parent = label; return 0 }
func (f *fakeOwner) OnOwnerThread() bool         { return f.here }

func TestAskCancelledBeforeDisplay(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	desktopowner.SetDialog(&fakeOwner{err: errors.New("contacted owner")})
	defer desktopowner.SetDialog(nil)
	if yes, err := Ask(ctx, AskDialogOptions{}); yes || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled ask returned %v, %v", yes, err)
	}
}

// A dialog belongs to the window that asked, and an application that ended shows none.
func TestDialogOfTheOwner(t *testing.T) {
	if _, err := showDialog(t.Context(), func(*rfd.RawWindowHandle, bool) rfd.DialogFutureType[string] { panic("shown") }); !errors.Is(err, ErrNoApplication) {
		t.Errorf("without an application: %v", err)
	}
	defer desktopowner.SetDialog(nil)
	for _, here := range []bool{false, true} {
		desktopowner.SetDialog(&fakeOwner{here: here})
		got, err := showDialog(t.Context(), func(_ *rfd.RawWindowHandle, blocking bool) rfd.DialogFutureType[string] {
			if blocking != here {
				t.Errorf("the caller is on the owner thread: %v, the dialog turns its loop: %v", here, blocking)
			}
			return func() string { return "answer" }
		})
		if got != "answer" || err != nil {
			t.Errorf("answer %q, %v", got, err)
		}
	}

	gone := errors.New("the application ended")
	desktopowner.SetDialog(&fakeOwner{err: gone})
	if _, err := MessageWithButtons(t.Context(), MessageDialogOptions{}); !errors.Is(err, gone) {
		t.Errorf("message: %v", err)
	}
	if yes, err := Ask(t.Context(), AskDialogOptions{}); yes || !errors.Is(err, gone) {
		t.Errorf("ask: %v, %v", yes, err)
	}
	if _, ok, err := Open(t.Context(), OpenDialogOptions{}); ok || !errors.Is(err, gone) {
		t.Errorf("open: %v, %v", ok, err)
	}
	if _, ok, err := Save(t.Context(), SaveDialogOptions{}); ok || !errors.Is(err, gone) {
		t.Errorf("save: %v, %v", ok, err)
	}
}

func TestRfdFileDialog(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	base := rfd.NewAsyncFileDialog(true).SetCanCreateDirectories(true)
	no := false
	images := []FileFilter{{Name: "Images", Extensions: []string{".png", "*.jpg", "gif"}}, {Name: "All", Extensions: []string{"*"}}}
	filtered := base.AddFilter("Images", []string{"png", "jpg", "gif"})
	if runtime.GOOS != "darwin" {
		filtered = filtered.AddFilter("All", []string{"*"})
	}
	for name, tc := range map[string]struct{ got, want rfd.AsyncFileDialog }{
		"nothing":         {rfdFileDialog(nil, "", "", nil, nil), base},
		"a directory":     {rfdFileDialog(nil, "title", dir, &no, nil), base.SetCanCreateDirectories(false).SetTitle("title").SetDirectory(dir)},
		"a file":          {rfdFileDialog(nil, "", filepath.Join(dir, "file"), nil, nil), base.SetDirectory(dir).SetFileName("file")},
		"a missing file":  {rfdFileDialog(nil, "", filepath.Join(dir, "new"), nil, nil), base.SetDirectory(dir).SetFileName("new")},
		"a name":          {rfdFileDialog(nil, "", "new.txt", nil, nil), base.SetFileName("new.txt")},
		"types":           {rfdFileDialog(nil, "", "", nil, images), filtered},
		"all files":       {rfdFileDialog(nil, "", "", nil, []FileFilter{images[0], {Name: "All", Extensions: []string{"*.*"}}}), filtered},
		"another window ": {rfdFileDialog(&rfd.RawWindowHandle{HWND: 1}, "", "", nil, nil), base.SetParent(rfd.RawWindowHandle{HWND: 1})},
	} {
		if !reflect.DeepEqual(tc.got, tc.want) {
			t.Errorf("%s: %+v, want %+v", name, tc.got, tc.want)
		}
	}
}
