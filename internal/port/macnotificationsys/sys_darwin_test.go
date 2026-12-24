//go:build darwin && !ios

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macnotificationsys

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func init() { runtime.LockOSThread() }

// TestMain turns the main run loop, as an application does. It has no NSApplication and no window.
func TestMain(m *testing.M) {
	if !loadCoreServicesAndRuntime() {
		os.Exit(m.Run())
	}
	code := make(chan int, 1)
	go func() { code <- m.Run() }()
	for {
		select {
		case c := <-code:
			os.Exit(c)
		default:
			// A run loop without a source returns at once.
			spinRunLoop(20 * time.Millisecond)
			time.Sleep(time.Millisecond)
		}
	}
}

func onMain(t *testing.T, fn func()) {
	t.Helper()
	done := make(chan struct{})
	performOnMainRunLoop(func() { defer close(done); fn() })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the main run loop did not run the block")
	}
}

// fakeCenter answers deliveredNotifications with objects that have an identifier.
var (
	fakeCenterOnce sync.Once
	fakeCenterCls  pureobjc.Class
	fakeNoteCls    pureobjc.Class
	fakeDelivered  atomic.Pointer[[]string]
	fakeQueries    atomic.Int32
)

func fakeCenter(t *testing.T) pureobjc.ID {
	t.Helper()
	fakeCenterOnce.Do(func() {
		var err error
		fakeNoteCls, err = pureobjc.RegisterClass("GouriTestDeliveredNotification", objc.Class("NSObject"), nil,
			nil, []pureobjc.MethodDef{{
				Cmd: objc.Sel("identifier"),
				Fn: func(self pureobjc.ID, _ pureobjc.SEL) pureobjc.ID {
					return objc.NSString((*fakeDelivered.Load())[0])
				},
			}})
		if err != nil {
			t.Fatal(err)
		}
		fakeCenterCls, err = pureobjc.RegisterClass("GouriTestNotificationCenter", objc.Class("NSObject"), nil, nil, []pureobjc.MethodDef{{
			Cmd: objc.Sel("deliveredNotifications"),
			Fn: func(pureobjc.ID, pureobjc.SEL) pureobjc.ID {
				fakeQueries.Add(1)
				note := pureobjc.ID(fakeNoteCls).Send(objc.Sel("new")).Send(objc.Sel("autorelease"))
				return objc.NSArray(note)
			},
		}})
		if err != nil {
			t.Fatal(err)
		}
	})
	return pureobjc.ID(fakeCenterCls).Send(objc.Sel("new"))
}

