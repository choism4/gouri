// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauripluginnotification

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// fakeApp is an application with the plugin and with windows that exist only in memory.
type fakeApp struct {
	*tauri.App
	t      *testing.T
	fake   *runtimetest.Fake
	plugin *tauri.Plugin
}

func newFakeApp(t *testing.T, change func(*tauriutils.Config), labels ...string) *fakeApp {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	a := &fakeApp{t: t, fake: &runtimetest.Fake{}, plugin: Init()}
	b, err := tauri.AdapterBuilderForTest(a.fake).Plugin(a.plugin)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &tauri.Context{}
	for _, label := range labels {
		c := tauriutils.DefaultWindowConfig()
		c.Label = label
		ctx.Config.App.Windows = append(ctx.Config.App.Windows, c)
	}
	if change != nil {
		change(&ctx.Config)
	}
	if a.App, err = b.Build(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	a.turn() // makes the windows
	return a
}

func (a *fakeApp) turn() {
	a.t.Helper()
	if err := a.RunIteration(func(*tauri.AppHandle, tauri.RunEvent) {}); err != nil {
		a.t.Fatal(err)
	}
}

func (a *fakeApp) invoke(label, cmd string, args map[string]any) *captureResolver {
	a.t.Helper()
	i, r := invokeFrom(a.GetWebview(label), cmd, args)
	if !a.plugin.ExtendAPI(i) {
		a.t.Fatalf("%s is not a command", cmd)
	}
	<-r.done
	if r.err != nil {
		a.t.Fatalf("%s: %+v", cmd, r.err)
	}
	return r
}

// listen registers a listener the way the JavaScript API does.
func (a *fakeApp) listen(label string, channel int) {
	a.t.Helper()
	a.invoke(label, "register_listener", map[string]any{"event": actionPerformedEvent, "handler": fmt.Sprintf("__CHANNEL__:%d", channel)})
}

// evals takes the scripts that ran since the last call, as "webview script".
func (a *fakeApp) evals() []string {
	var out []string
	for _, line := range a.fake.TakeLog() {
		if view, script, ok := strings.Cut(line, ": eval "); ok {
			out = append(out, strings.TrimPrefix(view, "webview ")+" "+script)
		}
	}
	return out
}

func (a *fakeApp) wantEvals(what string, want ...string) {
	a.t.Helper()
	got := a.evals()
	slices.Sort(got)
	if len(got) != len(want) {
		a.t.Fatalf("%s: %d scripts, want %d\n%s", what, len(got), len(want), strings.Join(got, "\n"))
	}
	for i, w := range want {
		for _, part := range strings.Split(w, "|") {
			if !strings.Contains(got[i], part) {
				a.t.Errorf("%s: script %q lacks %q", what, got[i], part)
			}
		}
	}
}

func TestActionsReachTheListeningWebviews(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	a := newFakeApp(t, nil, "main", "other", "silent")
	n := Get(a.App)
	a.listen("main", 11)
	a.listen("other", 12)
	a.invoke("silent", "register_listener", map[string]any{"event": "notification", "handler": "__CHANNEL__:13"})
	a.evals()

	data := n.Builder().ID(7).Title("Standup").Extra("n", uint64(12345678901234567890)).prepare().data
	n.shared.dispatch(performedPayload("tap", data))
	// Numbers stay integers and None is null, as in the Value of upstream.
	const payload = `"actionId":"tap","inputValue":null,"notification":{|"channelId":null|"extra":{"n":12345678901234567890}|"id":7,|"title":"Standup"`
	a.wantEvals("an action", "main |(11,|index: 0|"+payload, "other |(12,|index: 0|"+payload)

	a.invoke("main", "remove_listener", map[string]any{"event": actionPerformedEvent, "channelId": 12})
	a.wantEvals("the listener that was removed", "other |(12,|{ end: true, index: 1 }")
	a.invoke("main", "remove_listener", map[string]any{"event": "notification", "channelId": 11})
	a.wantEvals("a listener of another event")
	n.shared.dispatch(performedPayload("snooze", data))
	a.wantEvals("an action after that", `main |(11,|index: 1|"actionId":"snooze"`)
}

// A page that starts to load has lost the callbacks of the page before it.
func TestReloadRemovesListeners(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	a := newFakeApp(t, nil, "main", "other")
	n := Get(a.App)
	a.listen("other", 1)
	a.evals()
	for i := range 50 {
		a.listen("main", 100+i)
		a.plugin.OnPageLoad(a.GetWebview("main"), tauri.PageLoadPayload{Event: rt.PageLoadEventFinished})
		a.wantEvals("the end of loading")
		a.plugin.OnPageLoad(a.GetWebview("main"), tauri.PageLoadPayload{Event: rt.PageLoadEventStarted})
		a.wantEvals("a reload", fmt.Sprintf("main |(%d,|{ end: true, index: 0 }", 100+i))
	}
	if len(n.shared.listeners) != 1 || n.shared.listeners[0].webview != "other" {
		t.Fatalf("listeners after 50 reloads: %+v", n.shared.listeners)
	}
}

func TestDestroyedWindowRemovesListeners(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	a := newFakeApp(t, nil, "main", "other")
	n := Get(a.App)
	a.listen("main", 1)
	a.listen("other", 2)
	a.evals()
	for i, label := range []string{"other", "main"} {
		if err := a.GetWindow(label).Dispatcher().Destroy(); err != nil {
			t.Fatal(err)
		}
		for range 5 {
			a.turn()
		}
		if len(n.shared.listeners) != 1-i || i == 0 && n.shared.listeners[0].window != "main" {
			t.Errorf("listeners after the window %s was destroyed: %+v", label, n.shared.listeners)
		}
	}
}

func TestPrepareTakesTheConfiguration(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	product := "Example"
	a := newFakeApp(t, func(c *tauriutils.Config) { c.Identifier, c.ProductName = "com.example.app", &product }, "main")
	n := Get(a.App)
	title := func(b *NotificationBuilder) string {
		if imp := b.prepare(); imp.title != nil {
			return *imp.title
		}
		return "(none)"
	}
	if got := title(n.Builder()); got != "Example" {
		t.Errorf("without a title = %q", got)
	}
	// Some("") is a title, and so is an empty product name.
	if got := title(n.Builder().Title("")); got != "" {
		t.Errorf("with an empty title = %q", got)
	}
	product = ""
	if got := title(n.Builder()); got != "" {
		t.Errorf("with an empty product name = %q", got)
	}
	if imp := n.Builder().prepare(); imp.identifier != "com.example.app" || imp.isDev {
		t.Errorf("identifier = %q, dev = %v", imp.identifier, imp.isDev)
	}

	// The actions are only asked for when somebody listens: nothing would receive them.
	a.invoke("main", "register_action_types", map[string]any{"types": []any{
		map[string]any{"id": "t", "actions": []any{map[string]any{"id": "y", "title": "Yes"}, map[string]any{"id": "", "title": ""}}},
	}})
	if imp := n.Builder().ActionTypeID("t").prepare(); imp.report || imp.actions != nil {
		t.Errorf("nobody listens: report = %v, actions = %v", imp.report, imp.actions)
	}
	a.listen("main", 1)
	if imp := n.Builder().ActionTypeID("t").prepare(); !imp.report || !slices.Equal(imp.actions, [][2]string{{"y", "Yes"}, {"", ""}}) {
		t.Errorf("report = %v, actions = %v", imp.report, imp.actions)
	}
	if imp := n.Builder().ActionTypeID("unknown").prepare(); imp.actions != nil {
		t.Errorf("actions of an unknown type = %v", imp.actions)
	}
}

// The configuration of the plugin has the type ().
func TestConfigurationIsUnit(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	for config, want := range map[string]string{
		"":               "",
		"null":           "",
		"{}":             "invalid type: map, expected unit",
		`{"sound":true}`: "invalid type: map, expected unit",
		"true":           "invalid type: boolean `true`, expected unit",
	} {
		a := newFakeApp(t, nil)
		err := Init().Initialize(a.AppHandle(), []byte(config))
		if got := fmt.Sprint(err); err == nil && want != "" || err != nil && got != want {
			t.Errorf("%q: %v, want %q", config, err, want)
		}
	}
}

func TestInvalidOptionsAreRejected(t *testing.T) {
	n := initDesktop(nil)
	for _, c := range []struct {
		cmd  string
		args map[string]any
		want string
	}{
		{"notify", nil, "invalid args `options` for command `notify`: command notify missing required key options"},
		{"notify", map[string]any{"options": map[string]any{"silent": nil}}, "invalid args `options` for command `notify`: invalid type: null, expected a boolean"},
		{"remove_active", map[string]any{"notifications": []any{map[string]any{}}}, "invalid args `notifications` for command `remove_active`: missing field `id`"},
		{"remove_active", map[string]any{"notifications": []any{5}}, "invalid args `notifications` for command `remove_active`: invalid type: integer `5`, expected struct ActiveId"},
		{"register_listener", map[string]any{"event": "e", "handler": "x"}, "invalid channel value `x`, expected a string in the `__CHANNEL__:ID` format"},
		{"remove_listener", map[string]any{"event": "e", "channelId": -1}, "invalid args `channelId` for command `remove_listener`: invalid value: integer `-1`, expected u32"},
	} {
		i, r := testInvoke(c.cmd, c.args)
		n.extendAPI()(i)
		<-r.done
		if r.err == nil || r.err.Error() != c.want {
			t.Errorf("%s %v: %+v, want %s", c.cmd, c.args, r.err, c.want)
		}
	}
}

func TestIsInstalled(t *testing.T) {
	for dir, want := range map[string]bool{
		`C:\app\target\debug`:   false,
		`C:\app\target\release`: false,
		`C:\app\Target\debug`:   true,
		`C:\target\debug\deps`:  true,
		`C:\mytarget\debug`:     true,
		`C:\Program Files\App`:  true,
	} {
		if got := isInstalled(dir); got != want {
			t.Errorf("isInstalled(%s) = %v", dir, got)
		}
	}
}

func TestBuilderSetsEveryField(t *testing.T) {
	u, err := url.Parse("file:///a.png")
	if err != nil {
		t.Fatal(err)
	}
	b := initDesktop(nil).Builder().ID(1).ChannelID("c").Title("t").Body("b").LargeBody("l").Summary("s").ActionTypeID("a").
		Group("g").GroupSummary().Sound("o").InboxLine("1").InboxLine("2").Icon("i").LargeIcon("j").IconColor("#fff").
		Attachment(Attachment{ID: "x", URL: AttachmentURL{u}}).Extra("k", []int{1}).Ongoing().AutoCancel().Silent().When(5).
		UsesChronometer().ChronometerCountDown().
		Schedule(Schedule{Every: &ScheduleByEvery{Interval: ScheduleEveryDay, Count: 2}})
	got, err := serdejson.Marshal(b.prepare().data)
	const want = `{"actionTypeId":"a","attachments":[{"id":"x","url":"file:///a.png"}],"autoCancel":true,"body":"b","channelId":"c",` +
		`"chronometerCountDown":true,"extra":{"k":[1]},"group":"g","groupSummary":true,"icon":"i","iconColor":"#fff","id":1,` +
		`"inboxLines":["1","2"],"largeBody":"l","largeIcon":"j","ongoing":true,` +
		`"schedule":{"every":{"allowWhileIdle":false,"count":2,"interval":"day"}},"silent":true,"sound":"o","summary":"s",` +
		`"title":"t","usesChronometer":true,"when":5}`
	if err != nil || got != want {
		t.Errorf("%v\n got %s\nwant %s", err, got, want)
	}
}
