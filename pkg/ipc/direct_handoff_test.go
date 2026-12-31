package ipc

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestDirectInflightTracker_NormalFastPath(t *testing.T) {
	tr := NewDirectInflightTracker(200 * time.Millisecond)
	if tr.HasActive() || tr.Len() != 0 {
		t.Fatalf("new tracker should be empty")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	call := tr.Begin("main", "req_1", "ping", "gouri://localhost", cancel)
	if call == nil {
		t.Fatalf("expected non-nil call")
	}
	if !tr.HasActive() || tr.Len() != 1 {
		t.Fatalf("expected 1 active call, got active=%v len=%d", tr.HasActive(), tr.Len())
	}

	deliver := tr.Complete(call, ResponseEntry{Data: []byte(`{"ok":1}`), OK: true})
	if !deliver {
		t.Fatalf("expected deliverDirect=true on normal fast path")
	}
	if ctx.Err() != nil {
		t.Fatalf("context should not be cancelled on normal Complete")
	}
}

func TestDirectInflightTracker_AbortThenClaimThenComplete(t *testing.T) {
	tr := NewDirectInflightTracker(300 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	call := tr.Begin("main", "gouri_3", "waitEvent", "gouri://localhost", cancel)
	tr.Abort(call)

	// Abort must NOT cancel ctx immediately while within grace window.
	if ctx.Err() != nil {
		t.Fatalf("ctx unexpectedly cancelled immediately on Abort: %v", ctx.Err())
	}

	// Wrong command must NOT be able to claim the in-flight execution.
	if _, ok := tr.Claim("main", "gouri_3", "otherCmd", "gouri://localhost"); ok {
		t.Fatalf("Claim succeeded with mismatched command name")
	}
	// Wrong window must NOT be able to claim.
	if _, ok := tr.Claim("secondary", "gouri_3", "waitEvent", "gouri://localhost"); ok {
		t.Fatalf("Claim succeeded with mismatched window label")
	}

	claimed, ok := tr.Claim("main", "gouri_3", "waitEvent", "gouri://localhost")
	if !ok || claimed != call {
		t.Fatalf("expected Claim to succeed for matching window+id+cmd")
	}
	if tr.HasActive() || tr.Len() != 0 {
		t.Fatalf("expected map cleared immediately on Claim, got len=%d", tr.Len())
	}

	// Complete asynchronously after Claim (even past the original grace window).
	want := ResponseEntry{
		Data:        []byte(`{"kind":"finished","success":true}`),
		ContentType: "application/json; charset=utf-8",
		OK:          true,
	}
	go func() {
		time.Sleep(25 * time.Millisecond)
		deliver := tr.Complete(call, want)
		if deliver {
			t.Errorf("expected deliverDirect=false after Abort+Claim")
		}
	}()

	got, waitOK := claimed.Wait(context.Background())
	if !waitOK {
		t.Fatalf("claimed.Wait returned false")
	}
	if !got.OK || string(got.Data) != string(want.Data) {
		t.Fatalf("unexpected handed-off entry: got=%+v want=%+v", got, want)
	}
	if ctx.Err() != nil {
		t.Fatalf("claimed call ctx must not be cancelled by expired grace timer: %v", ctx.Err())
	}
}

func TestDirectInflightTracker_AbortThenCompleteThenClaim(t *testing.T) {
	tr := NewDirectInflightTracker(300 * time.Millisecond)
	_, cancel := context.WithCancel(context.Background())
	defer cancel()

	call := tr.Begin("main", "gouri_4", "fastCmd", "gouri://localhost", cancel)
	tr.Abort(call)

	want := ResponseEntry{Data: []byte(`"done"`), OK: true}
	if deliver := tr.Complete(call, want); deliver {
		t.Fatalf("expected deliverDirect=false after Abort")
	}
	// Completed-while-aborted call remains claimable until grace expires.
	if !tr.HasActive() || tr.Len() != 1 {
		t.Fatalf("expected aborted completed call to remain claimable during grace")
	}

	claimed, ok := tr.Claim("main", "gouri_4", "fastCmd", "gouri://localhost")
	if !ok {
		t.Fatalf("expected Claim to retrieve completed entry during grace")
	}
	got, waitOK := claimed.Wait(context.Background())
	if !waitOK || string(got.Data) != `"done"` {
		t.Fatalf("unexpected entry from completed-before-claim handoff: ok=%v got=%+v", waitOK, got)
	}
	if tr.HasActive() || tr.Len() != 0 {
		t.Fatalf("expected tracker empty after Claim, got len=%d", tr.Len())
	}
}

// Whether the page received the answer is unknown, so the call stays for a while.
func TestDirectInflightTracker_FinishedCallsStayClaimable(t *testing.T) {
	const own = "gouri://localhost"
	gone := func(tr *DirectInflightTracker) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); tr.HasActive() || tr.Len() != 0 || tr.kept != 0; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("still kept: %d calls, %d bytes", tr.Len(), tr.kept)
			}
		}
	}
	tr := NewDirectInflightTracker(time.Minute)
	big := make([]byte, 1<<20)
	for _, aborted := range []bool{false, true} {
		call := tr.Begin("main", "1", "save", own, func() {})
		if !tr.Complete(call, ResponseEntry{Data: big, OK: true}) {
			t.Fatal("the answer was not sent")
		}
		if aborted {
			tr.Abort(call)
		}
		if _, ok := tr.Claim("main", "1", "save", "https://example.com"); ok {
			t.Fatal("a page of another site got the answer")
		}
		claimed, ok := tr.Claim("main", "1", "save", own)
		if !ok {
			t.Fatal("the fallback runs the command a second time")
		}
		if entry, _ := claimed.Wait(context.Background()); !entry.OK || &entry.Data[0] != &big[0] {
			t.Fatal("the answer is another one or a copy")
		}
		gone(tr)
	}

	// The answers of finished calls hold a limited amount of memory.
	for _, id := range []string{"1", "2"} {
		tr.Complete(tr.Begin("main", id, "save", own, func() {}), ResponseEntry{Data: make([]byte, maxKeptAnswers/2+1), OK: true})
	}
	first, _ := tr.Claim("main", "1", "save", own)
	second, ok := tr.Claim("main", "2", "save", own)
	if !ok {
		t.Fatal("a call with a large answer is not known any more")
	}
	if entry, _ := first.Wait(context.Background()); !entry.OK {
		t.Error("the first answer is gone")
	}
	if entry, _ := second.Wait(context.Background()); entry.OK || !strings.Contains(string(entry.Data), "the command ran") {
		t.Errorf("second answer: %.80s", entry.Data)
	}
	gone(tr)

	// A page with the same number of a call takes the place of the first.
	tr.Complete(tr.Begin("main", "1", "save", own, func() {}), ResponseEntry{Data: big, OK: true})
	tr.Begin("main", "1", "save", own, func() {})
	if tr.kept != 0 || tr.Len() != 1 {
		t.Errorf("after a second call with the number: %d calls, %d bytes", tr.Len(), tr.kept)
	}
	tr.CancelWindow("main")

	// Nobody asks: the call goes away by itself.
	tr = NewDirectInflightTracker(20 * time.Millisecond)
	tr.Complete(tr.Begin("main", "1", "save", own, func() {}), ResponseEntry{Data: big, OK: true})
	gone(tr)
	if _, ok := tr.Claim("main", "1", "save", own); ok {
		t.Error("claimed after the time")
	}
}

