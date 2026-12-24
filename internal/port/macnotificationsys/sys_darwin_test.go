//go:build darwin && !ios

// Copyright Felix Döring, Hendrik Sollich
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
	fakeNames      sync.Map // the identifier of each object
)

func fakeCenter(t *testing.T) pureobjc.ID {
	t.Helper()
	fakeCenterOnce.Do(func() {
		var err error
		fakeNoteCls, err = pureobjc.RegisterClass("GouriTestDeliveredNotification", objc.Class("NSObject"), nil,
			nil, []pureobjc.MethodDef{{
				Cmd: objc.Sel("identifier"),
				Fn: func(self pureobjc.ID, _ pureobjc.SEL) pureobjc.ID {
					name, _ := fakeNames.Load(self)
					return objc.NSString(name.(string))
				},
			}})
		if err != nil {
			t.Fatal(err)
		}
		fakeCenterCls, err = pureobjc.RegisterClass("GouriTestNotificationCenter", objc.Class("NSObject"), nil, nil, []pureobjc.MethodDef{{
			Cmd: objc.Sel("deliveredNotifications"),
			Fn: func(pureobjc.ID, pureobjc.SEL) pureobjc.ID {
				var notes []pureobjc.ID
				for _, name := range *fakeDelivered.Load() {
					note := pureobjc.ID(fakeNoteCls).Send(objc.Sel("new")).Send(objc.Sel("autorelease"))
					fakeNames.Store(note, name)
					notes = append(notes, note)
				}
				fakeQueries.Add(1)
				return objc.NSArray(notes...)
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
	fakeDelivered.Store(&[]string{uuidStringFromBytes(shown), uuidStringFromBytes(gone)})
	fakeQueries.Store(0)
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
	// The centre is asked again and again: the notification goes only after the first answer.
	for fakeQueries.Load() == 0 {
		if time.Since(start) > 5*time.Second {
			t.Fatal("the notification center was never asked")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if notificationIsDone(gone) {
		t.Fatal("dismissed while it was still delivered")
	}
	fakeDelivered.Store(&[]string{uuidStringFromBytes(shown)})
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

// The real notification centre: a wait ends when the notification goes away, without a click. One
// that the centre never delivers ends as well, after the delivery timeout, and proves nothing.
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

	var entry *pendingEntry
	for deadline := time.Now().Add(10 * time.Second); entry == nil; time.Sleep(time.Millisecond) {
		pendingMu.Lock()
		for _, e := range pendingMap {
			entry = e
		}
		pendingMu.Unlock()
		if entry == nil && time.Now().After(deadline) {
			t.Fatal("nothing waits for a response")
		}
	}
	select {
	case <-entry.deliveredCh:
	case <-time.After(10 * time.Second):
		t.Fatal("the notification centre did not deliver the notification")
	}
	select {
	case r := <-result:
		t.Fatalf("the wait ended with %+v before the notification was removed", r)
	default:
	}

	center := pureobjc.ID(objc.Class("NSUserNotificationCenter")).Send(objc.Sel("defaultUserNotificationCenter"))
	objc.AutoreleasePool(func() {
		if delegate := center.Send(objc.Sel("delegate")); delegate == 0 || delegate != sharedDelegate {
			t.Errorf("the delegate of the notification centre is %v, want %v", delegate, sharedDelegate)
		}
		center.Send(objc.Sel("removeAllDeliveredNotifications"))
	})
	select {
	case r := <-result:
		if r.Kind != ResponseNone {
			t.Fatalf("response = %+v, want none", r)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the wait did not end")
	}
	pendingMu.Lock()
	defer pendingMu.Unlock()
	if len(pendingMap) != 0 {
		t.Fatalf("%d notifications are still pending", len(pendingMap))
	}
}

// Fire and forget returns with the delivery, on and off the main thread. Taking the whole delivery
// timeout means that the centre did not deliver it.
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
	const limit = deliveryTimeoutSecs * time.Second
	if took := send(); took >= limit {
		t.Errorf("off the main thread: not delivered within %v", took)
	}
	var took time.Duration
	onMain(t, func() { took = send() })
	if took >= limit {
		t.Errorf("on the main thread: not delivered within %v", took)
	}
	objc.AutoreleasePool(func() {
		pureobjc.ID(objc.Class("NSUserNotificationCenter")).Send(objc.Sel("defaultUserNotificationCenter")).
			Send(objc.Sel("removeAllDeliveredNotifications"))
	})
}
