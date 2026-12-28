package tauripluginclipboardmanager

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/arboard"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// fake is a clipboard that writes down what it is asked.
type fake struct {
	calls []string
	err   error
}

func (f *fake) add(call string) error {
	f.calls = append(f.calls, call)
	return f.err
}
func (f *fake) Text() (string, error)    { return "text", f.add("Text") }
func (f *fake) SetText(s string) error   { return f.add("SetText " + s) }
func (f *fake) SetSecret(s string) error { return f.add("SetSecret " + s) }
func (f *fake) SetHTML(html string, alt *string) error {
	if alt == nil {
		return f.add("SetHTML " + html)
	}
	return f.add("SetHTML " + html + " alt " + *alt)
}
func (f *fake) Image() (arboard.ImageData, error) {
	return arboard.ImageData{Width: 1, Height: 2, Bytes: []byte{1, 2, 3, 4, 5, 6, 7, 8}}, f.add("Image")
}
func (f *fake) SetImage(i arboard.ImageData) error {
	b, _ := json.Marshal([]any{i.Width, i.Height, len(i.Bytes)})
	return f.add("SetImage " + string(b))
}
func (f *fake) Clear() error { return f.add("Clear") }
func (f *fake) Close()       { _ = f.add("Close") }

func plugin(t *testing.T, s system, err error) *tauri.Plugin {
	t.Helper()
	before := newSystem
	t.Cleanup(func() { newSystem = before })
	newSystem = func() (system, error) { return s, err }
	p := Init()
	if err := p.Initialize(nil, nil); err != nil {
		t.Fatal(err)
	}
	return p
}

// call returns the JSON of the answer, or "error " and the JSON of the error.
func call(t *testing.T, p *tauri.Plugin, command, args string) string {
	t.Helper()
	got := make(chan ipc.InvokeResponse, 1)
	resolver := ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		got <- r
	}, "plugin:clipboard-manager|"+command, 1, 2)
	message := ipc.NewInvokeMessage(nil, command, ipc.NewInvokeBodyJSON(json.RawMessage(args)), nil)
	if !p.ExtendAPI(ipc.Invoke{Message: message, Resolver: resolver}) {
		return "not handled"
	}
	r := <-got
	if r.IsErr {
		b, _ := json.Marshal(r.Err)
		return "error " + string(b)
	}
	b, _ := json.Marshal(r.Ok)
	return string(b)
}

func TestCommands(t *testing.T) {
	f := &fake{}
	p := plugin(t, f, nil)
	if p.Name != "clipboard-manager" {
		t.Error(p.Name)
	}
	for _, c := range [][3]string{
		{"write_text", `{"text":"a","label":"for Android"}`, "SetText a"},
		{"write_text", `{"text":""}`, "SetText "},
		{"write_secret", `{"text":"s"}`, "SetSecret s"},
		{"write_html", `{"html":"<b>a</b>"}`, "SetHTML <b>a</b>"},
		{"write_html", `{"html":"<b>a</b>","altText":null}`, "SetHTML <b>a</b>"},
		{"write_html", `{"html":"<b>a</b>","altText":"a"}`, "SetHTML <b>a</b> alt a"},
		{"write_image", `{"image":{"rgba":[1,2,3,4,5,6,7,8],"width":2,"height":1}}`, "SetImage [2,1,8]"},
		{"read_text", `{}`, "Text"},
		{"clear", `{}`, "Clear"},
	} {
		f.calls = nil
		if got := call(t, p, c[0], c[1]); strings.HasPrefix(got, "error") || got == "not handled" {
			t.Errorf("%s: %s", c[0], got)
		}
		if !reflect.DeepEqual(f.calls, []string{c[2]}) {
			t.Errorf("%s: %q, want %q", c[0], f.calls, c[2])
		}
	}
	f.calls = nil
	for _, c := range [][3]string{
		{"write_text", `{}`, "missing required key text"},
		{"write_text", `{"text":1}`, "invalid type"},
		{"write_text", `{"text":"a","label":1}`, "label"},
		{"write_html", `{"html":"a","altText":1}`, "altText"},
		{"write_image", `{"image":{"rgba":"red"}}`, "data did not match any variant of untagged enum JsImage"},
	} {
		if got := call(t, p, c[0], c[1]); !strings.HasPrefix(got, "error") || !strings.Contains(got, c[2]) {
			t.Errorf("%s %s: %s", c[0], c[1], got)
		}
	}
	if len(f.calls) > 0 {
		t.Errorf("a refused call reached the clipboard: %q", f.calls)
	}
	if got := call(t, p, "paste", `{}`); got != "not handled" {
		t.Error(got)
	}
	f.err = arboard.ErrContentNotAvailable
	if got := call(t, p, "read_text", `{}`); !strings.HasPrefix(got, "error") || !strings.Contains(got, arboard.ErrContentNotAvailable.Error()) {
		t.Error(got)
	}
}

