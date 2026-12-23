// Tests written for the Go translation of keyboard.rs covering multi-message
// sequences, dead keys, AltGr fake Ctrl suppression, focus changes, layout
// changes mid-sequence, closed windows mid-sequence, PendingEventQueue, and
// grapheme counting.

package windows

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

func makeKeyLParam(scancode uint8, extended, prevDown, transitionUp bool) uintptr {
	var lp uintptr = uintptr(scancode) << 16
	if extended {
		lp |= 1 << 24
	}
	if prevDown {
		lp |= 1 << 30
	}
	if transitionUp {
		lp |= 1 << 31
	}
	return lp
}

func TestKeyEventBuilderSequences(t *testing.T) {
	fixtures := fiveLayoutFixtures()
	stub := installMultiLayoutStub(t, fixtures, hklUS)
	b := NewKeyEventBuilder()
	var res ProcResult

	// 1. Simple WM_KEYDOWN + WM_CHAR ('a').
	stub.peekQueue = []MSG{{Message: WM_CHAR, WParam: 'a'}}
	evs := b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	if len(evs) != 0 || res.Kind != ProcResultValue {
		t.Fatalf("expected deferred WM_KEYDOWN, got %d events res=%+v", len(evs), res)
	}
	evs = b.ProcessMessage(0x100, WM_CHAR, 'a', 0, &res)
	if len(evs) != 1 || !evs[0].Event.LogicalKey.Equal(tao.KeyCharacter{Text: "a"}) {
		t.Fatalf("expected 'a', got %+v", evs)
	}
	if txt, ok := evs[0].Event.TextWithAllModifiers(); !ok || txt != "a" {
		t.Fatalf("TextWithAllModifiers = (%q, %v)", txt, ok)
	}

	// 2. Stray WM_CHAR with no pending eventInfo (IME) is ignored.
	if got := b.ProcessMessage(0x100, WM_CHAR, 'z', 0, &res); len(got) != 0 {
		t.Fatalf("stray WM_CHAR should be ignored, got %+v", got)
	}

	// 3. Alt+F4 WM_SYSKEYDOWN is skipped.
	if got := b.ProcessMessage(0x100, WM_SYSKEYDOWN, uintptr(VK_F4), makeKeyLParam(0x3E, false, false, false), &res); len(got) != 0 {
		t.Fatalf("Alt+F4 must be skipped, got %+v", got)
	}

	// 4. UTF-16 surrogate pair coalescing (😀 = U+1F600 = 0xD83D 0xDE00).
	stub.peekQueue = []MSG{
		{Message: WM_CHAR, WParam: 0xD83D},
		{Message: WM_CHAR, WParam: 0xDE00},
	}
	b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	if got := b.ProcessMessage(0x100, WM_CHAR, 0xD83D, 0, &res); len(got) != 0 {
		t.Fatalf("expected coalescing after high surrogate, got %+v", got)
	}
	evs = b.ProcessMessage(0x100, WM_CHAR, 0xDE00, 0, &res)
	if len(evs) != 1 || evs[0].Event.Text == nil || *evs[0].Event.Text != "😀" {
		t.Fatalf("expected surrogate pair 😀, got %+v", evs)
	}

	// 5. UTF-32 astral char in WM_CHAR (🚀 = 0x1F680).
	stub.peekQueue = []MSG{{Message: WM_CHAR, WParam: 0x1F680}}
	b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	evs = b.ProcessMessage(0x100, WM_CHAR, 0x1F680, 0, &res)
	if len(evs) != 1 || evs[0].Event.Text == nil || *evs[0].Event.Text != "🚀" {
		t.Fatalf("expected astral 🚀, got %+v", evs)
	}

	// 6. Ctrl+A uses mod_no_ctrl text ("a") while text_with_all_modifiers keeps control char ("\x01").
	stub.kbdState[VK_CONTROL] = 0x80
	stub.peekQueue = []MSG{{Message: WM_CHAR, WParam: 0x01}}
	b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	evs = b.ProcessMessage(0x100, WM_CHAR, 0x01, 0, &res)
	if len(evs) != 1 || evs[0].Event.Text == nil || *evs[0].Event.Text != "a" {
		t.Fatalf("Ctrl+A Text = %+v, want 'a'", evs)
	}
	if all, ok := evs[0].Event.TextWithAllModifiers(); !ok || all != "\x01" {
		t.Fatalf("Ctrl+A TextWithAllModifiers = (%q, %v), want '\\x01'", all, ok)
	}
	stub.kbdState[VK_CONTROL] = 0

	// 7. Ctrl+NumLock and Ctrl+Pause preserve key identity.
	stub.kbdState[VK_CONTROL] = 0x80
	evs = b.ProcessMessage(0x100, WM_KEYDOWN, uintptr(VK_PAUSE), makeKeyLParam(0x45, true, false, false), &res)
	if len(evs) != 1 || !evs[0].Event.LogicalKey.Equal(tao.KeyNamed{Key: tao.NamedKeyNumLock}) {
		t.Fatalf("Ctrl+NumLock got %+v", evs)
	}
	evs = b.ProcessMessage(0x100, WM_KEYDOWN, uintptr(VK_PAUSE), makeKeyLParam(0x45, false, false, false), &res)
	if len(evs) != 1 || !evs[0].Event.LogicalKey.Equal(tao.KeyNamed{Key: tao.NamedKeyPause}) {
		t.Fatalf("Ctrl+Pause got %+v", evs)
	}
	stub.kbdState[VK_CONTROL] = 0

	// 8. Scancode=0 in lParam falls back to MapVirtualKeyEx.
	evs = b.ProcessMessage(0x100, WM_KEYDOWN, 'A', 0, &res)
	if len(evs) != 1 || evs[0].Event.PhysicalKey.Kind() != tao.KeyCodeKindKeyA {
		t.Fatalf("scancode=0 fallback got %+v", evs)
	}

	// 9. Stray WM_DEADCHAR does not panic.
	if got := b.ProcessMessage(0x100, WM_DEADCHAR, '^', 0, &res); len(got) != 0 {
		t.Fatalf("stray WM_DEADCHAR got %+v", got)
	}

	// 10. Normal (non-F4) WM_SYSKEYDOWN sets ProcResultDefWindowProc and emits event.
	stub.peekQueue = nil
	res = ProcResult{Kind: ProcResultValue, Value: 42}
	evs = b.ProcessMessage(0x100, WM_SYSKEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	if len(evs) != 1 || res.Kind != ProcResultDefWindowProc {
		t.Fatalf("normal WM_SYSKEYDOWN got %d events res=%+v, want 1 event and DefWindowProc", len(evs), res)
	}
	if evs[0].Event.State != tao.ElementStatePressed || evs[0].Event.Repeat {
		t.Fatalf("normal WM_SYSKEYDOWN state/repeat = %+v", evs[0].Event)
	}

	// 11. Repeat WM_KEYDOWN (prevDown=1, transUp=0) sets Repeat=true.
	evs = b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, true, false), &res)
	if len(evs) != 1 || !evs[0].Event.Repeat {
		t.Fatalf("repeat WM_KEYDOWN got %+v, want Repeat=true", evs)
	}

	// 12. Delivered real (non-fake) WM_KEYUP (prevDown=1, transUp=1) sets Repeat=false.
	res = ProcResult{Kind: ProcResultDefWindowProc}
	evs = b.ProcessMessage(0x100, WM_KEYUP, 'A', makeKeyLParam(0x1E, false, true, true), &res)
	if len(evs) != 1 || evs[0].Event.State != tao.ElementStateReleased || evs[0].Event.Repeat || res.Kind != ProcResultValue || res.Value != 0 {
		t.Fatalf("real WM_KEYUP got %+v res=%+v, want Released Repeat=false Value(0)", evs, res)
	}

	// 13. WM_SYSKEYUP (prevDown=1, transUp=1) emits released event with Repeat=false and Value(0).
	res = ProcResult{Kind: ProcResultDefWindowProc}
	evs = b.ProcessMessage(0x100, WM_SYSKEYUP, 'A', makeKeyLParam(0x1E, false, true, true), &res)
	if len(evs) != 1 || evs[0].Event.State != tao.ElementStateReleased || evs[0].Event.Repeat || res.Kind != ProcResultValue || res.Value != 0 {
		t.Fatalf("WM_SYSKEYUP got %+v res=%+v, want Released Repeat=false Value(0)", evs, res)
	}

	// 14. WM_SYSCHAR after WM_SYSKEYDOWN emits text with Value(0).
	stub.peekQueue = []MSG{{Message: WM_SYSCHAR, WParam: 'a'}}
	b.ProcessMessage(0x100, WM_SYSKEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	if res.Kind != ProcResultDefWindowProc {
		t.Fatalf("deferred WM_SYSKEYDOWN res=%+v, want DefWindowProc", res)
	}
	res = ProcResult{Kind: ProcResultDefWindowProc}
	evs = b.ProcessMessage(0x100, WM_SYSCHAR, 'a', 0, &res)
	if len(evs) != 1 || evs[0].Event.Text == nil || *evs[0].Event.Text != "a" || res.Kind != ProcResultValue || res.Value != 0 {
		t.Fatalf("WM_SYSCHAR got %+v res=%+v, want 'a' Value(0)", evs, res)
	}

	// 15. WM_SYSDEADCHAR after WM_SYSKEYDOWN on German layout emits Dead('^') with Value(0).
	stub.hkl = hklDE
	stub.peekQueue = []MSG{{Message: WM_SYSDEADCHAR, WParam: '^'}}
	b.ProcessMessage(0x100, WM_SYSKEYDOWN, uintptr(VK_OEM_3), makeKeyLParam(0x29, false, false, false), &res)
	res = ProcResult{Kind: ProcResultDefWindowProc}
	evs = b.ProcessMessage(0x100, WM_SYSDEADCHAR, '^', 0, &res)
	caret := '^'
	if len(evs) != 1 || !evs[0].Event.LogicalKey.Equal(tao.KeyDead{Char: &caret}) || res.Kind != ProcResultValue || res.Value != 0 {
		t.Fatalf("WM_SYSDEADCHAR got %+v res=%+v, want Dead('^') Value(0)", evs, res)
	}
	stub.hkl = hklUS

	// 16. Extended grapheme sequences from review: "👍🏽" (1 cluster) and "a\u200db" (2 clusters).
	stub.peekQueue = []MSG{
		{Message: WM_CHAR, WParam: 0xD83D},
		{Message: WM_CHAR, WParam: 0xDC4D},
		{Message: WM_CHAR, WParam: 0xD83C},
		{Message: WM_CHAR, WParam: 0xDFFD},
	}
	b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	b.ProcessMessage(0x100, WM_CHAR, 0xD83D, 0, &res)
	b.ProcessMessage(0x100, WM_CHAR, 0xDC4D, 0, &res)
	b.ProcessMessage(0x100, WM_CHAR, 0xD83C, 0, &res)
	evs = b.ProcessMessage(0x100, WM_CHAR, 0xDFFD, 0, &res)
	if len(evs) != 1 || evs[0].Event.Text == nil || *evs[0].Event.Text != "👍🏽" {
		t.Fatalf("thumbs-up skin tone Text = %+v, want 👍🏽", evs)
	}
	if !evs[0].Event.LogicalKey.Equal(tao.KeyCharacter{Text: "👍🏽"}) {
		t.Fatalf("thumbs-up skin tone LogicalKey = %v, want Character(👍🏽)", evs[0].Event.LogicalKey)
	}

	stub.peekQueue = []MSG{
		{Message: WM_CHAR, WParam: 'a'},
		{Message: WM_CHAR, WParam: 0x200D},
		{Message: WM_CHAR, WParam: 'b'},
	}
	b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	b.ProcessMessage(0x100, WM_CHAR, 'a', 0, &res)
	b.ProcessMessage(0x100, WM_CHAR, 0x200D, 0, &res)
	evs = b.ProcessMessage(0x100, WM_CHAR, 'b', 0, &res)
	if len(evs) != 1 || evs[0].Event.Text == nil || *evs[0].Event.Text != "a\u200db" {
		t.Fatalf("a+ZWJ+b Text = %+v, want 'a\\u200db'", evs)
	}
	if !evs[0].Event.LogicalKey.Equal(tao.KeyCharacter{Text: "a"}) {
		t.Fatalf("a+ZWJ+b LogicalKey = %v, want Character(a) fallback", evs[0].Event.LogicalKey)
	}

	// 17. Invalid scalar above U+10FFFF is dropped (documented departure from upstream zero units).
	stub.peekQueue = []MSG{{Message: WM_CHAR, WParam: 0x110000}}
	b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	evs = b.ProcessMessage(0x100, WM_CHAR, 0x110000, 0, &res)
	if len(evs) != 1 || evs[0].Event.Text != nil {
		t.Fatalf("invalid scalar > U+10FFFF should drop text, got %+v", evs)
	}

	// 18. Every PeekKeyMessage call uses exact hwnd, WM_KEYFIRST..WM_KEYLAST, and literal PM_NOREMOVE (0).
	if len(stub.peekCalls) == 0 {
		t.Fatal("expected PeekKeyMessage calls")
	}
	for i, c := range stub.peekCalls {
		if c.hwnd != 0x100 || c.msgMin != WM_KEYFIRST || c.msgMax != WM_KEYLAST || c.remove != 0 {
			t.Fatalf("peekCall[%d] = %+v, want hwnd=0x100 min=WM_KEYFIRST max=WM_KEYLAST remove=0 (PM_NOREMOVE)", i, c)
		}
	}
}

