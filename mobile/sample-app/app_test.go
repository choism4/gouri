// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"os"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/taurimacros"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

func TestSampleConfigAndAssets(t *testing.T) {
	cfg := buildSampleConfig()
	if cfg.ProductName == nil || *cfg.ProductName != "Baseline" {
		t.Fatalf("ProductName = %v, want Baseline", cfg.ProductName)
	}
	if cfg.Identifier != "org.example.baseline" {
		t.Fatalf("Identifier = %q, want org.example.baseline", cfg.Identifier)
	}
	if cfg.Version == nil || *cfg.Version != "0.1.0" {
		t.Fatalf("Version = %v, want 0.1.0", cfg.Version)
	}
	if !cfg.App.WithGlobalTauri {
		t.Fatal("WithGlobalTauri must be true")
	}
	entries := (sampleAssets{}).Iter()
	if len(entries) != 1 || entries[0].Key != "/index.html" || len(entries[0].Data) == 0 {
		t.Fatalf("unexpected assets: %d entries", len(entries))
	}
	page := string(entries[0].Data)
	for _, needle := range []string{`send("echo"`, `send("report"`, `internals.invoke`, `plugin:event|listen`, `"pulse"`} {
		if !strings.Contains(page, needle) {
			t.Fatalf("index.html missing %q", needle)
		}
	}
}

func TestSampleAuthorityAllowsEventListen(t *testing.T) {
	auth, err := buildSampleAuthority(acl.TargetAndroid)
	if err != nil {
		t.Fatalf("buildSampleAuthority failed: %v", err)
	}
	if got := auth.ResolveAccessMessage("event", "listen", "main", "main", ipc.LocalOrigin()); got != "allowed" {
		t.Fatalf("ResolveAccessMessage = %q", got)
	}
}

func TestSampleCommands(t *testing.T) {
	var logs []string
	var emitted string
	var emittedPayload any
	var evalScript string
	res, handled, err := handleSampleCommand(
		"echo",
		[]byte(`{"value":"hello"}`),
		func(line string) { logs = append(logs, line) },
		func(event string, payload any) error {
			emitted = event
			emittedPayload = payload
			return nil
		},
		func(script string, cb func(string)) error {
			evalScript = script
			cb("42")
			return nil
		},
	)
	if !handled || err != nil || res != "hello" {
		t.Fatalf("echo = (%v, %v, %v), want (hello, true, nil)", res, handled, err)
	}
	if evalScript != "6 * 7" || emitted != "pulse" || emittedPayload != 42 {
		t.Fatalf("echo side effects = (eval=%q, emit=%q, payload=%v)", evalScript, emitted, emittedPayload)
	}
	if len(logs) != 1 || logs[0] != "eval-42" {
		t.Fatalf("echo logs = %v, want [eval-42]", logs)
	}

	// Non-42 callback result must log FAIL.
	logs = nil
	_, _, err = handleSampleCommand("echo", []byte(`{"value":"hi"}`), func(s string) { logs = append(logs, s) }, func(string, any) error { return nil }, func(_ string, cb func(string)) error { cb("41"); return nil })
	if err != nil || len(logs) != 1 || logs[0] != "FAIL" {
		t.Fatalf("bad eval logs = %v (err=%v), want [FAIL]", logs, err)
	}

	// Invalid JSON must be rejected.
	if _, handled, err := handleSampleCommand("echo", []byte(`{bad`), func(string) {}, func(string, any) error { return nil }, nil); !handled || err == nil {
		t.Fatalf("invalid echo JSON = (handled=%v, err=%v), want (true, error)", handled, err)
	}

	for _, tc := range []struct {
		in   string
		want string
	}{
		{`{"value":"hello/42 tall"}`, "PASS hello/42 tall"},
		{`{"value":"hello/42 wide"}`, "PASS hello/42 wide"},
		{`{"value":"hello/0 tall"}`, "FAIL"},
	} {
		logs = nil
		_, handled, err := handleSampleCommand("report", []byte(tc.in), func(s string) { logs = append(logs, s) }, nil, nil)
		if !handled || err != nil || len(logs) != 1 || logs[0] != tc.want {
			t.Fatalf("report(%s) = (handled=%v, err=%v, logs=%v), want [%s]", tc.in, handled, err, logs, tc.want)
		}
	}

	if _, handled, err := handleSampleCommand("unknown", nil, nil, nil, nil); handled || err != nil {
		t.Fatalf("unknown = (handled=%v, err=%v), want (false, nil)", handled, err)
	}
}

func TestSampleLifecycleAndCloseURL(t *testing.T) {
	if got := windowEventLine(rt.WindowEventSuspended{}); got != "pause" {
		t.Fatalf("Suspended = %q, want pause", got)
	}
	if got := windowEventLine(rt.WindowEventResumed{}); got != "resume" {
		t.Fatalf("Resumed = %q, want resume", got)
	}
	if !shouldCloseURL([]string{"https://example.org/other", "https://example.org/close"}) {
		t.Fatal("expected close URL match")
	}
	if shouldCloseURL([]string{"https://example.org/other"}) {
		t.Fatal("unexpected close URL match")
	}
}

func TestAndroidAndIOSExportCoverage(t *testing.T) {
	cSrc, err := os.ReadFile("android_jni.c")
	if err != nil {
		t.Fatalf("read android_jni.c: %v", err)
	}
	goSrc, err := os.ReadFile("android.go")
	if err != nil {
		t.Fatalf("read android.go: %v", err)
	}
	iosSrc, err := os.ReadFile("ios.go")
	if err != nil {
		t.Fatalf("read ios.go: %v", err)
	}

	want := taurimacros.AndroidBindingExports("org_example", "baseline")
	if len(want) != 24 {
		t.Fatalf("AndroidBindingExports count = %d, want 24", len(want))
	}
	cText := string(cSrc)
	goText := string(goSrc)
	for _, sym := range want {
		switch {
		case strings.HasPrefix(sym, "Java_org_example_baseline_Rust_"):
			method := strings.TrimPrefix(sym, "Java_org_example_baseline_Rust_")
			if !strings.Contains(cText, "("+method+")") {
				t.Errorf("android_jni.c missing Rust export %s", sym)
			}
		case strings.HasPrefix(sym, "Java_org_example_baseline_RustWebChromeClient_"):
			method := strings.TrimPrefix(sym, "Java_org_example_baseline_RustWebChromeClient_")
			if !strings.Contains(cText, "("+method+")") {
				t.Errorf("android_jni.c missing ChromeClient export %s", sym)
			}
		default:
			if !strings.Contains(goText, "//export "+sym) {
				t.Errorf("android.go missing Go export %s", sym)
			}
		}
	}

	iosText := string(iosSrc)
	for _, sym := range []string{taurimacros.StartAppSymbol, "gouri_event", "GouriPluginReply", "GouriChannelData"} {
		if !strings.Contains(iosText, "//export "+sym) {
			t.Errorf("ios.go missing Go export %s", sym)
		}
	}
}