func TestDirectInflightTracker_AbortGraceExpiresAndCancels(t *testing.T) {
	tr := NewDirectInflightTracker(40 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	call := tr.Begin("main", "gouri_5", "slowNavAway", "gouri://localhost", cancel)
	tr.Abort(call)

	select {
	case <-ctx.Done():
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for grace timer to cancel unclaimed aborted call")
	}

	if tr.HasActive() || tr.Len() != 0 {
		t.Fatalf("expected tracker empty after grace expiry, got active=%v len=%d", tr.HasActive(), tr.Len())
	}
	if _, ok := tr.Claim("main", "gouri_5", "slowNavAway", "gouri://localhost"); ok {
		t.Fatalf("expired call should not be claimable")
	}
}

// After the grace period the answer is gone, but not the fact that the command was started.
func TestDirectInflightTracker_LateRepeats(t *testing.T) {
	const own = "gouri://localhost"
	tr := NewDirectInflightTracker(5 * time.Millisecond)
	wait := func() {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); tr.HasActive(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("still active")
			}
		}
	}
	answer := ResponseEntry{Data: []byte("1"), OK: true}
	if tr.Started("main", "1", "save", own) {
		t.Fatal("nothing was started")
	}
	tr.Complete(tr.Begin("main", "1", "save", own, func() {}), answer)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := tr.Begin("main", "2", "save", own, cancel)
	tr.Abort(stopped)
	wait()
	<-ctx.Done()
	tr.Complete(stopped, answer) // the cancelled command returns at last
	for _, id := range []string{"1", "2"} {
		if _, ok := tr.Claim("main", id, "save", own); ok || !tr.Started("main", id, "save", own) || !tr.Started("main", id, "save", own) {
			t.Fatalf("a late repeat of call %s runs the command again", id)
		}
	}
	for _, other := range [][4]string{{"other", "1", "save", own}, {"main", "3", "save", own}, {"main", "1", "load", own}, {"main", "1", "save", "https://example.com"}} {
		if tr.Started(other[0], other[1], other[2], other[3]) {
			t.Errorf("%q is another call", other)
		}
	}

	// A call with the same number takes the place of the first, and is remembered in turn.
	next := tr.Begin("main", "1", "save", own, func() {})
	if tr.Started("main", "1", "save", own) {
		t.Error("the call before counts for this one")
	}
	tr.Complete(next, answer)
	wait()
	if !tr.Started("main", "1", "save", own) {
		t.Error("the second call with the number is forgotten")
	}

	// One window cannot push out the names of another one.
	tr.Complete(tr.Begin("other", "1", "save", own, func() {}), answer)
	for i := range maxStartedNames + 5 {
		tr.Complete(tr.Begin("main", fmt.Sprint("n", i), "save", own, func() {}), answer)
	}
	wait()
	names := tr.names["main"]
	if len(names.order) != maxStartedNames || len(names.calls) > maxStartedNames || tr.Started("main", "2", "save", own) || !tr.Started("other", "1", "save", own) {
		t.Error("wrong names were pushed out:", len(names.order), len(names.calls))
	}

	// The end of a window or its document takes the names away, also of a call whose time is just over.
	last := tr.Begin("main", "last", "save", own, func() {})
	tr.CancelWindow("main")
	tr.expire(last)
	if tr.names["main"] != nil || tr.Started("main", "last", "save", own) || tr.started.Load() != 1 {
		t.Error("a name outlives its window")
	}
	tr.CancelWindow("main")
	tr.CancelWindow("other")
	if len(tr.names) != 0 || tr.started.Load() != 0 {
		t.Error("names are left")
	}
}