func TestDeadKeysAltGrFocusLayoutChangeAndClosedWindow(t *testing.T) {
	fixtures := fiveLayoutFixtures()
	stub := installMultiLayoutStub(t, fixtures, hklDE)
	b := NewKeyEventBuilder()
	var res ProcResult

	// 1. German dead key: WM_DEADCHAR produces Dead('^') with key_without_modifiers Character("^").
	stub.peekQueue = []MSG{{Message: WM_DEADCHAR, WParam: '^'}}
	b.ProcessMessage(0x100, WM_KEYDOWN, uintptr(VK_OEM_3), makeKeyLParam(0x29, false, false, false), &res)
	evs := b.ProcessMessage(0x100, WM_DEADCHAR, '^', 0, &res)
	caret := '^'
	if len(evs) != 1 || !evs[0].Event.LogicalKey.Equal(tao.KeyDead{Char: &caret}) {
		t.Fatalf("DE dead key logical_key = %+v", evs)
	}
	if !evs[0].Event.KeyWithoutModifiers().Equal(tao.KeyCharacter{Text: "^"}) {
		t.Fatalf("DE dead key key_without_modifiers = %v, want Character('^')", evs[0].Event.KeyWithoutModifiers())
	}

	// 2. Uncombined dead key + 'x' produces "^x" (2 graphemes) -> logical_key falls back to 'x'.
	stub.peekQueue = []MSG{{Message: WM_CHAR, WParam: '^'}, {Message: WM_CHAR, WParam: 'x'}}
	b.ProcessMessage(0x100, WM_KEYDOWN, 'X', makeKeyLParam(0x2D, false, false, false), &res)
	b.ProcessMessage(0x100, WM_CHAR, '^', 0, &res)
	evs = b.ProcessMessage(0x100, WM_CHAR, 'x', 0, &res)
	if len(evs) != 1 || !evs[0].Event.LogicalKey.Equal(tao.KeyCharacter{Text: "x"}) {
		t.Fatalf("uncombined dead key should fall back to 'x', got %+v", evs)
	}

	// 3. AltGr fake Ctrl suppression on DE (both keydown and keyup).
	altGrLP := makeKeyLParam(0x38, true, false, false)
	stub.peekQueue = []MSG{{Message: WM_KEYDOWN, WParam: uintptr(VK_RMENU), LParam: altGrLP}}
	if got := b.ProcessMessage(0x100, WM_KEYDOWN, uintptr(VK_CONTROL), makeKeyLParam(0x1D, false, false, false), &res); len(got) != 0 {
		t.Fatalf("fake Ctrl keydown before AltGr must be suppressed, got %+v", got)
	}
	stub.peekQueue = []MSG{{Message: WM_KEYUP, WParam: uintptr(VK_RMENU), LParam: altGrLP}}
	if got := b.ProcessMessage(0x100, WM_KEYUP, uintptr(VK_CONTROL), makeKeyLParam(0x1D, false, true, true), &res); len(got) != 0 {
		t.Fatalf("fake Ctrl keyup before AltGr must be suppressed, got %+v", got)
	}
	// On US (no AltGr), Ctrl before 0xE038 is NOT suppressed.
	stub.hkl = hklUS
	stub.peekQueue = []MSG{{Message: WM_KEYDOWN, WParam: uintptr(VK_RMENU), LParam: altGrLP}}
	if got := b.ProcessMessage(0x100, WM_KEYDOWN, uintptr(VK_CONTROL), makeKeyLParam(0x1D, false, false, false), &res); len(got) != 1 {
		t.Fatalf("US Ctrl before RightAlt must NOT be suppressed, got %+v", got)
	}

	// 4. Focus change synthesizes press (CapsLock, non-mod, mod) and release (CapsLock, mod, non-mod).
	stub.asyncState[VK_CAPITAL] = -32768
	stub.asyncState[VK_LSHIFT] = -32768
	stub.asyncState['A'] = -32768
	stub.keyState[VK_CAPITAL] = 1
	evs = b.ProcessMessage(0x100, WM_SETFOCUS, 0, 0, &res)
	if len(evs) != 3 || !evs[0].IsSynthetic ||
		evs[0].Event.PhysicalKey.Kind() != tao.KeyCodeKindCapsLock ||
		evs[1].Event.PhysicalKey.Kind() != tao.KeyCodeKindKeyA ||
		evs[2].Event.PhysicalKey.Kind() != tao.KeyCodeKindShiftLeft {
		t.Fatalf("WM_SETFOCUS order mismatch: %+v", evs)
	}
	stub.kbdState[VK_CAPITAL] = 0x81
	stub.kbdState[VK_LSHIFT] = 0x80
	stub.kbdState['A'] = 0x80
	evs = b.ProcessMessage(0x100, WM_KILLFOCUS, 0, 0, &res)
	if len(evs) != 3 ||
		evs[0].Event.PhysicalKey.Kind() != tao.KeyCodeKindCapsLock ||
		evs[1].Event.PhysicalKey.Kind() != tao.KeyCodeKindShiftLeft ||
		evs[2].Event.PhysicalKey.Kind() != tao.KeyCodeKindKeyA {
		t.Fatalf("WM_KILLFOCUS order mismatch: %+v", evs)
	}

	// 5. Layout change mid-sequence (US WM_KEYDOWN -> DE WM_CHAR with Ctrl).
	stub.kbdState = [256]byte{}
	stub.hkl = hklUS
	stub.peekQueue = []MSG{{Message: WM_CHAR, WParam: 0x01}}
	b.ProcessMessage(0x100, WM_KEYDOWN, 'Q', makeKeyLParam(0x10, false, false, false), &res)
	stub.hkl = hklFR // switch layout before WM_CHAR arrives!
	stub.kbdState[VK_CONTROL] = 0x80
	evs = b.ProcessMessage(0x100, WM_CHAR, 0x01, 0, &res)
	if len(evs) != 1 || evs[0].Event.Text == nil || *evs[0].Event.Text != "a" {
		t.Fatalf("layout switch mid-sequence (FR Q->'a'), got %+v", evs)
	}

	// 6. Closed window mid-sequence drops pending state cleanly.
	stub.kbdState = [256]byte{}
	stub.peekQueue = []MSG{{Message: WM_CHAR, WParam: 'a'}}
	b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res)
	b.Close()
	b.Close() // idempotent
	if got := b.ProcessMessage(0x100, WM_CHAR, 'a', 0, &res); len(got) != 0 {
		t.Fatalf("closed window must not emit WM_CHAR, got %+v", got)
	}
	res = ProcResult{Kind: ProcResultValue, Value: 99}
	if got := b.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res); len(got) != 0 || res.Value != 99 {
		t.Fatalf("closed window must return early without touching res, got %+v res=%+v", got, res)
	}

	// 7. Window closed inside PeekMessageW during WM_KEYDOWN.
	b2 := NewKeyEventBuilder()
	stub.onPeek = func() { b2.Close() }
	if got := b2.ProcessMessage(0x100, WM_KEYDOWN, 'A', makeKeyLParam(0x1E, false, false, false), &res); len(got) != 0 {
		t.Fatalf("closed during PeekMessage must not emit, got %+v", got)
	}
}

