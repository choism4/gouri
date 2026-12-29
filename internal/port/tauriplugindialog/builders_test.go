package tauriplugindialog

import (
	"encoding/json"
	"reflect"
	"testing"
	"testing/synctest"

	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/tauri"
)

func TestBackendMessageButtons(t *testing.T) {
	f := newFake(t)
	for _, tt := range []struct {
		buttons rfd.MessageButtons
		pressed rfd.ResultKind
		json    string
		ok      bool
	}{
		{rfd.MessageButtons{}, rfd.ResultOk, `"Ok"`, true},
		{rfd.MessageButtons{Kind: rfd.YesNo}, rfd.ResultNo, `"No"`, false},
		{rfd.ButtonOkCustom("Done"), rfd.ResultOk, `"Done"`, true},
		{rfd.ButtonOkCancelCustom("Continue", "Ok"), rfd.ResultCancel, `"Ok"`, false},
		{rfd.ButtonYesNoCancelCustom("Save", "Discard", "Later"), rfd.ResultYes, `"Save"`, true},
		{rfd.ButtonYesNoCancelCustom("Save", "Discard", "Later"), rfd.ResultCancel, `"Later"`, false},
	} {
		f.result = rfd.MessageDialogResult{Kind: tt.pressed}
		b := f.Message("Draft").Kind(MessageDialogKind(rfd.Warning)).Buttons(MessageDialogButtons(tt.buttons))
		answer, err := b.BlockingShowWithResult()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := json.Marshal(answer); err != nil || string(got) != tt.json {
			t.Fatalf("button = %s, %v, want %s", got, err, tt.json)
		}
		want := rfd.NewAsyncMessageDialog().SetTitle("the app").SetDescription("Draft").SetLevel(rfd.Warning).SetButtons(tt.buttons)
		if !reflect.DeepEqual(f.message, want) {
			t.Fatalf("message = %#v, want %#v", f.message, want)
		}
		if got, err := b.BlockingShow(); err != nil || got != tt.ok {
			t.Fatalf("accepted = %v, %v for %s", got, err, tt.json)
		}
		ch := make(chan MessageDialogResult)
		if err := b.Title("Custom").ShowWithResult(func(res MessageDialogResult) { ch <- res }); err != nil {
			t.Fatal(err)
		}
		if got := <-ch; got != answer || !reflect.DeepEqual(f.message, want.SetTitle("Custom")) {
			t.Fatalf("callback = %v, %#v", got, f.message)
		}
	}
}

func TestBackendFileSelection(t *testing.T) {
	f := newFake(t)
	extensions := []string{"txt", "md"}
	b := f.File().SetTitle("Choose").SetFileName("a.txt").SetDirectory("/tmp").SetCanCreateDirectories(false).AddFilter("Notes", extensions)
	extensions[0] = "exe"
	spec := rfd.NewAsyncFileDialog(false).SetTitle("Choose").SetFileName("a.txt").SetDirectory("/tmp").SetCanCreateDirectories(false).AddFilter("Notes", []string{"txt", "md"})
	for name, run := range map[string]func() (*string, error){"file": b.BlockingPickFile, "folder": b.BlockingPickFolder, "save": b.BlockingSaveFile} {
		f.picked = []string{"a.txt"}
		if got, err := run(); err != nil || got == nil || *got != "a.txt" || f.kind != name || !reflect.DeepEqual(f.file, spec) {
			t.Errorf("%s = %v, %v, %s, %#v", name, got, err, f.kind, f.file)
		}
		f.picked = nil
		if got, err := run(); err != nil || got != nil {
			t.Errorf("%s after cancel = %v, %v", name, got, err)
		}
	}
	for name, run := range map[string]func(func(*[]string)) error{"files": b.PickFiles, "folders": b.PickFolders} {
		for _, picked := range [][]string{nil, {}, {"a.txt", "b.md"}} {
			f.picked = picked
			ch := make(chan *[]string)
			if err := run(func(v *[]string) { ch <- v }); err != nil {
				t.Fatal(err)
			}
			got := <-ch
			if (got == nil) != (picked == nil) || got != nil && !reflect.DeepEqual(*got, picked) || f.kind != name {
				t.Fatalf("%s, selection %v returned %v, %s", name, picked, got, f.kind)
			}
		}
	}
	if len(f.allowed) != 0 {
		t.Fatalf("backend picker changed frontend scope: %v", f.allowed)
	}
}

func TestBackendCallbacksAndDroppedJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var work, lost func()
		d := &Dialog{onMain: func(w, l func()) error { work, lost = w, l; return nil }}
		b := d.File()
		d.open = func(rfd.AsyncFileDialog, bool, bool) rfd.DialogFutureType[[]string] {
			return func() []string { return []string{"notes"} }
		}
		ch := make(chan *string)
		if err := b.PickFile(func(v *string) { ch <- v }); err != nil {
			t.Fatal(err)
		}
		work()
		if got := <-ch; got == nil || *got != "notes" {
			t.Fatalf("worker path = %v", got)
		}
		done := make(chan error)
		go func() { _, err := b.BlockingPickFiles(); done <- err }()
		synctest.Wait()
		lost()
		if err := <-done; err == nil {
			t.Fatal("lost job looked like a user cancellation")
		}
	})
}

func TestBackendInvalidParents(t *testing.T) {
	f := newFake(t)
	var closed *tauri.Window
	if _, err := f.File().SetParent(closed).BlockingPickFolder(); err == nil {
		t.Fatal("accepted a missing window")
	}
	if err := f.Message("No").Parent(nil).Show(func(bool) {}); err == nil {
		t.Fatal("invalid message parent accepted")
	}
	if err := f.File().SaveFile(nil); err == nil {
		t.Fatal("accepted a nil callback")
	}
}

func TestBackendBlockingSelectionsAndCallbacks(t *testing.T) {
	f := newFake(t)
	f.picked = []string{"notes", "draft"}
	files := f.File()
	for name, selectMany := range map[string]func() (*[]string, error){"files": files.BlockingPickFiles, "folders": files.BlockingPickFolders} {
		values, err := selectMany()
		if err != nil || values == nil || !reflect.DeepEqual(*values, f.picked) || f.kind != name {
			t.Fatalf("%s: %v %v", name, values, err)
		}
		f.picked = nil
		if canceled, err := selectMany(); err != nil || canceled != nil {
			t.Fatalf("canceled %s: %v %v", name, canceled, err)
		}
		f.picked = []string{"notes", "draft"}
	}
	for name, show := range map[string]func(func(*string)) error{"file": files.PickFile, "folder": files.PickFolder, "save": files.SaveFile} {
		ch := make(chan *string)
		if err := show(func(v *string) { ch <- v }); err != nil {
			t.Fatal(err)
		}
		if got := <-ch; got == nil || *got != "notes" || f.kind != name {
			t.Fatalf("%s: %v", name, got)
		}
	}
	f.result = rfd.MessageDialogResult{Kind: rfd.ResultYes}
	answer := make(chan bool)
	if err := f.Message("Save?").Buttons(MessageDialogButtons{Kind: rfd.YesNo}).Show(func(v bool) { answer <- v }); err != nil {
		t.Fatal(err)
	}
	if !<-answer {
		t.Fatal("Yes returned false")
	}
}
