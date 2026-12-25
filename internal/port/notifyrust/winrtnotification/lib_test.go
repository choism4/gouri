// Copyright 2017-2022 allenbenz <allenbenz@users.noreply.github.com>
// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package winrtnotification

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

// xml writes an element without escaping, to compare the structure only. Windows escapes the text.
func (e *element) xml() string {
	var b strings.Builder
	b.WriteString("<" + e.name)
	for _, a := range e.attributes {
		b.WriteString(" " + a[0] + `="` + a[1] + `"`)
	}
	if e.text == nil && len(e.children) == 0 {
		return b.String() + "/>"
	}
	b.WriteString(">")
	if e.text != nil {
		b.WriteString(*e.text)
	}
	for _, c := range e.children {
		b.WriteString(c.xml())
	}
	return b.String() + "</" + e.name + ">"
}

func TestTemplate(t *testing.T) {
	loop, err := SoundLoop("Call")
	if err != nil {
		t.Fatal(err)
	}
	mail, _ := ParseSound("Mail")
	alarm, _ := ParseSound("Alarm3")
	const generic = `<visual><binding template="ToastGeneric"/></visual>`
	for _, c := range []struct {
		name  string
		toast *Toast
		old   bool
		want  string
	}{
		{"create_template_xml_simple", New("a").Sound(nil), false,
			`<toast>` + generic + `<audio silent="true"/></toast>`},
		// The expectation of create_template_xml_audio_loop names the element progress. The code creates audio.
		{"create_template_xml_audio_loop", New("a").Sound(&loop), false,
			`<toast>` + generic + `<audio src="ms-winsoundevent:Notification.Looping.Call" loop="true"/></toast>`},
		{"default sound", New("a"), false, `<toast>` + generic + `</toast>`},
		{"event sound", New("a").Sound(&mail), false,
			`<toast>` + generic + `<audio src="ms-winsoundevent:Notification.Mail"/></toast>`},
		{"single sound", New("a").Sound(&alarm), false,
			`<toast>` + generic + `<audio src="ms-winsoundevent:Notification.Looping.Alarm3"/></toast>`},
		{"full", New("a").Image(`C:\p.png`, "flower").Title("title").Text1("line1").Text2("line2").
			Duration(DurationShort).Scenario(ScenarioReminder).Sound(nil).AddButton("Yes", "y").AddButton("No", "n"), false,
			`<toast duration="short" scenario="reminder"><visual><binding template="ToastGeneric">` +
				`<image id="1" src="file:///C:\p.png" alt="flower"/>` +
				`<text id="1">title</text><text id="2">line1</text><text id="3">line2</text></binding></visual>` +
				`<audio silent="true"/><actions><action content="Yes" arguments="y"/><action content="No" arguments="n"/></actions></toast>`},
		{"Windows 8.1", New("a").Title("t").Duration(DurationLong), true,
			`<toast duration="long"><visual><binding template="ToastText04"><text id="1">t</text></binding></visual></toast>`},
		{"Windows 8.1 with an image", New("a").Image("p", ""), true,
			`<toast><visual><binding template="ToastImageAndText04"><image id="1" src="file:///p" alt=""/></binding></visual></toast>`},
	} {
		if got := c.toast.template(!c.old).xml(); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestParseSound(t *testing.T) {
	for _, name := range []string{"Default", "IM", "Mail", "Reminder", "SMS", "Alarm", "Alarm10", "Call", "Call10"} {
		if s, err := ParseSound(name); err != nil || s.String() != name {
			t.Errorf("ParseSound(%q) = %v, %v", name, s, err)
		}
	}
	for _, name := range []string{"", "default", "Alarm1", "Alarm11", "Call1", "Ping"} {
		if _, err := ParseSound(name); err != ErrSoundParsing {
			t.Errorf("ParseSound(%q) error = %v", name, err)
		}
	}
	if _, err := SoundLoop("Mail"); err == nil {
		t.Error("Mail cannot loop")
	}
}

// The identifiers that windows.ui.notifications.h of the Windows SDK gives these two interfaces.
func TestHandlerIdentifiers(t *testing.T) {
	if want := win32.MustParseGUID("{ab54de2d-97d9-5528-b6ad-105afe156530}"); iidActivatedHandler != want {
		t.Errorf("TypedEventHandler<ToastNotification, IInspectable> = %v, want %v", iidActivatedHandler, want)
	}
	if want := win32.MustParseGUID("{61c2402f-0ed0-5a18-ab69-59f4aa99a368}"); iidDismissedHandler != want {
		t.Errorf("TypedEventHandler<ToastNotification, ToastDismissedEventArgs> = %v, want %v", iidDismissedHandler, want)
	}
}
