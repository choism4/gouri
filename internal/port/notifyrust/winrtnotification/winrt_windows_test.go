//go:build windows

// Copyright 2017-2022 allenbenz <allenbenz@users.noreply.github.com>
// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package winrtnotification

import (
	"encoding/xml"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

// contentXML is template.Content().GetXml() of the upstream tests.
func contentXML(t *testing.T, toast object) string {
	t.Helper()
	content, err := toast.get("Content", slotContent)
	if err != nil {
		t.Fatal(err)
	}
	defer content.release()
	serializer, err := content.cast(iidXmlNodeSerializer)
	if err != nil {
		t.Fatal(err)
	}
	defer serializer.release()
	var text hstring
	if err := serializer.call("GetXml", slotGetXml, uintptr(unsafe.Pointer(&text))); err != nil {
		t.Fatal(err)
	}
	owned.Add(1)
	return text.take()
}

// Windows escapes the text, so markup in a title or a button stays text.
func TestTextIsNotMarkup(t *testing.T) {
	const title, label, id = `<b>&"알림"😀</text>`, `a"<b>&'`, "it's <1>"
	toast, err := New(PowershellAppID).Title(title).AddButton(label, id).createTemplate()
	if err != nil {
		t.Fatal(err)
	}
	defer toast.release()
	var got struct {
		Text   string `xml:"visual>binding>text"`
		Action struct {
			Content   string `xml:"content,attr"`
			Arguments string `xml:"arguments,attr"`
		} `xml:"actions>action"`
	}
	content := contentXML(t, toast)
	if err := xml.Unmarshal([]byte(content), &got); err != nil {
		t.Fatalf("%v in %s", err, content)
	}
	if got.Text != title || got.Action.Content != label || got.Action.Arguments != id {
		t.Errorf("read back %+v from %s", got, content)
	}
}

func liveHandlers() int {
	handlersMu.Lock()
	defer handlersMu.Unlock()
	return len(handlers)
}

// The document as Windows writes it. Nothing is shown.
func TestCreateTemplateOnWindows(t *testing.T) {
	sound, err := SoundLoop("Call")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		toast *Toast
		want  string
	}{
		{"create_template_xml_simple", New(PowershellAppID).Sound(nil),
			`<toast><visual><binding template="ToastGeneric"/></visual><audio silent="true"/></toast>`},
		{"loop", New(PowershellAppID).Sound(&sound),
			`<toast><visual><binding template="ToastGeneric"/></visual><audio src="ms-winsoundevent:Notification.Looping.Call" loop="true"/></toast>`},
		{"create_template_xml_full", New(PowershellAppID).Image(`C:\flower.jpeg`, "flower").
			Title("title").Text1("line1").Text2("line2").Duration(DurationShort).Sound(nil),
			`<toast duration="short"><visual><binding template="ToastGeneric"><image id="1" src="file:///C:\flower.jpeg" alt="flower"/>` +
				`<text id="1">title</text><text id="2">line1</text><text id="3">line2</text></binding></visual><audio silent="true"/></toast>`},
	} {
		toast, err := c.toast.createTemplate()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := contentXML(t, toast); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		toast.release()
	}
}

