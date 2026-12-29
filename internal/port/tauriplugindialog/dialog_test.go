// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriplugindialog

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauripluginfs"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// fake is a Dialog whose dialogs answer at once.
type fake struct {
	*Dialog
	message rfd.AsyncMessageDialog // the last ones that were shown
	file    rfd.AsyncFileDialog
	kind    string
	allowed []string

	result rfd.MessageDialogResult
	picked []string
}

func newFake(t *testing.T) *fake {
	t.Helper()
	f := &fake{}
	ctx := &tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "the app"}}
	ctx.AllowDrop = func(path string, directory, recursive bool) {
		f.allowed = append(f.allowed, path+map[bool]string{true: " directory"}[directory]+map[bool]string{true: " recursive"}[recursive])
	}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	f.Dialog = newDialog(app.Handle())
	f.onMain = func(show, _ func()) error { show(); return nil }
	f.Dialog.message = func(d rfd.AsyncMessageDialog) rfd.DialogFutureType[rfd.MessageDialogResult] {
		f.message = d
		return func() rfd.MessageDialogResult { return f.result }
	}
	f.open = func(d rfd.AsyncFileDialog, directory, multiple bool) rfd.DialogFutureType[[]string] {
		f.file, f.kind = d, map[bool]string{false: "file", true: "folder"}[directory]+map[bool]string{true: "s"}[multiple]
		return func() []string { return f.picked }
	}
	f.save = func(d rfd.AsyncFileDialog) rfd.DialogFutureType[*string] {
		f.file, f.kind = d, "save"
		return func() *string {
			if f.picked == nil {
				return nil
			}
			return &f.picked[0]
		}
	}
	return f
}

// invoke sends a command as the page does, and gives the JSON of the answer or of the error.
func (f *fake) invoke(t *testing.T, cmd, args string) (string, bool) {
	t.Helper()
	got := make(chan ipc.InvokeResponse, 1)
	resolver := ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { got <- r }, cmd, 1, 2)
	if !f.extendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(nil, cmd, ipc.NewInvokeBodyJSON(json.RawMessage(args)), nil), Resolver: resolver}) {
		return "", false
	}
	r := <-got
	if r.IsErr {
		return "error " + string(r.Err.Value), true
	}
	return string(r.Ok.JSON), true
}

func TestCommands(t *testing.T) {
	f := newFake(t)
	for _, cmd := range []string{"ask", "confirm", "allow"} {
		if got, ok := f.invoke(t, cmd, `{}`); ok {
			t.Errorf("the plugin has a command %s: %s", cmd, got)
		}
	}
	if p := Init(); p.Name != "dialog" || !strings.Contains(p.InitializationScript.Script, `window.alert=function(e)`) || !p.InitializationScript.ForMainFrameOnly {
		t.Errorf("plugin %+v", p)
	}
}

func TestSourceDialogCommands(t *testing.T) {
	base := rfd.NewAsyncMessageDialog().SetTitle("the app").SetDescription("m")
	for _, tc := range []struct {
		version, cmd, args string
		buttons            rfd.MessageButtons
		click              rfd.ResultKind
		want               string
	}{
		{"2.0.0", "ask", `{"message":"m","yesButtonLabel":"a"}`, rfd.MessageButtons{Kind: rfd.OkCancel}, rfd.ResultOk, "true"},
		{"2.0.1", "ask", `{"message":"m","cancelButtonLabel":"b"}`, rfd.ButtonOkCancelCustom("Ok", "b"), rfd.ResultCancel, "false"},
		{"2.0.2", "ask", `{"message":"m","okButtonLabel":"a"}`, rfd.MessageButtons{Kind: rfd.YesNo}, rfd.ResultYes, "true"},
		{"2.3.3", "message", `{"message":"m","okButtonLabel":"a","buttons":1}`, rfd.ButtonOkCustom("a"), rfd.ResultOk, "true"},
		{"2.4.0", "message", `{"message":"m","okButtonLabel":"a","buttons":"OkCancel"}`, rfd.MessageButtons{Kind: rfd.OkCancel}, rfd.ResultCancel, `"Cancel"`},
		{"2.6.0", "message", `{"message":"m","okButtonLabel":"a"}`, rfd.ButtonOkCustom("a"), rfd.ResultOk, `"a"`},
		{"2.6.0", "ask", `{"message":"m","yesButtonLabel":""}`, rfd.ButtonOkCancelCustom("", "No"), rfd.ResultOk, "true"},
		{"2.6.0", "ask", `{"message":"m","noButtonLabel":"b"}`, rfd.ButtonOkCancelCustom("Yes", "b"), rfd.ResultCancel, "false"},
		{"2.6.0", "confirm", `{"message":"m","okButtonLabel":"a"}`, rfd.ButtonOkCancelCustom("a", "Cancel"), rfd.ResultOk, "true"},
		{"2.6.0", "confirm", `{"message":"m","cancelButtonLabel":"b"}`, rfd.ButtonOkCancelCustom("Ok", "b"), rfd.ResultCancel, "false"},
		{"2.7.0", "message", `{"message":"m","okButtonLabel":1}`, rfd.MessageButtons{Kind: rfd.Ok}, rfd.ResultOk, `"Ok"`},
	} {
		f := newFake(t)
		f.api = apiForVersion(tc.version)
		f.result = rfd.MessageDialogResult{Kind: tc.click}
		if got, handled := f.invoke(t, tc.cmd, tc.args); !handled || got != tc.want || !reflect.DeepEqual(f.message, base.SetButtons(tc.buttons)) {
			t.Errorf("%s %s %s returned %q with %+v, want %s with %+v", tc.version, tc.cmd, tc.args, got, f.message, tc.want, tc.buttons)
		}
	}
}

