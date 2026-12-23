// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package trayicon

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
)

func strPtr(s string) *string { return &s }

func TestCounterAndTrayIconId(t *testing.T) {
	c := NewCounter()
	if got := []uint32{c.Next(), c.Next(), c.Next()}; !slices.Equal(got, []uint32{1, 2, 3}) {
		t.Fatalf("Counter = %v, want [1 2 3]", got)
	}
	// Wraparound from MaxUint32 -> 0 -> 1 (matches AtomicU32::fetch_add(1, Relaxed)).
	c.n.Store(math.MaxUint32 - 1)
	if got := []uint32{c.Next(), c.Next(), c.Next()}; !slices.Equal(got, []uint32{math.MaxUint32, 0, 1}) {
		t.Fatalf("Counter wrap = %v", got)
	}

	// Upstream tray_icon_id::test::is_eq
	id := NewTrayIconId("t")
	if !id.Equal(NewTrayIconId("t")) || !id.EqualString("t") || id.String() != "t" {
		t.Fatalf("TrayIconId equality failed: %+v", id)
	}
	if DefaultTrayIconId().String() != "" {
		t.Fatalf("DefaultTrayIconId should be empty")
	}
	if id.Compare(NewTrayIconId("u")) >= 0 || id.Compare(NewTrayIconId("s")) <= 0 {
		t.Fatalf("TrayIconId compare failed")
	}
	u1, u2 := newUniqueTrayIconId(), newUniqueTrayIconId()
	pidPrefix := fmt.Sprintf("%d-", os.Getpid())
	if !strings.HasPrefix(u1.Value, pidPrefix) || !strings.HasPrefix(u2.Value, pidPrefix) || u1.Equal(u2) {
		t.Fatalf("unique IDs invalid: %q %q", u1.Value, u2.Value)
	}

	raw, err := json.Marshal(id)
	if err != nil || string(raw) != `"t"` {
		t.Fatalf("TrayIconId JSON = %q err=%v", raw, err)
	}
	var decoded TrayIconId
	if err := json.Unmarshal([]byte(`"tray-42"`), &decoded); err != nil || decoded.Value != "tray-42" {
		t.Fatalf("TrayIconId unmarshal = %+v err=%v", decoded, err)
	}
	if err := json.Unmarshal([]byte(`123`), &decoded); err == nil {
		t.Fatal("TrayIconId must reject non-string JSON")
	}
}

func TestErrors(t *testing.T) {
	if ErrNotMainThread.Error() != "not on the main thread" {
		t.Fatalf("ErrNotMainThread = %q", ErrNotMainThread)
	}
	inner := errors.New("encode boom")
	pe := PngEncodingError{Err: inner}
	if pe.Error() != "encode boom" || !errors.Is(pe, inner) {
		t.Fatalf("PngEncodingError mismatch: %v", pe)
	}
	if (PngEncodingError{}).Error() != "png encoding error" {
		t.Fatal("zero PngEncodingError message mismatch")
	}
	ke := KsniError{Err: inner}
	if ke.Error() != "ksni error" && !errors.Is(ke, inner) {
		t.Fatalf("KsniError mismatch: %v", ke)
	}
	if (KsniError{}).Error() != "ksni error" {
		t.Fatal("zero KsniError message mismatch")
	}
}