// One repeat takes the answer, or waits for it. Another one of the same call must not run the command.
func TestDirectInflightTracker_ClaimedCallIsRemembered(t *testing.T) {
	const own = "gouri://localhost"
	for _, running := range []bool{false, true} {
		tr := NewDirectInflightTracker(time.Minute)
		call := tr.Begin("main", "1", "save", own, func() {})
		if !running {
			tr.Complete(call, ResponseEntry{Data: []byte("1"), OK: true})
		}
		if _, ok := tr.Claim("main", "1", "save", own); !ok {
			t.Fatal("the first repeat did not find the call")
		}
		if _, ok := tr.Claim("main", "1", "save", own); ok || !tr.Started("main", "1", "save", own) {
			t.Errorf("running %v: a second repeat runs the command again", running)
		}
		if running {
			tr.Complete(call, ResponseEntry{Data: []byte("1"), OK: true})
			if !tr.Started("main", "1", "save", own) {
				t.Error("the call is forgotten when its command ends")
			}
		}
		tr.CancelWindow("main")
		if tr.Started("main", "1", "save", own) {
			t.Error("the name outlives its window")
		}
	}
}

// A fallback that comes before its direct call runs the command, and the direct call does not.
func TestDirectInflightTracker_Repeat(t *testing.T) {
	const own = "gouri://localhost"
	tr := NewDirectInflightTracker(time.Minute)
	for range 2 {
		if call, started := tr.Repeat("main", "1", "save", own); call != nil || started {
			t.Fatal("a fallback without a direct call must run")
		}
	}
	if tr.Started("main", "1", "save", own) {
		t.Fatal("Started is about direct calls")
	}
	if call := tr.Begin("main", "1", "save", own, nil); !call.Overtaken() || tr.HasActive() {
		t.Fatal("the direct call was not overtaken, or is tracked")
	}
	// The same number for something else is another call.
	other := tr.Begin("main", "1", "load", own, nil)
	if other.Overtaken() || !tr.HasActive() {
		t.Fatal("another call was overtaken")
	}
	if call, started := tr.Repeat("main", "1", "save", own); call != nil || started {
		t.Fatal("a fallback got another call")
	}
	if call, started := tr.Repeat("main", "1", "load", own); call != other || !started {
		t.Fatal("the repeat did not get its call")
	}
	if call, started := tr.Repeat("main", "1", "load", own); call != nil || !started {
		t.Fatal("a second repeat was not rejected")
	}
	if (*DirectInflightCall)(nil).Overtaken() {
		t.Fatal("no call was overtaken")
	}

	for i := range 2*maxStartedNames + 5 {
		tr.Repeat("main", fmt.Sprint("m", i), "save", own)
	}
	if names := tr.names["main"]; len(names.order) != maxStartedNames || len(names.calls) > maxStartedNames {
		t.Fatal(len(names.order), len(names.calls))
	}
	tr.CancelWindow("main")
	if len(tr.names) != 0 || tr.started.Load() != 0 {
		t.Fatal("names are kept after the end of the window")
	}
	if tr.Begin("main", fmt.Sprint("m", 2*maxStartedNames), "save", own, nil).Overtaken() {
		t.Fatal("a call of the next document was overtaken")
	}
}