func TestSourceDialogArguments(t *testing.T) {
	f := newFake(t)
	f.api = apiForVersion("2.6.0")
	for cmd, key := range map[string]string{"ask": "yesButtonLabel", "confirm": "cancelButtonLabel", "message": "okButtonLabel"} {
		got, ok := f.invoke(t, cmd, `{"message":"m","`+key+`":1}`)
		if !ok || !strings.HasPrefix(got, "error ") || !strings.Contains(got, key) || !reflect.DeepEqual(f.message, rfd.AsyncMessageDialog{}) {
			t.Errorf("invalid %s argument %s returned %q, opened %+v", cmd, key, got, f.message)
		}
	}
	// 2.7 removed the commands before the window.confirm shim changed.
	f.api = apiForVersion("2.7.0")
	for _, cmd := range []string{"ask", "confirm"} {
		if _, ok := f.invoke(t, cmd, `{"message":"m"}`); ok {
			t.Errorf("2.7.0 still handled %s", cmd)
		}
	}
	p := Init()
	for version, want := range map[string]string{"2.0.0": confirmIIFE, "2.7.0": confirmIIFE, "2.8.1": confirmIIFE, "2.8.2": initIIFE, "": initIIFE} {
		if got := p.InitializationScriptForVersion(version); got != want {
			t.Errorf("unexpected window.confirm script for %q", version)
		}
	}
}

func TestMessage(t *testing.T) {
	f := newFake(t)
	kind := func(k rfd.ResultKind) rfd.MessageDialogResult { return rfd.MessageDialogResult{Kind: k} }
	base := rfd.NewAsyncMessageDialog().SetTitle("the app").SetDescription("m")
	for _, tc := range []struct {
		args   string
		result rfd.MessageDialogResult
		want   string
		dialog rfd.AsyncMessageDialog
	}{
		{`{"message":"m"}`, kind(rfd.ResultOk), `"Ok"`, base},
		{`{"message":"m","title":"","kind":null,"buttons":null}`, kind(rfd.ResultCancel), `"Cancel"`, base.SetTitle("")},
		{`{"message":"m","title":"t","kind":"WARNING","buttons":"OkCancel"}`, kind(rfd.ResultCancel), `"Cancel"`,
			base.SetTitle("t").SetLevel(rfd.Warning).SetButtons(rfd.MessageButtons{Kind: rfd.OkCancel})},
		{`{"message":"m","kind":"error","buttons":"YesNo"}`, kind(rfd.ResultNo), `"No"`,
			base.SetLevel(rfd.Error).SetButtons(rfd.MessageButtons{Kind: rfd.YesNo})},
		{`{"message":"m","kind":"what","buttons":"YesNoCancel"}`, kind(rfd.ResultYes), `"Yes"`,
			base.SetButtons(rfd.MessageButtons{Kind: rfd.YesNoCancel})},
		{`{"message":"m","buttons":{"OkCustom":"a"}}`, kind(rfd.ResultOk), `"a"`, base.SetButtons(rfd.ButtonOkCustom("a"))},
		{`{"message":"m","buttons":{"OkCancelCustom":["a","b"]}}`, kind(rfd.ResultCancel), `"b"`, base.SetButtons(rfd.ButtonOkCancelCustom("a", "b"))},
		{`{"message":"m","buttons":{"YesNoCancelCustom":["a","b","c"]}}`, kind(rfd.ResultNo), `"b"`, base.SetButtons(rfd.ButtonYesNoCancelCustom("a", "b", "c"))},
		{`{"message":"m","buttons":{"YesNoCancelCustom":["a","b","c"]}}`, rfd.MessageDialogResult{Kind: rfd.ResultCustom, Label: "c"}, `"c"`,
			base.SetButtons(rfd.ButtonYesNoCancelCustom("a", "b", "c"))},
	} {
		f.result = tc.result
		if got, _ := f.invoke(t, "message", tc.args); got != tc.want {
			t.Errorf("%s = %s, want %s", tc.args, got, tc.want)
		}
		if !reflect.DeepEqual(f.message, tc.dialog) {
			t.Errorf("%s shows %+v, want %+v", tc.args, f.message, tc.dialog)
		}
	}
}

