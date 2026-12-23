//go:build darwin && !ios

package objc

import (
	"bytes"
	"runtime"
	"sync"
	"testing"

	pureobjc "github.com/ebitengine/purego/objc"
)

func TestLoadFrameworksIdempotent(t *testing.T) {
	if err := LoadFrameworks(); err != nil {
		t.Fatalf("LoadFrameworks() error: %v", err)
	}
	if err := LoadFrameworks(); err != nil {
		t.Fatalf("second LoadFrameworks() error: %v", err)
	}
	if Class("NSString") == 0 {
		t.Fatal("Class(NSString) returned 0")
	}
	if Class("NSWindow") == 0 {
		t.Fatal("Class(NSWindow) returned 0")
	}
	if Class("WKWebView") == 0 {
		t.Fatal("Class(WKWebView) returned 0")
	}
}

func TestNSStringRoundtrip(t *testing.T) {
	AutoreleasePool(func() {
		cases := []string{
			"",
			"hello gouri",
			"안녕하세요 Gouri 🚀 café",
			"line1\nline2\ttab",
		}
		for _, want := range cases {
			ns := NSString(want)
			if ns == 0 {
				t.Fatalf("NSString(%q) returned 0", want)
			}
			got := GoString(ns)
			if got != want {
				t.Errorf("GoString(NSString(%q)) = %q, want %q", want, got, want)
			}
		}
		if got := GoString(0); got != "" {
			t.Errorf("GoString(0) = %q, want empty", got)
		}
	})
}

func TestNSDataRoundtrip(t *testing.T) {
	AutoreleasePool(func() {
		cases := [][]byte{
			{},
			{0, 1, 2, 255, 0, 42},
			[]byte("binary payload with utf-8: 한국어"),
		}
		for _, want := range cases {
			d := NSData(want)
			if d == 0 {
				t.Fatalf("NSData(%v) returned 0", want)
			}
			got := GoBytes(d)
			if !bytes.Equal(got, want) {
				t.Errorf("GoBytes(NSData(%v)) = %v, want %v", want, got, want)
			}
		}
		if got := GoBytes(0); got != nil {
			t.Errorf("GoBytes(0) = %v, want nil", got)
		}
	})
}

func TestNSURLAndResponses(t *testing.T) {
	AutoreleasePool(func() {
		if u := NSURL(""); u != 0 {
			t.Errorf("NSURL(\"\") = %v, want 0", u)
		}
		u := NSURL("gouri://localhost/index.html?x=1")
		if u == 0 {
			t.Fatal("NSURL returned 0")
		}
		gotURL := GoString(u.Send(Sel("absoluteString")))
		if gotURL != "gouri://localhost/index.html?x=1" {
			t.Errorf("absoluteString = %q", gotURL)
		}

		httpResp := NSHTTPURLResponse(u, 200, map[string]string{
			"Content-Type":  "text/html; charset=utf-8",
			"Cache-Control": "no-cache",
		})
		if httpResp == 0 {
			t.Fatal("NSHTTPURLResponse returned 0")
		}
		status := SendUintptr(httpResp, Sel("statusCode"))
		if status != 200 {
			t.Errorf("statusCode = %d, want 200", status)
		}

		urlResp := NSURLResponse(u, "application/javascript", 123, "utf-8")
		if urlResp == 0 {
			t.Fatal("NSURLResponse returned 0")
		}
		mime := GoString(urlResp.Send(Sel("MIMEType")))
		if mime != "application/javascript" {
			t.Errorf("MIMEType = %q, want application/javascript", mime)
		}
	})
}

func TestRetainReleaseAndContainers(t *testing.T) {
	var retained pureobjc.ID
	AutoreleasePool(func() {
		s := NSString("retained-value")
		retained = Retain(s)
		if retained != s {
			t.Fatalf("Retain returned %v, want %v", retained, s)
		}
	})
	// Still valid after pool popped because retained.
	if got := GoString(retained); got != "retained-value" {
		t.Errorf("GoString after pool pop = %q, want retained-value", got)
	}
	Release(retained)
	Release(0)
	if Retain(0) != 0 {
		t.Error("Retain(0) != 0")
	}

	AutoreleasePool(func() {
		arr := NSArray(NSString("one"), NSString("two"), NSURL("gouri://app/main.js"))
		got := GoStringArray(arr)
		want := []string{"one", "two", "gouri://app/main.js"}
		if len(got) != len(want) {
			t.Fatalf("GoStringArray len = %d, want %d (%v)", len(got), len(want), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("GoStringArray[%d] = %q, want %q", i, got[i], want[i])
			}
		}

		errObj := NSError("io.github.choism4.gouri", 404, "asset missing")
		if msg := NSErrorString(errObj); msg != "asset missing" {
			t.Errorf("NSErrorString = %q, want %q", msg, "asset missing")
		}
	})
}

func TestDispatchMainSyncInlineOnMainThread(t *testing.T) {
	if err := LoadFrameworks(); err != nil {
		t.Fatal(err)
	}
	// Spawn multiple locked goroutines concurrently so at least one is guaranteed
	// NOT to be scheduled on M0 (the OS main thread).
	const workers = 4
	results := make(chan bool, workers)
	gate := make(chan struct{})
	var ready sync.WaitGroup
	ready.Add(workers)
	for range workers {
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			ready.Done()
			<-gate
			results <- IsMainThread()
		}()
	}
	ready.Wait()
	close(gate)
	nonMainCount := 0
	for range workers {
		if !<-results {
			nonMainCount++
		}
	}
	if nonMainCount == 0 {
		t.Fatal("expected at least one locked goroutine to report IsMainThread() == false")
	}

	if IsMainThread() {
		ran := false
		DispatchMainSync(func() { ran = true })
		if !ran {
			t.Error("DispatchMainSync on main thread did not run inline")
		}
	}
}
