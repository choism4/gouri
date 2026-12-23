package ipc

import (
	"bytes"
	"context"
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

	call := tr.Begin("main", "req_1", "ping", cancel)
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
	if tr.HasActive() || tr.Len() != 0 {
		t.Fatalf("expected empty tracker after normal Complete, got active=%v len=%d", tr.HasActive(), tr.Len())
	}
	if ctx.Err() != nil {
		t.Fatalf("context should not be cancelled on normal Complete")
	}
}

func TestDirectInflightTracker_AbortThenClaimThenComplete(t *testing.T) {
	tr := NewDirectInflightTracker(300 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	call := tr.Begin("main", "gouri_3", "waitEvent", cancel)
	tr.Abort(call)

	// Abort must NOT cancel ctx immediately while within grace window.
	if ctx.Err() != nil {
		t.Fatalf("ctx unexpectedly cancelled immediately on Abort: %v", ctx.Err())
	}

	// Wrong command must NOT be able to claim the in-flight execution.
	if _, ok := tr.Claim("main", "gouri_3", "otherCmd"); ok {
		t.Fatalf("Claim succeeded with mismatched command name")
	}
	// Wrong window must NOT be able to claim.
	if _, ok := tr.Claim("secondary", "gouri_3", "waitEvent"); ok {
		t.Fatalf("Claim succeeded with mismatched window label")
	}

	claimed, ok := tr.Claim("main", "gouri_3", "waitEvent")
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

	call := tr.Begin("main", "gouri_4", "fastCmd", cancel)
	tr.Abort(call)

	want := ResponseEntry{Data: []byte(`"done"`), OK: true}
	if deliver := tr.Complete(call, want); deliver {
		t.Fatalf("expected deliverDirect=false after Abort")
	}
	// Completed-while-aborted call remains claimable until grace expires.
	if !tr.HasActive() || tr.Len() != 1 {
		t.Fatalf("expected aborted completed call to remain claimable during grace")
	}

	claimed, ok := tr.Claim("main", "gouri_4", "fastCmd")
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

// The webview gives the request up while the response is on its way.
func TestDirectInflightTracker_CompleteThenAbortThenClaim(t *testing.T) {
	tr := NewDirectInflightTracker(300 * time.Millisecond)
	call := tr.Begin("main", "gouri_4", "save", func() {})
	if !tr.Complete(call, ResponseEntry{Data: []byte("1"), OK: true}) {
		t.Fatal("the response was not delivered")
	}
	tr.Abort(call)
	if !tr.HasActive() {
		t.Fatal("the messages do not look for the call")
	}
	claimed, ok := tr.Claim("main", "gouri_4", "save")
	if !ok {
		t.Fatal("the fallback runs the command a second time")
	}
	if entry, ok := claimed.Wait(context.Background()); !ok || string(entry.Data) != "1" {
		t.Fatalf("response = %+v, %v", entry, ok)
	}
	if tr.HasActive() || tr.Len() != 0 {
		t.Fatal("the call is still tracked")
	}
	// Nobody asks: the call goes away by itself.
	call = tr.Begin("main", "gouri_5", "save", func() {})
	tr.Complete(call, ResponseEntry{OK: true})
	tr.Abort(call)
	for deadline := time.Now().Add(5 * time.Second); tr.HasActive(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the response is kept")
		}
	}
}

func TestDirectInflightTracker_AbortGraceExpiresAndCancels(t *testing.T) {
	tr := NewDirectInflightTracker(40 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	call := tr.Begin("main", "gouri_5", "slowNavAway", cancel)
	tr.Abort(call)

	select {
	case <-ctx.Done():
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for grace timer to cancel unclaimed aborted call")
	}

	if tr.HasActive() || tr.Len() != 0 {
		t.Fatalf("expected tracker empty after grace expiry, got active=%v len=%d", tr.HasActive(), tr.Len())
	}
	if _, ok := tr.Claim("main", "gouri_5", "slowNavAway"); ok {
		t.Fatalf("expired call should not be claimable")
	}
}

func TestDirectInflightTracker_CancelWindow(t *testing.T) {
	tr := NewDirectInflightTracker(5 * time.Second)
	ctxMain, cancelMain := context.WithCancel(context.Background())
	defer cancelMain()
	ctxOther, cancelOther := context.WithCancel(context.Background())
	defer cancelOther()

	_ = tr.Begin("main", "req_m", "cmd1", cancelMain)
	callOther := tr.Begin("other", "req_o", "cmd2", cancelOther)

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
	if tr.Len() != 0 || tr.HasActive() {
		t.Fatalf("expected empty tracker after completing other window call")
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