func waitDone(t *testing.T, e *pendingEntry, within time.Duration, what string) NotificationResponse {
	t.Helper()
	select {
	case <-e.doneCh:
	case <-time.After(within):
		t.Fatalf("%s did not end", what)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.result
}

// A notification that the user removed from the list reports nothing, one that is still there keeps
// waiting, and one that was never delivered gives up after the delivery timeout. The timer ends
// with the last of them.
func TestWatchDismissal(t *testing.T) {
	center := fakeCenter(t)
	defer objc.Release(center)
	shown, gone, lost := [16]byte{0x71, 15: 1}, [16]byte{0x71, 15: 2}, [16]byte{0x71, 15: 3}
	fakeDelivered.Store(&[]string{uuidStringFromBytes(shown)})
	entries := map[[16]byte]*pendingEntry{}
	for _, id := range [][16]byte{shown, gone, lost} {
		entries[id] = newPendingEntry(false)
		insertPending(id, entries[id])
		defer removePending(id)
	}
	notificationDelivered(shown)
	notificationDelivered(gone)

	start := time.Now()
	for id := range entries {
		watchDismissal(center, id)
	}
	if r := waitDone(t, entries[gone], 3*time.Second, "the removed notification"); r.Kind != ResponseNone {
		t.Fatalf("removed notification = %+v, want none", r)
	}
	if r := waitDone(t, entries[lost], 5*time.Second, "the notification that was never delivered"); r.Kind != ResponseNone {
		t.Fatalf("lost notification = %+v, want none", r)
	}
	if waited := time.Since(start); waited < deliveryTimeoutSecs*time.Second {
		t.Fatalf("gave up after %v, before the delivery timeout", waited)
	}
	if notificationIsDone(shown) {
		t.Fatal("the notification that is still delivered was dismissed")
	}
	if fakeQueries.Load() == 0 {
		t.Fatal("the notification center was never asked")
	}

	notificationActivated(shown, 2, "", -1)
	if r := waitDone(t, entries[shown], time.Second, "the clicked notification"); r.Kind != ResponseClick {
		t.Fatalf("clicked notification = %+v", r)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var timer pureobjc.ID
		var left int
		onMain(t, func() { timer, left = dismissTimer, len(pendingDismissals) })
		if timer == 0 && left == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timer %v still watches %d notifications", timer, left)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A click that is already queued on the main run loop wins over the missing notification.
func TestQueuedClickWinsOverDismissal(t *testing.T) {
	id := [16]byte{0x72, 15: 1}
	entry := newPendingEntry(false)
	insertPending(id, entry)
	defer removePending(id)
	onMain(t, func() {
		performOnMainRunLoop(func() { notificationActivated(id, 1, "Snooze", -1) })
		resolveAutoDismiss(id, false)
	})
	if r := waitDone(t, entry, time.Second, "the notification"); r.Kind != ResponseActionButton || r.Content != "Snooze" {
		t.Fatalf("response = %+v, want the queued click", r)
	}
}

// An unknown bundle identifier installs the hook all the same, and the main bundle then answers
// com.apple.Terminal. Other bundles keep their own identifier.
func TestSetApplicationNamesTheMainBundle(t *testing.T) {
	name := func(bundle pureobjc.ID) (s string) {
		objc.AutoreleasePool(func() { s = objc.GoString(bundle.Send(objc.Sel("bundleIdentifier"))) })
		return s
	}
	foundation := pureobjc.ID(objc.Class("NSBundle")).Send(objc.Sel("bundleForClass:"), pureobjc.ID(objc.Class("NSString")))
	before := name(foundation)
	if before == "" || before == "com.apple.Terminal" {
		t.Fatalf("Foundation is %q", before)
	}
	fakeBundleIdentifier.Store(0) // an earlier run of this test may have chosen one
	if sysSetApplication("com.example.gouri.no-such-application") {
		t.Fatal("an application that does not exist was accepted")
	}
	if got := name(mainBundle()); got != "com.apple.Terminal" {
		t.Fatalf("main bundle = %q, want the default com.apple.Terminal", got)
	}
	if !sysSetApplication("com.apple.finder") {
		t.Fatal("com.apple.finder was refused")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				if got := name(mainBundle()); got != "com.apple.finder" {
					t.Errorf("main bundle = %q", got)
					return
				}
			}
		}()
	}
	wg.Wait()
	if after := name(foundation); after != before {
		t.Fatalf("Foundation is %q after the hook, was %q", after, before)
	}
}

// The delegate reads the notification that the centre hands it: its identifier, the kind of the click
// and, for a menu of actions, which title was chosen.
var delegateTestRuns int

func TestDelegateReportsTheResponse(t *testing.T) {
	delegateTestRuns++ // a class name can be registered once in a process
	var current [16]byte
	var kind, index uintptr
	var titles []string
	var removed int
	method := func(name string, fn any) pureobjc.MethodDef {
		return pureobjc.MethodDef{Cmd: objc.Sel(name), Fn: fn}
	}
	note, err := pureobjc.RegisterClass(fmt.Sprintf("GouriTestUserNotification%d", delegateTestRuns), objc.Class("NSObject"), nil, nil, []pureobjc.MethodDef{
		method("identifier", func(pureobjc.ID, pureobjc.SEL) pureobjc.ID { return objc.NSString(uuidStringFromBytes(current)) }),
		method("activationType", func(pureobjc.ID, pureobjc.SEL) uintptr { return kind }),
		method("actionButtonTitle", func(pureobjc.ID, pureobjc.SEL) pureobjc.ID { return objc.NSString("Options") }),
		method("otherButtonTitle", func(pureobjc.ID, pureobjc.SEL) pureobjc.ID { return objc.NSString("Close") }),
		method("_alternateActionButtonTitles", func(pureobjc.ID, pureobjc.SEL) pureobjc.ID {
			items := make([]pureobjc.ID, 0, len(titles))
			for _, s := range titles {
				items = append(items, objc.NSString(s))
			}
			return objc.NSArray(items...)
		}),
		method("_alternateActionIndex", func(pureobjc.ID, pureobjc.SEL) pureobjc.ID {
			return pureobjc.ID(objc.Class("NSNumber")).Send(objc.Sel("numberWithUnsignedLongLong:"), index)
		}),
		method("response", func(pureobjc.ID, pureobjc.SEL) pureobjc.ID {
			return pureobjc.ID(objc.Class("NSAttributedString")).Send(objc.Sel("alloc")).
				Send(objc.Sel("initWithString:"), objc.NSString("typed 답")).Send(objc.Sel("autorelease"))
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	center, err := pureobjc.RegisterClass(fmt.Sprintf("GouriTestRemovingCenter%d", delegateTestRuns), objc.Class("NSObject"), nil, nil, []pureobjc.MethodDef{
		method("removeDeliveredNotification:", func(pureobjc.ID, pureobjc.SEL, pureobjc.ID) { removed++ }),
	})
	if err != nil {
		t.Fatal(err)
	}
	cls, err := registerDelegateClass()
	if err != nil {
		t.Fatal(err)
	}
	delegate := pureobjc.ID(cls).Send(objc.Sel("new"))
	defer objc.Release(delegate)

	const activated, dismissed = "userNotificationCenter:didActivateNotification:", "userNotificationCenter:didDismissAlert:"
	for i, c := range []struct {
		selector    string
		kind, index uintptr
		titles      []string
		want        NotificationResponse
	}{
		{activated, nsUserNotificationActivationTypeContentsClicked, 0, nil, NotificationResponse{Kind: ResponseClick}},
		{activated, nsUserNotificationActivationTypeActionButtonClicked, 0, nil, NotificationResponse{Kind: ResponseActionButton, Content: "Options"}},
		{activated, nsUserNotificationActivationTypeAdditionalActionClick, 1, []string{"Yes", "No"}, NotificationResponse{Kind: ResponseActionButton, Content: "No"}},
		{activated, nsUserNotificationActivationTypeActionButtonClicked, math.MaxInt64, []string{"Yes", "No"}, NotificationResponse{Kind: ResponseActionButton, Content: "Options"}},
		{activated, nsUserNotificationActivationTypeReplied, 0, nil, NotificationResponse{Kind: ResponseReply, Content: "typed 답"}},
		{activated, nsUserNotificationActivationTypeNone, 0, nil, NotificationResponse{Kind: ResponseNone}},
		{dismissed, 0, 0, nil, NotificationResponse{Kind: ResponseCloseButton, Content: "Close"}},
	} {
		current, kind, index, titles = [16]byte{0x73, 15: byte(i + 1)}, c.kind, c.index, c.titles
		entry := newPendingEntry(false)
		insertPending(current, entry)
		removed = 0
		objc.AutoreleasePool(func() {
			n := pureobjc.ID(note).Send(objc.Sel("new")).Send(objc.Sel("autorelease"))
			center := pureobjc.ID(center).Send(objc.Sel("new")).Send(objc.Sel("autorelease"))
			delegate.Send(objc.Sel("userNotificationCenter:didDeliverNotification:"), center, n)
			if !notificationIsDelivered(current) || notificationIsDone(current) {
				t.Errorf("case %d: delivery was not recorded on its own", i)
			}
			delegate.Send(objc.Sel(c.selector), center, n)
		})
		if got := waitDone(t, entry, time.Second, "the notification"); got != c.want {
			t.Errorf("case %d: response = %+v, want %+v", i, got, c.want)
		}
		if removed != 1 {
			t.Errorf("case %d: removed %d times from the centre", i, removed)
		}
		removePending(current)
	}
}

// The real notification centre: a wait ends when the notification goes away, without a click.
func TestNativeWaitEndsWhenRemoved(t *testing.T) {
	guitest.Require(t)
	_ = SetApplication("com.apple.Terminal")
	result := make(chan NotificationResponse, 1)
	go func() {
		r, err := NewNotification().Title("Gouri test").Message("removed by the test").WaitForClick(true).Send()
		if err != nil {
			t.Error(err)
		}
		result <- r
	}()
	center := pureobjc.ID(objc.Class("NSUserNotificationCenter")).Send(objc.Sel("defaultUserNotificationCenter"))
	hasDelegate := false
	deadline := time.After(30 * time.Second)
	for {
		select {
		case r := <-result:
			if r.Kind != ResponseNone {
				t.Fatalf("response = %+v, want none", r)
			}
			if !hasDelegate {
				t.Fatal("the notification centre has no delegate")
			}
			pendingMu.Lock()
			left := len(pendingMap)
			pendingMu.Unlock()
			if left != 0 {
				t.Fatalf("%d notifications are still pending", left)
			}
			return
		case <-time.After(time.Second):
			objc.AutoreleasePool(func() {
				hasDelegate = center.Send(objc.Sel("delegate")) == sharedDelegate && sharedDelegate != 0
				center.Send(objc.Sel("removeAllDeliveredNotifications"))
			})
		case <-deadline:
			t.Fatal("the wait did not end")
		}
	}
}

// Fire and forget returns within the delivery timeout, on and off the main thread.
func TestNativeSendWithoutWaiting(t *testing.T) {
	guitest.Require(t)
	_ = SetApplication("com.apple.Terminal")
	send := func() time.Duration {
		start := time.Now()
		if _, err := NewNotification().Title("Gouri test").Message("fire and forget").Asynchronous(true).Send(); err != nil {
			t.Error(err)
		}
		return time.Since(start)
	}
	limit := (deliveryTimeoutSecs + 3) * time.Second
	if took := send(); took > limit {
		t.Errorf("off the main thread: %v", took)
	}
	var took time.Duration
	onMain(t, func() { took = send() })
	if took > limit {
		t.Errorf("on the main thread: %v", took)
	}
	objc.AutoreleasePool(func() {
		pureobjc.ID(objc.Class("NSUserNotificationCenter")).Send(objc.Sel("defaultUserNotificationCenter")).
			Send(objc.Sel("removeAllDeliveredNotifications"))
	})
}