func TestDirectInflightTracker_CancelWindow(t *testing.T) {
	tr := NewDirectInflightTracker(5 * time.Second)
	ctxMain, cancelMain := context.WithCancel(context.Background())
	defer cancelMain()
	ctxOther, cancelOther := context.WithCancel(context.Background())
	defer cancelOther()

	_ = tr.Begin("main", "req_m", "cmd1", "gouri://localhost", cancelMain)
	callOther := tr.Begin("other", "req_o", "cmd2", "gouri://localhost", cancelOther)

	tr.CancelWindow("main")

	if ctxMain.Err() == nil {
		t.Fatalf("expected main window call to be cancelled immediately")
	}
	if ctxOther.Err() != nil {
		t.Fatalf("other window call must not be cancelled")
	}
	if tr.Len() != 1 {
		t.Fatalf("expected 1 remaining call for other window, got %d", tr.Len())
	}
	if !tr.Complete(callOther, ResponseEntry{Data: []byte("null"), OK: true}) {
		t.Fatalf("other window call should still deliver directly")
	}
	tr.CancelWindow("other")
	if tr.HasActive() || tr.Len() != 0 {
		t.Fatalf("a finished call outlives its window")
	}
}

func TestExtractDirectIPCMeta(t *testing.T) {
	cmd, id := ExtractDirectIPCMeta("gouri://localhost/__ipc__/plugin%3Aevent%7Cemit?id=gouri_9&w=main&a=%7B%7D", nil)
	if cmd != "plugin:event|emit" || id != "gouri_9" {
		t.Fatalf("got cmd=%q id=%q", cmd, id)
	}

	cmd, id = ExtractDirectIPCMeta("gouri://__ipc__/ping", map[string]string{"x-gouri-req-id": "hdr_42"})
	if cmd != "ping" || id != "hdr_42" {
		t.Fatalf("got cmd=%q id=%q from header", cmd, id)
	}
}

