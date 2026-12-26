// Copyright 2017-2022 allenbenz <allenbenz@users.noreply.github.com>
// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-winrt-notification 0.8.1, src/lib.rs.

// Package winrtnotification translates the part of tauri-winrt-notification 0.8.1 that notify-rust
// 4.19.1 uses. Left out: icon, hero, progress and set_progress, which nothing calls.
//
// The document of a toast is described here, without Windows, and built on the DOM of Windows in
// winrt_windows.go.
package winrtnotification

import (
	"errors"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

// PowershellAppID can be used without an AppUserModelID. The toast then reports its origin as PowerShell.
const PowershellAppID = `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe`

// Toast is Toast.
type Toast struct {
	duration    *Duration
	title       *string
	line1       *string
	line2       *string
	images      []image
	audio       *Sound
	appID       string
	scenario    *Scenario
	onActivated *handler
	onDismissed *handler
	buttons     []button
}

// handler is a TypedEventHandler before it becomes a COM object. dropped runs when the last
// reference to that object is gone, where Rust drops the closure.
type handler struct {
	iid       win32.GUID
	activated func(action *string)
	dismissed func(reason *ToastDismissalReason)
	dropped   func()
}

// Duration is Duration.
type Duration int

const (
	DurationShort Duration = iota // 7 seconds
	DurationLong                  // 25 seconds
)

// Scenario is Scenario.
type Scenario int

const (
	ScenarioDefault Scenario = iota
	ScenarioAlarm
	ScenarioReminder
	ScenarioIncomingCall
)

// ToastDismissalReason is Windows.UI.Notifications.ToastDismissalReason.
type ToastDismissalReason int32

const (
	ToastDismissalReasonUserCanceled      ToastDismissalReason = 0
	ToastDismissalReasonApplicationHidden ToastDismissalReason = 1
	ToastDismissalReasonTimedOut          ToastDismissalReason = 2
)

// Sound is Sound. A loopable sound is Single, or Loop when it lasts as long as the toast.
type Sound struct {
	name string
	kind soundKind
}

type soundKind int

const (
	soundEvent soundKind = iota
	soundSingle
	soundLoop
)

// SoundDefault is Sound::Default.
var SoundDefault = Sound{name: "Default"}

// SoundLoop is Sound::Loop of a loopable sound.
func SoundLoop(name string) (Sound, error) {
	s, err := loopableSound(name)
	s.kind = soundLoop
	return s, err
}

// ErrSoundParsing is SoundParsingError.
var ErrSoundParsing = errors.New("couldn't parse string as a valid sound")

// ParseSound is Sound::from_str.
func ParseSound(s string) (Sound, error) {
	switch s {
	case "Default", "IM", "Mail", "Reminder", "SMS":
		return Sound{name: s}, nil
	}
	return loopableSound(s)
}

func loopableSound(s string) (Sound, error) {
	switch s {
	case "Alarm", "Alarm2", "Alarm3", "Alarm4", "Alarm5", "Alarm6", "Alarm7", "Alarm8", "Alarm9", "Alarm10",
		"Call", "Call2", "Call3", "Call4", "Call5", "Call6", "Call7", "Call8", "Call9", "Call10":
		return Sound{name: s, kind: soundSingle}, nil
	}
	return Sound{}, ErrSoundParsing
}

func (s Sound) String() string { return s.name }

type button struct{ content, action string }

type image struct{ source, altText string }

// New is Toast::new. appID is the AppUserModelID of the running application.
func New(appID string) *Toast {
	sound := SoundDefault
	return &Toast{audio: &sound, appID: appID}
}

func (t *Toast) Title(content string) *Toast { t.title = &content; return t }
func (t *Toast) Text1(content string) *Toast { t.line1 = &content; return t }
func (t *Toast) Text2(content string) *Toast { t.line2 = &content; return t }

func (t *Toast) Duration(d Duration) *Toast { t.duration = &d; return t }
func (t *Toast) Scenario(s Scenario) *Toast { t.scenario = &s; return t }

// Image is Toast::image. The path must be absolute.
func (t *Toast) Image(source, altText string) *Toast {
	if !isNewerThanWindows81() {
		// win81 cannot have more than 1 image and shows nothing if there is more than that
		t.images = nil
	}
	t.images = append(t.images, image{source, altText})
	return t
}

// Sound is Toast::sound. nil silences the toast.
func (t *Toast) Sound(src *Sound) *Toast { t.audio = src; return t }

// AddButton is Toast::add_button. OnActivated receives action when the button is clicked.
func (t *Toast) AddButton(content, action string) *Toast {
	t.buttons = append(t.buttons, button{content, action})
	return t
}

// OnActivated is Toast::on_activated. f runs on a thread of Windows.
func (t *Toast) OnActivated(f func(action *string), dropped func()) *Toast {
	t.onActivated = &handler{iid: iidActivatedHandler, activated: f, dropped: dropped}
	return t
}

// OnDismissed is Toast::on_dismissed. The reason is nil if Windows does not tell it.
func (t *Toast) OnDismissed(f func(reason *ToastDismissalReason), dropped func()) *Toast {
	t.onDismissed = &handler{iid: iidDismissedHandler, dismissed: f, dropped: dropped}
	return t
}

// element is an element of the document that create_template builds.
type element struct {
	name       string
	attributes [][2]string
	text       *string
	children   []*element
}

func newElement(name string, attributes ...[2]string) *element {
	return &element{name: name, attributes: attributes}
}

func (e *element) set(name, value string) {
	e.attributes = append(e.attributes, [2]string{name, value})
}
func (e *element) append(child *element) { e.children = append(e.children, child) }

// template is the document of create_template.
func (t *Toast) template(newerThanWindows81 bool) *element {
	binding := "ToastGeneric"
	if !newerThanWindows81 {
		// Need to do this or an empty placeholder will be shown if no image is set
		binding = "ToastText04"
		if len(t.images) > 0 {
			binding = "ToastImageAndText04"
		}
	}
	toast, visual := newElement("toast"), newElement("visual")
	if t.duration != nil {
		toast.set("duration", map[Duration]string{DurationLong: "long", DurationShort: "short"}[*t.duration])
	}
	if t.scenario != nil {
		toast.set("scenario", map[Scenario]string{
			ScenarioDefault: "", ScenarioAlarm: "alarm", ScenarioReminder: "reminder", ScenarioIncomingCall: "incomingCall",
		}[*t.scenario])
	}
	content := newElement("binding", [2]string{"template", binding})
	for _, i := range t.images {
		// The same ID for all images is what upstream sets.
		content.append(newElement("image",
			[2]string{"id", "1"}, [2]string{"src", "file:///" + i.source}, [2]string{"alt", i.altText}))
	}
	for i, line := range []*string{t.title, t.line1, t.line2} {
		if line != nil {
			text := newElement("text", [2]string{"id", string(rune('1' + i))})
			text.text = line
			content.append(text)
		}
	}
	visual.append(content)
	toast.append(visual)

	switch {
	case t.audio == nil:
		toast.append(newElement("audio", [2]string{"silent", "true"}))
	case *t.audio == SoundDefault:
	case t.audio.kind == soundEvent:
		toast.append(newElement("audio", [2]string{"src", "ms-winsoundevent:Notification." + t.audio.name}))
	default:
		audio := newElement("audio", [2]string{"src", "ms-winsoundevent:Notification.Looping." + t.audio.name})
		if t.audio.kind == soundLoop {
			audio.set("loop", "true")
		}
		toast.append(audio)
	}

	if len(t.buttons) > 0 {
		actions := newElement("actions")
		for _, b := range t.buttons {
			actions.append(newElement("action", [2]string{"content", b.content}, [2]string{"arguments", b.action}))
		}
		toast.append(actions)
	}
	return toast
}
