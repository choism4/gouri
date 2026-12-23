// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Unit tests for internal/port/tauri/error.go and state.go,
// including upstream tests ported from tauri 2.12.7, src/state.rs.

package tauri_test

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
)

func TestErrorDisplayAndJSON(t *testing.T) {
	cause := errors.New("boom")
	cases := []struct {
		err  *tauri.Error
		want string
	}{
		{&tauri.Error{Kind: tauri.ErrKindRuntime, Cause: cause}, "runtime error: boom"},
		{&tauri.Error{Kind: tauri.ErrKindWindowLabelAlreadyExists, Arg0: "main"}, "a window with label `main` already exists"},
		{&tauri.Error{Kind: tauri.ErrKindWebviewLabelAlreadyExists, Arg0: "sub"}, "a webview with label `sub` already exists"},
		{&tauri.Error{Kind: tauri.ErrKindCannotReparentWebviewWindow}, "cannot reparent when using a WebviewWindow"},
		{&tauri.Error{Kind: tauri.ErrKindAssetNotFound, Arg0: "/x.js"}, "asset not found: /x.js"},
		{&tauri.Error{Kind: tauri.ErrKindJson, Cause: cause}, "JSON error: boom"},
		{&tauri.Error{Kind: tauri.ErrKindIo, Cause: cause}, "boom"},
		{&tauri.Error{Kind: tauri.ErrKindInvalidIcon, Cause: cause}, "invalid icon: boom"},
		{&tauri.Error{Kind: tauri.ErrKindInvalidArgs, Arg0: "cmd", Arg1: "arg", Cause: cause}, "invalid args `arg` for command `cmd`: boom"},
		{&tauri.Error{Kind: tauri.ErrKindSetup, Cause: tauri.SetupError{Err: cause}}, "error encountered during setup hook: boom"},
		{&tauri.Error{Kind: tauri.ErrKindPluginInitialization, Arg0: "fs", Arg1: "denied"}, "failed to initialize plugin `fs`: denied"},
		{&tauri.Error{Kind: tauri.ErrKindInvalidUrl, Cause: cause}, "invalid url: boom"},
		{&tauri.Error{Kind: tauri.ErrKindJoinError, Cause: cause}, "boom"},
		{&tauri.Error{Kind: tauri.ErrKindIsolationPattern, Cause: cause}, "isolation pattern error: boom"},
		{&tauri.Error{Kind: tauri.ErrKindInvalidWebviewUrl, Arg0: "bad://"}, "invalid window url: bad://"},
		{&tauri.Error{Kind: tauri.ErrKindGlobPattern, Cause: cause}, "invalid glob pattern: boom"},
		{&tauri.Error{Kind: tauri.ErrKindImage, Cause: cause}, "failed to process image: boom"},
		{&tauri.Error{Kind: tauri.ErrKindInvalidWindowHandle}, "Unexpected `raw_window_handle` for the current platform"},
		{&tauri.Error{Kind: tauri.ErrKindJni, Cause: cause}, "jni error: boom"},
		{&tauri.Error{Kind: tauri.ErrKindFailedToReceiveMessage}, "failed to receive message"},
		{&tauri.Error{Kind: tauri.ErrKindMenu, Cause: cause}, "menu error: boom"},
		{&tauri.Error{Kind: tauri.ErrKindBadMenuIcon, Cause: cause}, "boom"},
		{&tauri.Error{Kind: tauri.ErrKindTray, Cause: cause}, "tray icon error: boom"},
		{&tauri.Error{Kind: tauri.ErrKindBadTrayIcon, Cause: cause}, "boom"},
		{&tauri.Error{Kind: tauri.ErrKindNoParent}, "path does not have a parent"},
		{&tauri.Error{Kind: tauri.ErrKindNoExtension}, "path does not have an extension"},
		{&tauri.Error{Kind: tauri.ErrKindNoBasename}, "path does not have a basename"},
		{&tauri.Error{Kind: tauri.ErrKindNonUtf8Path, Arg0: "/bad"}, "path is not valid UTF-8: /bad"},
		{&tauri.Error{Kind: tauri.ErrKindCurrentDir, Cause: cause}, "failed to read current dir: boom"},
		{&tauri.Error{Kind: tauri.ErrKindUnknownPath}, "unknown path"},
		{&tauri.Error{Kind: tauri.ErrKindInvalidAppDirectoriesOverride, Arg0: "/d", Arg1: "missing"}, "invalid `app > appDirectoriesOverride` path `/d`: missing"},
		{&tauri.Error{Kind: tauri.ErrKindPluginInvoke, Cause: cause}, "boom"},
		{&tauri.Error{Kind: tauri.ErrKindWindowNotFound}, "window not found"},
		{&tauri.Error{Kind: tauri.ErrKindBadResourceId, ResourceID: 42}, "The resource id 42 is invalid."},
		{&tauri.Error{Kind: tauri.ErrKindAnyhow, Cause: cause}, "boom"},
		{&tauri.Error{Kind: tauri.ErrKindWebviewNotFound}, "webview not found"},
		{&tauri.Error{Kind: tauri.ErrKindUnstableFeatureNotSupported}, "this feature requires the `unstable` flag on Cargo.toml"},
		{&tauri.Error{Kind: tauri.ErrKindCannotDeserializeScope, Cause: cause}, "error deserializing scope: boom"},
		{&tauri.Error{Kind: tauri.ErrKindRawHandleError, Cause: cause}, "boom"},
		{&tauri.Error{Kind: tauri.ErrKindCsprng, Cause: cause}, "unable to generate random bytes from the operating system: boom"},
		{&tauri.Error{Kind: tauri.ErrKindInvokeKey}, "bad __TAURI_INVOKE_KEY__ value received in ipc message"},
		{tauri.NewIllegalEventNameError("some\r illegal event name"), `only alphanumeric, '-', '/', ':', '_' permitted for event names: "some\r illegal event name"`},
		{tauri.NewIllegalEventNameError("a\x00b\x7fc'd\"e\\f\u0085g🚀"), "only alphanumeric, '-', '/', ':', '_' permitted for event names: \"a\\0b\\u{7f}c'd\\\"e\\\\f\\u{85}g🚀\""},
		{tauri.NewIllegalEventNameError("\u0378\uE000a\u0301"), `only alphanumeric, '-', '/', ':', '_' permitted for event names: "\u{378}\u{e000}a\u{301}"`},
		{&tauri.Error{Kind: tauri.ErrKindTokioOneshotRecv, Cause: cause}, "boom"},
		{&tauri.Error{Kind: tauri.ErrKindUnexpectedMenuKind}, "Unexpected menu kind"},
		{&tauri.Error{Kind: tauri.ErrKindImageFromResource, Cause: cause}, "Can not load Image from icon resources: boom"},
	}
	for i, c := range cases {
		if got := c.err.Error(); got != c.want {
			t.Fatalf("case %d Error() = %q, want %q", i, got, c.want)
		}
		b, err := json.Marshal(c.err)
		if err != nil {
			t.Fatalf("case %d MarshalJSON err: %v", i, err)
		}
		var s string
		if err := json.Unmarshal(b, &s); err != nil || s != c.want {
			t.Fatalf("case %d JSON = %s, want %q", i, b, c.want)
		}
	}
	if (tauri.SetupError{}).Error() != "" {
		t.Fatal("empty SetupError should format as empty string")
	}
	if !errors.Is(&tauri.Error{Kind: tauri.ErrKindIo, Cause: cause}, cause) {
		t.Fatal("Error.Unwrap should expose cause")
	}
	if !errors.Is(tauri.SetupError{Err: cause}, cause) {
		t.Fatal("SetupError.Unwrap should expose cause")
	}
}