func TestIconValidationAndLifecycle(t *testing.T) {
	if PixelSize != 4 {
		t.Fatalf("PixelSize = %d, want 4", PixelSize)
	}
	_, bad4 := NewRgbaIconFromRGBA([]byte{1, 2, 3}, 1, 1)
	if bad4 == nil || bad4.Error() != "The length of the `rgba` argument (3) isn't divisible by 4, making it impossible to interpret as 32bpp RGBA pixels." {
		t.Fatalf("bad4 = %v", bad4)
	}
	_, badDim := NewRgbaIconFromRGBA([]byte{1, 2, 3, 4}, 2, 2)
	if badDim == nil || badDim.Error() != "The specified dimensions (2x2) don't match the number of pixels supplied by the `rgba` argument (1). For those dimensions, the expected pixel count is 4." {
		t.Fatalf("badDim = %v", badDim)
	}
	osErr := BadIconOsError{Err: muda.NewWindowsOsError(5, "Access is denied.")}
	wantOS := `OS error when instantiating the icon: Os { code: 5, kind: PermissionDenied, message: "Access is denied." }`
	if osErr.Error() != wantOS || !errors.Is(osErr, osErr.Err) {
		t.Fatalf("osErr = %q, want %q", osErr.Error(), wantOS)
	}

	if _, err := NewNoIconFromRGBA([]byte{1, 2}, 1, 1); err == nil {
		t.Fatal("NewNoIconFromRGBA should reject bad byte count")
	}
	if _, err := NewNoIconFromRGBA([]byte{1, 2, 3, 4}, 1, 1); err != nil {
		t.Fatalf("NewNoIconFromRGBA valid failed: %v", err)
	}

	// Verify pixel copy isolation and ref-counted Close.
	fb := &fakeBackend{}
	src := []byte{10, 20, 30, 40}
	icon, bad := IconFromRGBA(fb, src, 1, 1)
	if bad != nil {
		t.Fatalf("IconFromRGBA: %v", bad)
	}
	src[0] = 99
	gotRGBA, ok := icon.RGBA()
	if !ok || !slices.Equal(gotRGBA.RGBA, []byte{10, 20, 30, 40}) {
		t.Fatalf("RGBA copy not isolated: %v ok=%v", gotRGBA.RGBA, ok)
	}
	if icon.String() != "icon#1" || icon.Inner() == nil {
		t.Fatalf("icon string/inner mismatch: %s", icon.String())
	}
	cl := icon.Clone()
	icon.Close()
	if len(fb.log) != 1 { // Only IconFromRGBA, NOT Close yet.
		t.Fatalf("icon closed prematurely while clone lives: %v", fb.log)
	}
	cl.Close()
	cl.Close() // Double close is a no-op.
	if cl.String() != "<closed>" || cl.Inner() != nil {
		t.Fatalf("closed icon mismatch: %s", cl.String())
	}
	if !slices.Equal(fb.log, []string{"IconFromRGBA(1x1,len=4)->icon#1", "Icon.Close(icon#1)"}) {
		t.Fatalf("icon lifecycle log = %v", fb.log)
	}

	// Backend error propagates.
	fbErr := &fakeBackend{iconErr: osErr}
	if _, err := IconFromRGBA(fbErr, []byte{0, 0, 0, 0}, 1, 1); err == nil {
		t.Fatal("expected backend icon error")
	}
}

func TestBuilderTrayIconAndCallOrder(t *testing.T) {
	attrs := DefaultTrayIconAttributes()
	if !attrs.MenuOnLeftClick || !attrs.MenuOnRightClick || attrs.IconIsTemplate || attrs.Tooltip != nil || attrs.Title != nil || attrs.GUID != nil {
		t.Fatalf("unexpected default attrs: %+v", attrs)
	}
	if DefaultTrayIconBuilder().ID().String() != "" {
		t.Fatal("DefaultTrayIconBuilder should have empty ID")
	}

	fb := &fakeBackend{
		rect:   Rect{Size: dpi.PhysicalSize{Width: 22, Height: 22}, Position: dpi.PhysicalPositionF64{X: 100.5, Y: 4}},
		rectOK: true,
	}
	icon, bad := IconFromRGBA(fb, []byte{1, 2, 3, 4}, 1, 1)
	if bad != nil {
		t.Fatal(bad)
	}
	defer icon.Close()

	builder := NewTrayIconBuilder().
		WithID(NewTrayIconId("main-tray")).
		WithMenu(nil).
		WithIcon(icon).
		WithTooltip("tip").
		WithTitle("title").
		WithTempDirPath("/tmp/tray").
		WithIconAsTemplate(true).
		WithMenuOnLeftClick(false).
		WithMenuOnRightClick(true).
		WithGUID(Uint128{Hi: 1, Lo: 2})
	if builder.ID().Value != "main-tray" {
		t.Fatalf("builder ID = %q", builder.ID().Value)
	}

	ti, err := builder.Build(fb)
	if err != nil {
		t.Fatal(err)
	}
	if ti.ID().Value != "main-tray" {
		t.Fatalf("tray ID = %q", ti.ID().Value)
	}

	_ = ti.SetIcon(&icon)
	ti.SetMenu(nil)
	_ = ti.SetTooltip(strPtr("updated"))
	ti.SetTitle(strPtr("new"))
	_ = ti.SetVisible(false)
	ti.SetTempDirPath(strPtr("/var/tmp"))
	ti.SetIconAsTemplate(false)
	_ = ti.SetIconWithAsTemplate(&icon, true)
	ti.SetShowMenuOnLeftClick(true)
	ti.SetShowMenuOnRightClick(false)
	ti.ShowMenu()
	gotRect, ok := ti.Rect()
	if !ok || gotRect != fb.rect {
		t.Fatalf("Rect = (%+v, %v)", gotRect, ok)
	}

	// Clone keeps native tray alive until last owner closes.
	ti2 := ti.Clone()
	ti.Close()
	if ti.SetVisible(true) != ErrClosed {
		t.Fatal("closed handle should return ErrClosed")
	}
	if ti.ID().Value != "main-tray" {
		t.Fatal("ID must stay readable after Close")
	}
	if slices.Contains(fb.log, "TrayIcon.Close(tray#1)") {
		t.Fatalf("tray closed prematurely while clone lives: %v", fb.log)
	}
	ti2.Close()
	ti2.Close()

	wantOrder := []string{
		"IconFromRGBA(1x1,len=4)->icon#1",
		"NewTrayIcon(id=main-tray,left=false,right=true,tmpl=true)->tray#1",
		"SetIcon(tray#1,icon#1)",
		"SetMenu(tray#1,nil)",
		"SetTooltip(tray#1,updated)",
		"SetTitle(tray#1,new)",
		"SetVisible(tray#1,false)",
		"SetTempDirPath(tray#1,/var/tmp)",
		"SetIconAsTemplate(tray#1,false)",
		"SetIconWithAsTemplate(tray#1,icon#1,true)",
		"SetShowMenuOnLeftClick(tray#1,true)",
		"SetShowMenuOnRightClick(tray#1,false)",
		"ShowMenu(tray#1)",
		"Rect(tray#1)",
		"TrayIcon.Close(tray#1)",
	}
	if !slices.Equal(fb.log, wantOrder) {
		t.Fatalf("call order mismatch:\ngot =%v\nwant=%v", fb.log, wantOrder)
	}

	if _, err := NewTrayIcon(nil, DefaultTrayIconAttributes()); err == nil {
		t.Fatal("nil backend should return error")
	}
}