// Nothing is left of a toast: no string, no object, and no handler, which only the end of the
// ToastNotification itself releases. Goroutines move between threads meanwhile.
func TestTemplateIsReleased(t *testing.T) {
	before := owned.Load()
	var dropped atomic.Int32
	const workers, rounds = 4, 100
	errs := make(chan error, workers)
	for range workers {
		go func() {
			for i := range rounds {
				toast, err := New(PowershellAppID).Title(fmt.Sprint("round ", i)).AddButton("Yes", "y").createTemplate()
				if err != nil {
					errs <- err
					return
				}
				for _, h := range []struct {
					slot uintptr
					*handler
				}{
					{slotActivated, &handler{iid: iidActivatedHandler, activated: func(*string) {}, dropped: func() { dropped.Add(1) }}},
					{slotDismissed, &handler{iid: iidDismissedHandler, dismissed: func(*ToastDismissalReason) {}, dropped: func() { dropped.Add(1) }}},
				} {
					o := h.newObject()
					err := toast.call("add", h.slot, uintptr(o.p), uintptr(unsafe.Pointer(new(int64))))
					o.release()
					if err != nil {
						errs <- err
						return
					}
				}
				toast.release()
			}
			errs <- nil
		}()
	}
	for range workers {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if n := owned.Load(); n != before {
		t.Errorf("%d strings or objects were not released", n-before)
	}
	if n := dropped.Load(); n != 2*workers*rounds {
		t.Errorf("%d handlers were dropped, want %d", n, 2*workers*rounds)
	}
	if n := liveHandlers(); n != 0 {
		t.Errorf("%d handlers are alive", n)
	}
}

// The handler as Windows sees it, through its table of methods.
func TestHandlerObject(t *testing.T) {
	var actions []*string
	dropped := false
	h := &handler{iid: iidActivatedHandler, activated: func(a *string) { actions = append(actions, a) }, dropped: func() { dropped = true }}
	o := h.newObject()
	for _, iid := range []win32.GUID{iidActivatedHandler, win32.IIDUnknown, iidAgileObject} {
		same, err := o.cast(iid)
		if err != nil || same != o {
			t.Errorf("QueryInterface(%v) = %v, %v", iid, same, err)
			continue
		}
		same.release()
	}
	if _, err := o.cast(iidDismissedHandler); err == nil {
		t.Error("the handler of one event answers for the other")
	}
	// An argument that is not a ToastActivatedEventArgs, and none at all, are a click on the toast.
	doc, err := newDocument()
	if err != nil {
		t.Fatal(err)
	}
	const slotInvoke = 3
	for _, args := range []unsafe.Pointer{nil, doc.p} {
		if err := o.call("Invoke", slotInvoke, 0, uintptr(args)); err != nil {
			t.Error(err)
		}
	}
	doc.release()
	if len(actions) != 2 || actions[0] != nil || actions[1] != nil {
		t.Errorf("actions = %v", actions)
	}
	if dropped {
		t.Error("dropped while there is a reference")
	}
	o.release()
	if !dropped {
		t.Error("not dropped with the last reference")
	}
}

// Real toasts, one after the other. Each is hidden by the application, which ends it: Windows then
// lets go of the toast, and with it of the handlers. Windows has to call a handler with the reason.
func TestNativeToasts(t *testing.T) {
	guitest.Require(t)
	before := owned.Load()
	var dropped, hidden, other atomic.Int32
	const (
		rounds      = 20
		slotSetting = slotHide + 1 // NotificationSetting: 0 is Enabled
	)
	setting := new(int32)
	for i := range rounds {
		toast := New(PowershellAppID).Title(fmt.Sprintf("Gouri test %d", i)).Text1("").Text2("body").
			Duration(DurationShort).Sound(nil).AddButton("Yes", "yes").
			OnActivated(func(*string) { other.Add(1) }, func() { dropped.Add(1) }).
			OnDismissed(func(reason *ToastDismissalReason) {
				if reason != nil && *reason == ToastDismissalReasonApplicationHidden {
					hidden.Add(1)
				} else {
					other.Add(1)
				}
			}, func() { dropped.Add(1) })
		shown, notifier, err := toast.show()
		if err != nil {
			t.Fatalf("toast %d: %v", i, err)
		}
		if i%2 == 1 {
			time.Sleep(500 * time.Millisecond) // every other toast has time to appear
		}
		if err := notifier.call("Hide", slotHide, uintptr(shown.p)); err != nil {
			t.Errorf("hide toast %d: %v", i, err)
		}
		if i == rounds-1 {
			if err := notifier.call("Setting", slotSetting, uintptr(unsafe.Pointer(setting))); err != nil {
				t.Errorf("setting: %v", err)
			}
		}
		shown.release()
		notifier.release()
	}
	deadline := time.Now().Add(60 * time.Second)
	for liveHandlers() != 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("%d toasts: %d reported hidden by the application, %d other events", rounds, hidden.Load(), other.Load())
	if hidden.Load() == 0 {
		t.Errorf("no toast was reported as hidden by the application; %d other events; the notification setting is %d", other.Load(), *setting)
	}
	if n := liveHandlers(); n != 0 {
		t.Errorf("%d handlers are still held", n)
	}
	if n := dropped.Load(); n != 2*rounds {
		t.Errorf("%d handlers were dropped, want %d", n, 2*rounds)
	}
	if n := owned.Load(); n != before {
		t.Errorf("%d strings or objects were not released", n-before)
	}
}