func TestPendingEventQueueAndLocationsAndGraphemeCount(t *testing.T) {
	var q PendingEventQueue[string]
	t1 := q.AddPending()
	t2 := q.AddPending()
	if got := q.CompletePending(t2, "second"); len(got) != 0 {
		t.Fatalf("should wait for t1, got %v", got)
	}
	if got := q.CompleteMulti([]string{"multi"}); len(got) != 0 {
		t.Fatalf("CompleteMulti should queue behind t1, got %v", got)
	}
	got := q.CompletePending(t1, "first")
	if len(got) != 3 || got[0] != "first" || got[1] != "second" || got[2] != "multi" {
		t.Fatalf("drained = %v", got)
	}
	t3 := q.AddPending()
	t4 := q.AddPending()
	q.CompletePending(t4, "four")
	if drained := q.RemovePending(t3); len(drained) != 1 || drained[0] != "four" {
		t.Fatalf("RemovePending head drain = %v", drained)
	}

	// Incomplete head arm in drainPendingLocked stops without dropping items or panicking.
	t5 := q.AddPending()
	t6 := q.AddPending()
	q.CompletePending(t6, "six")
	q.mu.Lock()
	incompleteOut := q.drainPendingLocked()
	remaining := len(q.pending)
	q.mu.Unlock()
	if len(incompleteOut) != 0 || remaining != 2 {
		t.Fatalf("drainPendingLocked on incomplete head: got out=%v remaining=%d, want empty and 2", incompleteOut, remaining)
	}
	if drained := q.CompletePending(t5, "five"); len(drained) != 2 || drained[0] != "five" || drained[1] != "six" {
		t.Fatalf("after completing head: got %v, want [five six]", drained)
	}

	// Locations.
	fixtures := fiveLayoutFixtures()
	installMultiLayoutStub(t, fixtures, hklUS)
	if getLocation(0x002A, hklUS) != tao.KeyLocationLeft ||
		getLocation(0x0036, hklUS) != tao.KeyLocationRight ||
		getLocation(0xE01C, hklUS) != tao.KeyLocationNumpad ||
		getLocation(0x001C, hklUS) != tao.KeyLocationStandard ||
		getLocation(0xE04B, hklUS) != tao.KeyLocationStandard ||
		getLocation(0x004B, hklUS) != tao.KeyLocationNumpad ||
		getLocation(0x0053, hklUS) != tao.KeyLocationNumpad {
		t.Fatal("getLocation mismatch")
	}
}