func TestTrayIconEventJSONAndRoundTrip(t *testing.T) {
	// Exact upstream tests::it_serializes check (parsed JSON equality handles 0 vs 0.0).
	evClick := TrayIconEvent{
		Kind:        TrayIconEventClick,
		Id:          NewTrayIconId("id"),
		Position:    dpi.PhysicalPositionF64{},
		Rect:        DefaultRect(),
		Button:      MouseButtonLeft,
		ButtonState: MouseButtonStateDown,
	}
	gotRaw, err := json.Marshal(evClick)
	if err != nil {
		t.Fatal(err)
	}
	var gotMap, wantMap any
	if err := json.Unmarshal(gotRaw, &gotMap); err != nil {
		t.Fatal(err)
	}
	wantJSON := `{"type":"Click","button":"Left","buttonState":"Down","id":"id","position":{"x":0.0,"y":0.0},"rect":{"size":{"width":0,"height":0},"position":{"x":0.0,"y":0.0}}}`
	if err := json.Unmarshal([]byte(wantJSON), &wantMap); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotMap, wantMap) {
		t.Fatalf("Click JSON mismatch:\ngot =%s\nwant=%s", gotRaw, wantJSON)
	}

	// All 5 variants round-trip and preserve ID().
	all := []TrayIconEvent{
		evClick,
		{
			Kind:     TrayIconEventDoubleClick,
			Id:       NewTrayIconId("dc"),
			Position: dpi.PhysicalPositionF64{X: 12.25, Y: 34.5},
			Rect:     Rect{Size: dpi.PhysicalSize{Width: 18, Height: 20}, Position: dpi.PhysicalPositionF64{X: 10, Y: 2}},
			Button:   MouseButtonRight,
		},
		{Kind: TrayIconEventEnter, Id: NewTrayIconId("en"), Position: dpi.PhysicalPositionF64{X: 1, Y: 2}, Rect: DefaultRect()},
		{Kind: TrayIconEventMove, Id: NewTrayIconId("mv"), Position: dpi.PhysicalPositionF64{X: 3, Y: 4}, Rect: DefaultRect()},
		{Kind: TrayIconEventLeave, Id: NewTrayIconId("lv"), Position: dpi.PhysicalPositionF64{X: 5, Y: 6}, Rect: DefaultRect()},
	}
	for _, ev := range all {
		b, err := json.Marshal(ev)
		if err != nil {
			t.Fatalf("marshal %s: %v", ev.Kind, err)
		}
		var dec TrayIconEvent
		if err := json.Unmarshal(b, &dec); err != nil {
			t.Fatalf("unmarshal %s: %v (%s)", ev.Kind, err, b)
		}
		if dec != ev || dec.ID() != ev.Id {
			t.Fatalf("round-trip %s mismatch: got %+v want %+v", ev.Kind, dec, ev)
		}
		// Ensure DoubleClick has no buttonState; Enter/Move/Leave have no button or buttonState.
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if ev.Kind == TrayIconEventDoubleClick {
			if _, has := m["buttonState"]; has {
				t.Fatalf("DoubleClick must not serialize buttonState: %s", b)
			}
		}
		if ev.Kind == TrayIconEventEnter || ev.Kind == TrayIconEventMove || ev.Kind == TrayIconEventLeave {
			if _, has := m["button"]; has {
				t.Fatalf("%s must not serialize button: %s", ev.Kind, b)
			}
			if _, has := m["buttonState"]; has {
				t.Fatalf("%s must not serialize buttonState: %s", ev.Kind, b)
			}
		}
	}

	// Reject unknown/missing fields.
	for _, bad := range []string{
		`{}`,
		`{"type":"Click","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}},"button":"Left"}`,
		`{"type":"Click","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}},"button":"Bad","buttonState":"Up"}`,
		`{"type":"DoubleClick","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}}}`,
		`{"type":"Unknown","id":"x","position":{"x":0,"y":0},"rect":{"size":{"width":0,"height":0},"position":{"x":0,"y":0}}}`,
	} {
		var ev TrayIconEvent
		if err := json.Unmarshal([]byte(bad), &ev); err == nil {
			t.Errorf("expected unmarshal error for %s", bad)
		}
	}
}