func TestStateManagerUpstream(t *testing.T) {
	// get_panics
	func() {
		defer func() {
			r := recover()
			if r == nil || !strings.Contains(r.(string), "state not found for type") {
				t.Fatalf("expected panic with 'state not found for type', got %v", r)
			}
		}()
		sm := tauri.NewStateManager()
		_ = tauri.GetState[*string](sm)
	}()

	// simple_set_get
	sm := tauri.NewStateManager()
	if !tauri.SetState[uint32](sm, 1) {
		t.Fatal("first SetState should return true")
	}
	if got := tauri.GetState[uint32](sm); *got.Inner() != 1 || *got.Deref() != 1 || *got.Get() != 1 || *got.Clone().Inner() != 1 {
		t.Fatalf("unexpected GetState: %+v", got)
	}

	// Shared cell: mutating a struct via Get() persists (never copies T).
	type counter struct {
		mu sync.Mutex
		n  int
	}
	if !tauri.SetState(sm, counter{n: 1}) {
		t.Fatal("SetState[counter] failed")
	}
	c1 := tauri.GetState[counter](sm).Get()
	c1.mu.Lock()
	c1.n = 5
	c1.mu.Unlock()
	if got := tauri.GetState[counter](sm).Get().n; got != 5 {
		t.Fatalf("shared cell mutation lost: got %d want 5", got)
	}

	// Nil interface value is stored, read, and unmanaged without panicking.
	if !tauri.SetState[any](sm, nil) {
		t.Fatal("SetState[any](nil) failed")
	}
	if st, ok := tauri.TryGetState[any](sm); !ok || st.Get() == nil || *st.Get() != nil {
		t.Fatalf("TryGetState[any](nil) got (%v, %v)", st, ok)
	}
	if v, ok := tauri.UnmanageState[any](sm); !ok || v == nil || *v != nil {
		t.Fatalf("UnmanageState[any](nil) got (%v, %v)", v, ok)
	}

	// two_put_get (refuses replacement, keeps first value)
	if !tauri.SetState[string](sm, "Hello, world!") {
		t.Fatal("first string SetState should return true")
	}
	old := tauri.GetState[string](sm)
	if tauri.SetState[string](sm, "Bye bye!") {
		t.Fatal("second string SetState must return false")
	}
	if got := *tauri.GetState[string](sm).Inner(); got != "Hello, world!" || *old.Inner() != "Hello, world!" {
		t.Fatalf("value was replaced: %q / %q", got, *old.Inner())
	}

	// simple_set_get_unmanage (and Go GC safety: previously held State stays valid)
	v, ok := tauri.UnmanageState[uint32](sm)
	if !ok || v == nil || *v != 1 {
		t.Fatalf("UnmanageState got (%v, %v), want (1, true)", v, ok)
	}
	if _, ok := tauri.UnmanageState[uint32](sm); ok {
		t.Fatal("second UnmanageState should return false")
	}
	if _, ok := tauri.TryGetState[uint32](sm); ok {
		t.Fatal("TryGetState after unmanage should return false")
	}
	if !tauri.SetState[uint32](sm, 2) || *tauri.GetState[uint32](sm).Inner() != 2 {
		t.Fatal("SetState after unmanage failed")
	}
	// Caller holding previous string State still reads old value safely after unmanage.
	if _, ok := tauri.UnmanageState[string](sm); !ok {
		t.Fatal("expected string unmanage to succeed")
	}
	if *old.Inner() != "Hello, world!" {
		t.Fatalf("held State changed after unmanage: %q", *old.Inner())
	}

	// dst_set_get
	if !tauri.SetState[[4]uint32](sm, [4]uint32{1, 2, 3, 4}) {
		t.Fatal("array SetState failed")
	}
	if got := *tauri.GetState[[4]uint32](sm).Inner(); got != [4]uint32{1, 2, 3, 4} {
		t.Fatalf("array GetState = %v", got)
	}

	// many_puts_only_one_succeeds
	sm2 := tauri.NewStateManager()
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < 1000; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if tauri.SetState[int64](sm2, 10) {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 || *tauri.GetState[int64](sm2).Inner() != 10 {
		t.Fatalf("expected exactly 1 win, got %d", wins)
	}

	// Zero State returns nil pointer.
	var zero tauri.State[int]
	if zero.Get() != nil || zero.Inner() != nil || zero.Deref() != nil {
		t.Fatal("zero State must return nil pointer")
	}

	// StateFromCommandError matches upstream InvokeError text (src/state.rs:64).
	if msg := tauri.StateFromCommandError("my_state", "my_cmd").Error(); msg != "state not managed for field `my_state` on command `my_cmd`. You must call `.manage()` before using this command" {
		t.Fatalf("StateFromCommandError = %q", msg)
	}
}

func TestMarshalSerdeJSON(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{[]byte{1, 2, 255}, `[1,2,255]`},
		{[]byte(nil), `[]`},
		{float64(1.0), `1.0`},
		{math.Copysign(0, -1), `-0.0`},
		{float64(0), `0.0`},
		{float64(1e20), `1e+20`},
		{float64(1e-5), `0.00001`},
		{math.NaN(), `null`},
		{"<b>&amp;</script>\u2028\u2029", "\"<b>&amp;</script>\u2028\u2029\""},
	}
	for i, c := range cases {
		got, err := serdejson.Marshal(c.in)
		if err != nil {
			t.Fatalf("case %d err: %v", i, err)
		}
		if got != c.want {
			t.Fatalf("case %d got %q want %q", i, got, c.want)
		}
	}
}

func TestDetachedMutex(t *testing.T) {
	sm := tauri.NewStateManager()
	tauri.SetState(sm, sync.Mutex{})
	original := tauri.GetState[sync.Mutex](sm).Get()
	original.Lock()
	detached, ok := tauri.UnmanageState[sync.Mutex](sm)
	original.Unlock()
	if !ok || detached != original || !detached.TryLock() {
		t.Fatal("unmanage copied the lock")
	}
	detached.Unlock()
	tauri.SetState(sm, sync.Mutex{})
	if tauri.GetState[sync.Mutex](sm).Get() == original {
		t.Fatal("reused detached storage")
	}
}

func TestConcurrentDetach(t *testing.T) {
	sm := tauri.NewStateManager()
	var wg sync.WaitGroup
	for i := 1; i <= 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 500 {
				tauri.SetState(sm, i)
				s, found := tauri.TryGetState[int](sm)
				detached, ok := tauri.UnmanageState[int](sm)
				if ok && (*detached < 1 || *detached > 8) {
					t.Error("invalid detached value")
				}
				if found && (s.Get() != s.Clone().Get() || *s.Get() < 1 || *s.Get() > 8) {
					t.Error("invalid retained state")
				}
			}
		}()
	}
	wg.Wait()
}