func TestFormatResolveEntryJSWithStore(t *testing.T) {
	store := NewResponseStore(ResponseStoreConfig{Threshold: 32})

	// 1. Error entry
	errJS := FormatResolveEntryJSWithStore("id_err", ResponseEntry{Data: []byte("ERR_PERMISSION_DENIED: no"), OK: false}, store)
	if !strings.Contains(errJS, `"ok":false`) || !strings.Contains(errJS, "ERR_PERMISSION_DENIED") {
		t.Fatalf("unexpected error JS: %s", errJS)
	}

	// 2. Small JSON entry (inline)
	smallJS := FormatResolveEntryJSWithStore("id_small", ResponseEntry{Data: []byte(`{"v":1}`), OK: true}, store)
	if !strings.HasPrefix(smallJS, resolveJSPrefix) || !strings.Contains(smallJS, `"data":{"v":1}`) {
		t.Fatalf("unexpected small JSON JS: %s", smallJS)
	}

	// 3. Large JSON entry (offloaded to store)
	largePayload := []byte(`{"blob":"` + strings.Repeat("a", 64) + `"}`)
	largeJS := FormatResolveEntryJSWithStore("id_large", ResponseEntry{Data: largePayload, OK: true}, store)
	if !strings.HasPrefix(largeJS, fetchTriggerPrefix) {
		t.Fatalf("expected large JSON to offload to fetch trigger, got: %s", largeJS)
	}
	if store.Len() != 1 {
		t.Fatalf("expected 1 stored entry, got %d", store.Len())
	}

	// 4. Small binary entry (inline base64)
	binSmallJS := FormatResolveEntryJSWithStore("id_bin_s", ResponseEntry{Data: []byte{1, 2, 3}, OK: true, IsBinary: true}, store)
	if !strings.Contains(binSmallJS, BinaryResponseKey) {
		t.Fatalf("expected inline binary response key, got: %s", binSmallJS)
	}

	// 5. Large binary entry (offloaded raw bytes)
	binLarge := bytes.Repeat([]byte{0xab}, 64)
	binLargeJS := FormatResolveEntryJSWithStore("id_bin_l", ResponseEntry{Data: binLarge, OK: true, IsBinary: true}, store)
	if !strings.HasPrefix(binLargeJS, fetchTriggerPrefix) {
		t.Fatalf("expected large binary to offload to fetch trigger, got: %s", binLargeJS)
	}

	// 6. Envelope entry (small inline vs large offloaded)
	envJS := FormatResolveEntryJSWithStore("e", ResponseEntry{Data: []byte(`{"id":"e","ok":true,"data":1}`), OK: true, IsEnvelope: true}, store)
	if envJS != resolveJSPrefix+`{"id":"e","ok":true,"data":1}`+resolveJSSuffix {
		t.Fatalf("unexpected small envelope JS: %s", envJS)
	}
	envLargeJS := FormatResolveEntryJSWithStore("id_env", ResponseEntry{Data: []byte(`{"id":"id_env","ok":true,"data":"` + strings.Repeat("x", 48) + `"}`), OK: true, IsEnvelope: true}, store)
	if !strings.HasPrefix(envLargeJS, fetchTriggerPrefix) {
		t.Fatalf("expected large envelope to offload to fetch trigger, got: %s", envLargeJS)
	}
}