func TestBorrowedTextArguments(t *testing.T) {
	f := &fake{}
	p := plugin(t, f, nil)
	for cmd, raw := range map[string]string{
		"write_text":   `{"text":false}`,
		"write_secret": `{"text":null}`,
		"write_html":   `{"html":"text","altText":1}`,
	} {
		if got := call(t, p, cmd, raw); !strings.Contains(got, "expected a borrowed string") {
			t.Errorf("%s: %s", cmd, got)
		}
	}
	if len(f.calls) > 0 {
		t.Errorf("unexpected writes: %v", f.calls)
	}
}

func TestWithoutClipboard(t *testing.T) {
	p := plugin(t, nil, errors.New("no display"))
	for range 2 {
		if got := call(t, p, "read_text", `{}`); !strings.Contains(got, "no display") {
			t.Error(got)
		}
	}
	p.OnEvent(nil, tauri.RunEvent{Runtime: rt.RunEventExit{}})
}

func TestEnd(t *testing.T) {
	f := &fake{}
	p := plugin(t, f, nil)
	p.OnEvent(nil, tauri.RunEvent{Runtime: rt.RunEventReady{}})
	if len(f.calls) > 0 {
		t.Error(f.calls)
	}
	p.OnEvent(nil, tauri.RunEvent{Runtime: rt.RunEventExit{}})
	p.OnEvent(nil, tauri.RunEvent{Runtime: rt.RunEventExit{}})
	if got := call(t, p, "write_text", `{"text":"late"}`); !strings.HasPrefix(got, "error") {
		t.Error(got)
	}
	if !reflect.DeepEqual(f.calls, []string{"Close"}) {
		t.Error(f.calls)
	}
}

func TestReadImageByVersion(t *testing.T) {
	for _, tc := range []struct {
		version string
		png     bool
	}{
		{"2.0.0", true}, {"2.0.1", true}, {"2.0.2", false}, {"2.5.0", false}, {"", false},
	} {
		c := &Clipboard{system: &fake{}, pngImages: legacyPNG(tc.version)}
		img, err := c.ReadImage()
		if err != nil {
			t.Fatal(err)
		}
		if img.Width() != 1 || img.Height() != 2 || bytes.HasPrefix(img.RGBA(), []byte("\x89PNG")) != tc.png {
			t.Errorf("%q: %dx%d %x", tc.version, img.Width(), img.Height(), img.RGBA())
		}
	}
}

func TestReadImage(t *testing.T) {
	c := &Clipboard{system: &fake{}}
	img, err := c.ReadImage()
	if err != nil || img.Width() != 1 || img.Height() != 2 || !reflect.DeepEqual(img.RGBA(), []byte{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Errorf("%v %v", img, err)
	}
	c.system = &fake{err: arboard.ErrContentNotAvailable}
	if _, err := c.ReadImage(); err != arboard.ErrContentNotAvailable {
		t.Error(err)
	}
}