func TestMessageArguments(t *testing.T) {
	f := newFake(t)
	for args, want := range map[string]string{
		`{}`:                          "command message missing required key message",
		`{"message":1}`:               "invalid type: integer `1`, expected a string",
		`{"message":"m","buttons":1}`: "invalid type: integer `1`, expected string or map",
		`{"message":"m","buttons":"Maybe"}`: "unknown variant `Maybe`, expected one of `Ok`, `OkCancel`, `YesNo`, `YesNoCancel`, " +
			"`OkCustom`, `OkCancelCustom`, `YesNoCancelCustom`",
		`{"message":"m","buttons":"OkCustom"}`:               "expected newtype variant",
		`{"message":"m","buttons":{"OkCancelCustom":["a"]}}`: "invalid length 1, expected tuple variant MessageDialogButtons::OkCancelCustom with 2 elements",
		`{"message":"m","buttons":{"OkCancelCustom":[]}}`:    "invalid type: unit value, expected tuple variant MessageDialogButtons::OkCancelCustom",
	} {
		if got, _ := f.invoke(t, "message", args); !strings.HasPrefix(got, "error ") || !strings.Contains(got, want) {
			t.Errorf("%s = %s, want %s", args, got, want)
		}
	}
}

func TestKind(t *testing.T) {
	for text, want := range map[string]rfd.MessageLevel{"WARNING": rfd.Warning, "Error": rfd.Error, "WARN\u0130NG": rfd.Info, "other": rfd.Info} {
		var k MessageDialogKind
		if err := k.UnmarshalJSON([]byte(`"` + text + `"`)); err != nil || rfd.MessageLevel(k) != want {
			t.Errorf("%s is %v, %v", text, k, err)
		}
	}
	for _, o := range []json.Unmarshaler{&OpenDialogOptions{}, &SaveDialogOptions{}} {
		if err := o.UnmarshalJSON([]byte(`{"defaultPath":1}`)); err == nil || err.Error() != "invalid type: integer `1`, expected path string" {
			t.Errorf("%T: %v", o, err)
		}
	}
}