func TestEventHubOnceCellSemantics(t *testing.T) {
	ev := func(id string) TrayIconEvent {
		return TrayIconEvent{Kind: TrayIconEventEnter, Id: NewTrayIconId(id)}
	}

	// 1. Set once, set again (ignored), set from inside handler (ignored, no deadlock), FIFO order.
	h1 := newEventHub()
	var seen []string
	var seenSecond []string
	h1.setHandler(func(e TrayIconEvent) {
		seen = append(seen, e.ID().Value)
		// Calling setHandler inside the handler must not deadlock and must be ignored.
		h1.setHandler(func(e2 TrayIconEvent) { seenSecond = append(seenSecond, e2.ID().Value) })
	})
	h1.setHandler(func(e TrayIconEvent) { seenSecond = append(seenSecond, e.ID().Value) })
	h1.send(ev("a"))
	h1.send(ev("b"))
	h1.send(ev("c"))
	if !slices.Equal(seen, []string{"a", "b", "c"}) || len(seenSecond) != 0 || h1.receiver().Len() != 0 {
		t.Fatalf("seen=%v seenSecond=%v qlen=%d", seen, seenSecond, h1.receiver().Len())
	}

	// 2. Events without a handler lock the slot to channel mode; later setHandler is ignored.
	h2 := newEventHub()
	h2.send(ev("1"))
	var late []string
	h2.setHandler(func(e TrayIconEvent) { late = append(late, e.ID().Value) })
	h2.send(ev("2"))
	if len(late) != 0 || h2.receiver().Len() != 2 {
		t.Fatalf("late=%v qlen=%d", late, h2.receiver().Len())
	}
	e1 := h2.receiver().Recv()
	<-h2.receiver().Ready()
	e2, ok := h2.receiver().TryRecv()
	if !ok || e1.ID().Value != "1" || e2.ID().Value != "2" {
		t.Fatalf("fifo mismatch: %+v %+v ok=%v", e1, e2, ok)
	}
	if _, ok := h2.receiver().TryRecv(); ok {
		t.Fatal("expected empty receiver")
	}

	// 3. First call with nil locks channel mode permanently.
	h3 := newEventHub()
	h3.setHandler(nil)
	var afterNil []string
	h3.setHandler(func(e TrayIconEvent) { afterNil = append(afterNil, e.ID().Value) })
	h3.send(ev("x"))
	if len(afterNil) != 0 || h3.receiver().Len() != 1 {
		t.Fatalf("afterNil=%v qlen=%d", afterNil, h3.receiver().Len())
	}
}

func TestGlobalEventHandlerAndReceiver(t *testing.T) {
	// Exercise process-wide TrayIconEventReceiver, SetTrayIconEventHandler, and SendTrayIconEvent.
	// Send first without a handler so the global OnceCell settles on the channel without affecting order.
	SendTrayIconEvent(TrayIconEvent{Kind: TrayIconEventMove, Id: NewTrayIconId("g1")})
	var lateCalled bool
	SetTrayIconEventHandler(func(TrayIconEvent) { lateCalled = true })
	SendTrayIconEvent(TrayIconEvent{Kind: TrayIconEventLeave, Id: NewTrayIconId("g2")})
	if lateCalled {
		t.Fatal("late global handler must not run after event already locked channel mode")
	}
	r := TrayIconEventReceiver()
	e1, ok1 := r.TryRecv()
	e2, ok2 := r.TryRecv()
	if !ok1 || !ok2 || e1.ID().Value != "g1" || e2.ID().Value != "g2" {
		t.Fatalf("global FIFO mismatch: (%+v,%v) (%+v,%v)", e1, ok1, e2, ok2)
	}
}