func TestOpenAndSave(t *testing.T) {
	f := newFake(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "a file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	quote := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	base := rfd.NewAsyncFileDialog(false).SetCanCreateDirectories(true)
	for _, tc := range []struct {
		cmd, options string
		picked       []string
		want, kind   string
		dialog       rfd.AsyncFileDialog
		allowed      []string
	}{
		{"open", `{}`, []string{file}, quote(file), "file", base, []string{file}},
		{"open", `{"multiple":true}`, nil, "null", "files", base, nil},
		{"open", `{"multiple":true}`, []string{file, dir}, quote([]string{file, dir}), "files", base, []string{file, dir}},
		{"open", `{"directory":true,"recursive":true,"title":"t"}`, []string{dir}, quote(dir), "folder", base.SetTitle("t"), []string{dir + " directory recursive"}},
		{"open", `{"directory":true,"multiple":true,"canCreateDirectories":false}`, []string{dir}, quote([]string{dir}), "folders",
			base.SetCanCreateDirectories(false), []string{dir + " directory recursive"}},
		{"open", `{"pickerMode":"image","fileAccessMode":"scoped","filters":[{"name":"n","extensions":["a","b"]}],"defaultPath":` + quote(dir) + `}`, nil, "null", "file",
			base.SetDirectory(dir).AddFilter("n", []string{"a", "b"}), nil},
		{"save", `{"defaultPath":` + quote(file) + `}`, []string{file}, quote(file), "save", base.SetDirectory(dir).SetFileName("a file"), []string{file}},
		{"save", `{"defaultPath":` + quote(filepath.Join(dir, "new", "x.txt")) + `}`, nil, "null", "save",
			base.SetDirectory(filepath.Join(dir, "new")).SetFileName("x.txt"), nil},
		{"save", `{"defaultPath":"x.txt"}`, nil, "null", "save", base.SetFileName("x.txt"), nil},
		{"save", `{"defaultPath":""}`, nil, "null", "save", base.SetDirectory(""), nil},
	} {
		f.picked, f.allowed = append([]string(nil), tc.picked...), nil
		got, _ := f.invoke(t, tc.cmd, `{"options":`+tc.options+`}`)
		if got != tc.want || f.kind != tc.kind {
			t.Errorf("%s %s = %s of %s, want %s of %s", tc.cmd, tc.options, got, f.kind, tc.want, tc.kind)
		}
		if !reflect.DeepEqual(f.file, tc.dialog) {
			t.Errorf("%s %s shows %+v, want %+v", tc.cmd, tc.options, f.file, tc.dialog)
		}
		if !reflect.DeepEqual(f.allowed, tc.allowed) {
			t.Errorf("%s %s allows %q, want %q", tc.cmd, tc.options, f.allowed, tc.allowed)
		}
	}
	for args, want := range map[string]string{
		`{}`:                                  "command open missing required key options",
		`{"options":1}`:                       "expected struct OpenDialogOptions",
		`{"options":{"multiple":null}}`:       "invalid type: null, expected a boolean",
		`{"options":{"filters":[{}]}}`:        "missing field `name`",
		`{"options":{"fileAccessMode":"no"}}`: "unknown variant `no`, expected `copy` or `scoped`",
	} {
		if got, _ := f.invoke(t, "open", args); !strings.Contains(got, want) {
			t.Errorf("%s = %s, want %s", args, got, want)
		}
	}
}

// What the person chose is opened for pages in tauri-plugin-fs too, and a folder with all below only if the page asks for it.
func TestScopeOfFS(t *testing.T) {
	f := newFake(t)
	if err := tauripluginfs.Init().Initialize(f.app, nil); err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(dir, name) }
	for _, name := range []string{"flat/x", "deep/x", "file", "saved"} {
		_ = os.MkdirAll(filepath.Dir(at(name)), 0o755)
		if err := os.WriteFile(at(name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range [][3]string{{"open", `{}`, "file"}, {"save", `{}`, "saved"}, {"open", `{"directory":true}`, "flat"}, {"open", `{"directory":true,"recursive":true}`, "deep"}} {
		f.picked = []string{at(c[2])}
		if got, ok := f.invoke(t, c[0], `{"options":`+c[1]+`}`); !ok || strings.HasPrefix(got, "error") {
			t.Fatal(got)
		}
	}
	scope := tauripluginfs.Scope(f.app)
	for name, want := range map[string]bool{"file": true, "saved": true, "flat/x": true, "flat/a/b": false, "deep/x": true, "deep/a/b": true, "other": false} {
		if got := scope.IsAllowed(at(name)); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A command that comes after the event loop has ended answers with the error of it.
func TestAfterTheLoop(t *testing.T) {
	f := newFake(t)
	f.onMain = func(func(), func()) error { return errors.New("the loop ended") }
	for cmd, args := range map[string]string{"open": `{"options":{}}`, "save": `{"options":{}}`, "message": `{"message":""}`} {
		if got, _ := f.invoke(t, cmd, args); got != `error "the loop ended"` {
			t.Errorf("%s = %s", cmd, got)
		}
	}
}

// The dialog starts on the event loop. Its worker can already be waiting
// for an answer while the command is still handing off to that loop.
func TestBlockingWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		waiting, answer := make(chan struct{}), make(chan int, 1)
		d := &Dialog{onMain: func(show, _ func()) error {
			show()
			synctest.Wait()
			select {
			case <-waiting:
			default:
				t.Error("worker did not start from the main-thread callback")
			}
			answer <- 17
			return nil
		}}
		got, err := blocking(d, func() rfd.DialogFutureType[int] {
			return func() int { close(waiting); return <-answer }
		})
		if got != 17 || err != nil {
			t.Fatalf("got %d, %v", got, err)
		}
	})
}

// A panic is owned by the command's async resolver, including when the
// dialog is polled by a separate worker.
func TestBlockingPanic(t *testing.T) {
	d := &Dialog{onMain: func(show, _ func()) error { show(); return nil }}
	const failure = "dialog failed"
	defer func() {
		if got := recover(); got != failure {
			t.Fatalf("panic = %v", got)
		}
	}()
	_, _ = blocking(d, func() rfd.DialogFutureType[int] {
		return func() int { panic(failure) }
	})
}

func TestBlockingDispatchError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		failed := errors.New("event loop ended")
		d := &Dialog{onMain: func(show, _ func()) error { show(); return failed }}
		got, err := blocking(d, func() rfd.DialogFutureType[int] {
			return func() int { return 10 }
		})
		if got != 0 || !errors.Is(err, failed) {
			t.Fatalf("got %d, %v", got, err)
		}
	})
}
