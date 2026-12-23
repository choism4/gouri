// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/keyboard.rs.
//
// Departures for crash/safety:
// - WM_DEADCHAR / WM_SYSDEADCHAR ignores a nil eventInfo instead of panicking
//   via unwrap().
// - createSynthetic returns nil if the layout entry is missing instead of
//   panicking via unwrap().
// - PendingEventQueue.drainPending logs and stops if an incomplete item is
//   encountered instead of panicking.
// - KeyEventBuilder.Close() discards pending partial/queued key state when a
//   window closes mid-sequence so subsequent messages produce nothing.

package windows

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/tao"
)

// ExScancode is an extended scancode (0xE000 OR'd when the extended bit is set).
type ExScancode = uint16

// ProcResultKind matches event_loop::ProcResult.
type ProcResultKind uint8

// ProcResultKind variants.
const (
	ProcResultDefWindowProc ProcResultKind = iota
	ProcResultValue
)

// ProcResult is the window-procedure result updated by KeyEventBuilder.
type ProcResult struct {
	Kind  ProcResultKind
	Value uintptr
}

// KeyEventExtra implements tao.PlatformKeyEventExtra for Windows.
type KeyEventExtra struct {
	TextWithAllMods *string
	KeyWithoutMods  tao.Key
}

// TextWithAllModifiers implements tao.PlatformKeyEventExtra.
func (e KeyEventExtra) TextWithAllModifiers() (string, bool) {
	if e.TextWithAllMods == nil {
		return "", false
	}
	return *e.TextWithAllMods, true
}

// KeyWithoutModifiers implements tao.PlatformKeyEventExtra.
func (e KeyEventExtra) KeyWithoutModifiers() tao.Key {
	return e.KeyWithoutMods
}

// MessageAsKeyEvent pairs a KeyEvent with whether it was synthesized.
type MessageAsKeyEvent struct {
	Event       tao.KeyEvent
	IsSynthetic bool
}

// KeyEventBuilder holds state across multi-message Windows keypress sequences.
type KeyEventBuilder struct {
	mu        sync.Mutex
	eventInfo *partialKeyEventInfo
	pending   PendingEventQueue[MessageAsKeyEvent]
	closed    atomic.Bool
}

// NewKeyEventBuilder constructs an empty KeyEventBuilder (Default::default).
func NewKeyEventBuilder() *KeyEventBuilder {
	return &KeyEventBuilder{}
}

// Close marks the builder's window as closed and discards any in-flight partial
// key event or pending queue items. Safe to call multiple times.
func (b *KeyEventBuilder) Close() {
	if b == nil || b.closed.Swap(true) {
		return
	}
	b.mu.Lock()
	b.eventInfo = nil
	b.mu.Unlock()
	b.pending.clear()
}

// ProcessMessage translates KeyEventBuilder::process_message.
func (b *KeyEventBuilder) ProcessMessage(
	hwnd HWND,
	msgKind uint32,
	wparam uintptr,
	lparam uintptr,
	result *ProcResult,
) []MessageAsKeyEvent {
	if b == nil || b.closed.Load() {
		return nil
	}

	switch msgKind {
	case WM_SETFOCUS:
		kbdState := getAsyncKbdState()
		keyEvents := b.synthesizeKbdState(tao.ElementStatePressed, &kbdState)
		if b.closed.Load() {
			return nil
		}
		return b.pending.CompleteMulti(keyEvents)

	case WM_KILLFOCUS:
		kbdState := getKbdState()
		keyEvents := b.synthesizeKbdState(tao.ElementStateReleased, &kbdState)
		if b.closed.Load() {
			return nil
		}
		return b.pending.CompleteMulti(keyEvents)

	case WM_KEYDOWN, WM_SYSKEYDOWN:
		if msgKind == WM_SYSKEYDOWN && wparam == uintptr(VK_F4) {
			return nil
		}
		pendingToken := b.pending.AddPending()
		if msgKind == WM_SYSKEYDOWN {
			*result = ProcResult{Kind: ProcResultDefWindowProc}
		} else {
			*result = ProcResult{Kind: ProcResultValue, Value: 0}
		}

		nextMsg, hasNext := nextKbdMsg(hwnd)
		if b.closed.Load() {
			return b.pending.RemovePending(pendingToken)
		}

		globalLayoutCacheMu.Lock()
		finished := partialKeyEventInfoFromMessage(wparam, lparam, tao.ElementStatePressed, globalLayoutCache)
		b.mu.Lock()
		b.eventInfo = nil
		if hasNext {
			nextKind := nextMsg.Message
			nextBelongsToThis := nextKind != WM_KEYDOWN && nextKind != WM_SYSKEYDOWN &&
				nextKind != WM_KEYUP && nextKind != WM_SYSKEYUP
			if nextBelongsToThis {
				b.eventInfo = finished
				finished = nil
			} else {
				_, layout := globalLayoutCache.GetCurrentLayout()
				if isCurrentFake(finished, nextMsg, layout) {
					finished = nil
				}
			}
		}
		b.mu.Unlock()
		if finished != nil {
			ev := finished.finalize(globalLayoutCache.Strings)
			globalLayoutCacheMu.Unlock()
			return b.pending.CompletePending(pendingToken, MessageAsKeyEvent{
				Event:       ev,
				IsSynthetic: false,
			})
		}
		globalLayoutCacheMu.Unlock()
		return b.pending.RemovePending(pendingToken)

	case WM_DEADCHAR, WM_SYSDEADCHAR:
		pendingToken := b.pending.AddPending()
		*result = ProcResult{Kind: ProcResultValue, Value: 0}
		b.mu.Lock()
		evInfo := b.eventInfo
		b.eventInfo = nil
		b.mu.Unlock()
		if evInfo == nil {
			// Departure from upstream unwrap(): a stray or post-close dead char
			// must not panic.
			return b.pending.RemovePending(pendingToken)
		}
		globalLayoutCacheMu.Lock()
		ev := evInfo.finalize(globalLayoutCache.Strings)
		globalLayoutCacheMu.Unlock()
		return b.pending.CompletePending(pendingToken, MessageAsKeyEvent{
			Event:       ev,
			IsSynthetic: false,
		})

	case WM_CHAR, WM_SYSCHAR:
		b.mu.Lock()
		if b.eventInfo == nil {
			b.mu.Unlock()
			return nil
		}
		pendingToken := b.pending.AddPending()
		*result = ProcResult{Kind: ProcResultValue, Value: 0}
		isHighSurrogate := wparam >= 0xD800 && wparam <= 0xDBFF
		isLowSurrogate := wparam >= 0xDC00 && wparam <= 0xDFFF
		if isHighSurrogate || isLowSurrogate {
			b.eventInfo.utf16Parts = append(b.eventInfo.utf16Parts, uint16(wparam))
		} else if wparam <= 0x10FFFF && utf8.ValidRune(rune(wparam)) {
			ch := rune(wparam)
			if ch <= 0xFFFF {
				b.eventInfo.utf16Parts = append(b.eventInfo.utf16Parts, uint16(ch))
			} else {
				r1, r2 := utf16.EncodeRune(ch)
				if r1 != unicode.ReplacementChar {
					b.eventInfo.utf16Parts = append(b.eventInfo.utf16Parts, uint16(r1), uint16(r2))
				}
			}
		}
		// Release lock before PeekMessageW (may re-enter).
		b.mu.Unlock()

		nextMsg, hasNext := nextKbdMsg(hwnd)
		if b.closed.Load() {
			return b.pending.RemovePending(pendingToken)
		}
		moreCharComing := hasNext && (nextMsg.Message == WM_CHAR || nextMsg.Message == WM_SYSCHAR)
		if moreCharComing {
			return b.pending.RemovePending(pendingToken)
		}

		b.mu.Lock()
		evInfo := b.eventInfo
		b.eventInfo = nil
		b.mu.Unlock()
		if evInfo == nil {
			slog.Warn("tao: event_info was nil when expected to be present")
			return b.pending.RemovePending(pendingToken)
		}

		globalLayoutCacheMu.Lock()
		kbdState := getKbdState()
		modState := ActiveModifiers(&kbdState)
		_, layout := globalLayoutCache.GetCurrentLayout()
		var ctrlOn bool
		if layout.HasAltGraph {
			altOn := modState.Contains(WinModAlt)
			ctrlOn = !altOn && modState.Contains(WinModControl)
		} else {
			ctrlOn = modState.Contains(WinModControl)
		}

		if !ctrlOn {
			cp := append([]uint16(nil), evInfo.utf16Parts...)
			evInfo.text = partialText{isSystem: true, wide: cp}
		} else {
			modNoCtrl := modState.RemoveOnlyCtrl()
			numLockOn := kbdState[VK_NUMLOCK]&1 != 0
			key := layout.GetKey(modNoCtrl, numLockOn, evInfo.vkey, evInfo.scancode, evInfo.code)
			if s, ok := key.ToText(); ok {
				evInfo.text = partialText{hasText: true, str: s}
			} else {
				evInfo.text = partialText{}
			}
		}
		ev := evInfo.finalize(globalLayoutCache.Strings)
		globalLayoutCacheMu.Unlock()
		return b.pending.CompletePending(pendingToken, MessageAsKeyEvent{
			Event:       ev,
			IsSynthetic: false,
		})

	case WM_KEYUP, WM_SYSKEYUP:
		pendingToken := b.pending.AddPending()
		*result = ProcResult{Kind: ProcResultValue, Value: 0}

		globalLayoutCacheMu.Lock()
		evInfo := partialKeyEventInfoFromMessage(wparam, lparam, tao.ElementStateReleased, globalLayoutCache)
		globalLayoutCacheMu.Unlock()

		// Release layout lock before PeekMessageW to avoid deadlock on re-entry.
		nextMsg, hasNext := nextKbdMsg(hwnd)
		if b.closed.Load() {
			return b.pending.RemovePending(pendingToken)
		}
		if hasNext {
			globalLayoutCacheMu.Lock()
			_, layout := globalLayoutCache.GetCurrentLayout()
			fake := isCurrentFake(evInfo, nextMsg, layout)
			globalLayoutCacheMu.Unlock()
			if fake {
				evInfo = nil
			}
		}
		if evInfo != nil {
			globalLayoutCacheMu.Lock()
			ev := evInfo.finalize(globalLayoutCache.Strings)
			globalLayoutCacheMu.Unlock()
			return b.pending.CompletePending(pendingToken, MessageAsKeyEvent{
				Event:       ev,
				IsSynthetic: false,
			})
		}
		return b.pending.RemovePending(pendingToken)

	default:
		return nil
	}
}

func (b *KeyEventBuilder) synthesizeKbdState(keyState tao.ElementState, kbdState *[256]byte) []MessageAsKeyEvent {
	var keyEvents []MessageAsKeyEvent

	globalLayoutCacheMu.Lock()
	defer globalLayoutCacheMu.Unlock()
	localeID, _ := globalLayoutCache.GetCurrentLayout()

	isKeyPressed := func(vk uint16) bool { return kbdState[vk]&0x80 != 0 }
	capsLockOn := kbdState[VK_CAPITAL]&1 != 0
	numLockOn := kbdState[VK_NUMLOCK]&1 != 0

	if isKeyPressed(VK_CAPITAL) {
		if ev, ok := createSynthetic(VK_CAPITAL, keyState, capsLockOn, numLockOn, localeID, globalLayoutCache); ok {
			keyEvents = append(keyEvents, ev)
		}
	}

	doNonModifier := func() {
		for vk := uint16(0); vk < 256; vk++ {
			switch vk {
			case VK_CONTROL, VK_LCONTROL, VK_RCONTROL,
				VK_SHIFT, VK_LSHIFT, VK_RSHIFT,
				VK_MENU, VK_LMENU, VK_RMENU,
				VK_CAPITAL:
				continue
			}
			if !isKeyPressed(vk) {
				continue
			}
			if ev, ok := createSynthetic(vk, keyState, capsLockOn, numLockOn, localeID, globalLayoutCache); ok {
				keyEvents = append(keyEvents, ev)
			}
		}
	}
	doModifier := func() {
		clearModifierVKs := [6]uint16{
			VK_LCONTROL, VK_LSHIFT, VK_LMENU,
			VK_RCONTROL, VK_RSHIFT, VK_RMENU,
		}
		for _, vk := range clearModifierVKs {
			if isKeyPressed(vk) {
				if ev, ok := createSynthetic(vk, keyState, capsLockOn, numLockOn, localeID, globalLayoutCache); ok {
					keyEvents = append(keyEvents, ev)
				}
			}
		}
	}

	if keyState == tao.ElementStatePressed {
		doNonModifier()
		doModifier()
	} else {
		doModifier()
		doNonModifier()
	}

	return keyEvents
}

func createSynthetic(
	vk uint16,
	keyState tao.ElementState,
	capsLockOn bool,
	numLockOn bool,
	localeID HKL,
	layouts *LayoutCache,
) (MessageAsKeyEvent, bool) {
	scancode := ExScancode(kbdSys.MapVirtualKeyEx(uint32(vk), MAPVK_VK_TO_VSC_EX, localeID))
	if scancode == 0 {
		return MessageAsKeyEvent{}, false
	}
	code := KeyCodeFromScancode(uint32(scancode))
	var mods WindowsModifiers
	if capsLockOn {
		mods = WinModCapsLock
	}
	layout := layouts.Layouts[localeID]
	if layout == nil {
		return MessageAsKeyEvent{}, false
	}
	logicalKey := layout.GetKey(mods, numLockOn, vk, scancode, code)
	keyWithoutMods := layout.GetKey(0, false, vk, scancode, code)
	var text *string
	if keyState == tao.ElementStatePressed {
		if s, ok := logicalKey.ToText(); ok {
			cp := s
			text = &cp
		}
	}

	evInfo := &partialKeyEventInfo{
		vkey:                vk,
		logicalKey:          partialLogicalKey{isThis: true, key: logicalKey},
		keyWithoutModifiers: keyWithoutMods,
		keyState:            keyState,
		scancode:            scancode,
		isRepeat:            false,
		code:                code,
		location:            getLocation(scancode, localeID),
		text:                partialText{hasText: text != nil, str: ptrStr(text)},
	}
	ev := evInfo.finalize(layouts.Strings)
	ev.LogicalKey = logicalKey
	ev.PlatformSpecific = KeyEventExtra{
		TextWithAllMods: text,
		KeyWithoutMods:  keyWithoutMods,
	}
	return MessageAsKeyEvent{Event: ev, IsSynthetic: true}, true
}

func ptrStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

type partialText struct {
	isSystem bool
	wide     []uint16
	hasText  bool
	str      string
}

type partialLogicalKey struct {
	isThis bool
	key    tao.Key
}

type partialKeyEventInfo struct {
	vkey                uint16
	scancode            ExScancode
	keyState            tao.ElementState
	isRepeat            bool
	code                tao.KeyCode
	location            tao.KeyLocation
	logicalKey          partialLogicalKey
	keyWithoutModifiers tao.Key
	utf16Parts          []uint16
	text                partialText
}

func partialKeyEventInfoFromMessage(
	wparam uintptr,
	lparam uintptr,
	state tao.ElementState,
	layouts *LayoutCache,
) *partialKeyEventInfo {
	_, layout := layouts.GetCurrentLayout()
	lp := destructureKeyLParam(lparam)
	vkey := uint16(wparam)
	var scancode ExScancode
	if lp.scancode == 0 {
		scancode = ExScancode(kbdSys.MapVirtualKeyEx(uint32(vkey), MAPVK_VK_TO_VSC_EX, layout.HKL))
	} else {
		scancode = newExScancode(lp.scancode, lp.extended)
	}
	code := KeyCodeFromScancode(uint32(scancode))
	location := getLocation(scancode, layout.HKL)

	kbdState := getKbdState()
	mods := ActiveModifiers(&kbdState)
	modsWithoutCtrl := mods.RemoveOnlyCtrl()
	numLockOn := kbdState[VK_NUMLOCK]&1 != 0

	var codeAsKey tao.Key
	if mods.Contains(WinModControl) {
		switch code.Kind() {
		case tao.KeyCodeKindNumLock:
			codeAsKey = tao.KeyNamed{Key: tao.NamedKeyNumLock}
		case tao.KeyCodeKindPause:
			codeAsKey = tao.KeyNamed{Key: tao.NamedKeyPause}
		}
	}

	preliminaryLogicalKey := layout.GetKey(modsWithoutCtrl, numLockOn, vkey, scancode, code)
	_, keyIsChar := preliminaryLogicalKey.(tao.KeyCharacter)
	isPressed := state == tao.ElementStatePressed

	var logicalKey partialLogicalKey
	switch {
	case codeAsKey != nil:
		logicalKey = partialLogicalKey{isThis: true, key: codeAsKey}
	case isPressed && keyIsChar && !mods.Contains(WinModControl):
		logicalKey = partialLogicalKey{isThis: false, key: preliminaryLogicalKey}
	default:
		logicalKey = partialLogicalKey{isThis: true, key: preliminaryLogicalKey}
	}

	var keyWithoutMods tao.Key
	if codeAsKey != nil {
		keyWithoutMods = codeAsKey
	} else {
		raw := layout.GetKey(0, false, vkey, scancode, code)
		if dead, isDead := raw.(tao.KeyDead); isDead {
			if dead.Char != nil {
				s := getOrInsertStr(layouts.Strings, string(*dead.Char))
				keyWithoutMods = tao.KeyCharacter{Text: s}
			} else {
				keyWithoutMods = tao.KeyUnidentified{Native: tao.NativeKeyCodeUnidentified{}}
			}
		} else {
			keyWithoutMods = raw
		}
	}

	return &partialKeyEventInfo{
		vkey:                vkey,
		scancode:            scancode,
		keyState:            state,
		logicalKey:          logicalKey,
		keyWithoutModifiers: keyWithoutMods,
		isRepeat:            lp.isRepeat,
		code:                code,
		location:            location,
		utf16Parts:          make([]uint16, 0, 8),
		text:                partialText{isSystem: true},
	}
}

func (p *partialKeyEventInfo) finalize(strings map[string]string) tao.KeyEvent {
	var charWithAllMods *string
	if len(p.utf16Parts) > 0 {
		if s, ok := decodeWideStrict(p.utf16Parts); ok {
			interned := getOrInsertStr(strings, s)
			charWithAllMods = &interned
		}
	}

	var text *string
	if p.text.isSystem {
		if len(p.text.wide) > 0 {
			if s, ok := decodeWideStrict(p.text.wide); ok {
				interned := getOrInsertStr(strings, s)
				text = &interned
			}
		}
	} else if p.text.hasText {
		cp := p.text.str
		text = &cp
	}

	var logicalKey tao.Key
	if p.logicalKey.isThis {
		logicalKey = p.logicalKey.key
	} else {
		if text != nil {
			if graphemeCount(*text) > 1 {
				logicalKey = p.logicalKey.key
			} else {
				logicalKey = tao.KeyCharacter{Text: *text}
			}
		} else {
			logicalKey = tao.KeyUnidentified{Native: tao.NativeKeyCodeWindows{Code: p.scancode}}
		}
	}

	return tao.KeyEvent{
		PhysicalKey: p.code,
		LogicalKey:  logicalKey,
		Text:        text,
		Location:    p.location,
		State:       p.keyState,
		Repeat:      p.isRepeat,
		PlatformSpecific: KeyEventExtra{
			TextWithAllMods: charWithAllMods,
			KeyWithoutMods:  p.keyWithoutModifiers,
		},
	}
}

type keyLParam struct {
	scancode uint8
	extended bool
	isRepeat bool
}

func destructureKeyLParam(lparam uintptr) keyLParam {
	previousState := (lparam >> 30) & 0x01
	transitionState := (lparam >> 31) & 0x01
	return keyLParam{
		scancode: uint8((lparam >> 16) & 0xFF),
		extended: ((lparam >> 24) & 0x01) != 0,
		isRepeat: (previousState ^ transitionState) != 0,
	}
}

func newExScancode(scancode uint8, extended bool) ExScancode {
	if extended {
		return uint16(scancode) | 0xE000
	}
	return uint16(scancode)
}

func exScancodeFromLParam(lparam uintptr) ExScancode {
	lp := destructureKeyLParam(lparam)
	return newExScancode(lp.scancode, lp.extended)
}

func getKbdState() [256]byte {
	var state [256]byte
	_ = kbdSys.GetKeyboardState(&state)
	return state
}

func getAsyncKbdState() [256]byte {
	var state [256]byte
	for vk := uint16(0); vk < 256; vk++ {
		asyncState := kbdSys.GetAsyncKeyState(int32(vk))
		if uint16(asyncState)&(1<<15) != 0 {
			state[vk] = 0x80
		}
		if vk == VK_CAPITAL || vk == VK_NUMLOCK || vk == VK_SCROLL {
			toggleState := kbdSys.GetKeyState(int32(vk))
			if toggleState&1 != 0 {
				state[vk] |= 1
			}
		}
	}
	return state
}

func isCurrentFake(currInfo *partialKeyEventInfo, nextMsg MSG, layout *Layout) bool {
	if !currInfo.logicalKey.isThis {
		return false
	}
	named, ok := currInfo.logicalKey.key.(tao.KeyNamed)
	currIsCtrl := ok && named.Key == tao.NamedKeyControl
	if layout.HasAltGraph {
		nextCode := exScancodeFromLParam(nextMsg.LParam)
		if currIsCtrl && nextCode == 0xE038 {
			return true
		}
	}
	return false
}

// PendingMessageToken identifies an in-flight keyboard message across PeekMessageW.
type PendingMessageToken uint32

type pendingMessage[T any] struct {
	token    PendingMessageToken
	complete bool
	msg      T
}

// PendingEventQueue preserves keyboard event order across reentrant PeekMessageW.
type PendingEventQueue[T any] struct {
	mu      sync.Mutex
	pending []pendingMessage[T]
	nextID  atomic.Uint32
}

// AddPending reserves an incomplete slot in the queue.
func (q *PendingEventQueue[T]) AddPending() PendingMessageToken {
	token := q.nextToken()
	q.mu.Lock()
	q.pending = append(q.pending, pendingMessage[T]{token: token})
	q.mu.Unlock()
	return token
}

// CompletePending marks token complete and drains if it is at the front.
func (q *PendingEventQueue[T]) CompletePending(token PendingMessageToken, msg T) []T {
	q.mu.Lock()
	defer q.mu.Unlock()
	targetIsFirst := false
	for i := range q.pending {
		if q.pending[i].token == token {
			q.pending[i].complete = true
			q.pending[i].msg = msg
			if i == 0 {
				targetIsFirst = true
			}
			break
		}
	}
	if targetIsFirst {
		return q.drainPendingLocked()
	}
	return nil
}

// CompleteMulti returns msgs directly when the queue is empty, otherwise appends
// them behind existing incomplete events.
func (q *PendingEventQueue[T]) CompleteMulti(msgs []T) []T {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.pending) == 0 {
		return msgs
	}
	for _, msg := range msgs {
		q.pending = append(q.pending, pendingMessage[T]{
			token:    q.nextToken(),
			complete: true,
			msg:      msg,
		})
	}
	return nil
}

// RemovePending drops token and drains any newly unblocked head entries.
func (q *PendingEventQueue[T]) RemovePending(token PendingMessageToken) []T {
	q.mu.Lock()
	defer q.mu.Unlock()
	wasFirst := len(q.pending) > 0 && q.pending[0].token == token
	out := q.pending[:0]
	for _, item := range q.pending {
		if item.token != token {
			out = append(out, item)
		}
	}
	q.pending = out
	if wasFirst {
		return q.drainPendingLocked()
	}
	return nil
}

func (q *PendingEventQueue[T]) clear() {
	q.mu.Lock()
	q.pending = nil
	q.mu.Unlock()
}

func (q *PendingEventQueue[T]) drainPendingLocked() []T {
	var out []T
	for len(q.pending) > 0 {
		item := q.pending[0]
		if !item.complete {
			slog.Error("tao: found incomplete pending keyboard message when draining")
			break
		}
		out = append(out, item.msg)
		q.pending = q.pending[1:]
	}
	return out
}

func (q *PendingEventQueue[T]) nextToken() PendingMessageToken {
	return PendingMessageToken(q.nextID.Add(1) - 1)
}

func nextKbdMsg(window HWND) (MSG, bool) {
	return kbdSys.PeekKeyMessage(window, WM_KEYFIRST, WM_KEYLAST, PM_NOREMOVE)
}

func getLocation(scancode ExScancode, hkl HKL) tao.KeyLocation {
	const extension ExScancode = 0xE000
	extended := (scancode & extension) == extension
	vkey := uint16(kbdSys.MapVirtualKeyEx(uint32(scancode), MAPVK_VSC_TO_VK_EX, hkl))

	switch vkey {
	case VK_LSHIFT, VK_LCONTROL, VK_LMENU, VK_LWIN:
		return tao.KeyLocationLeft
	case VK_RSHIFT, VK_RCONTROL, VK_RMENU, VK_RWIN:
		return tao.KeyLocationRight
	case VK_RETURN:
		if extended {
			return tao.KeyLocationNumpad
		}
		return tao.KeyLocationStandard
	case VK_INSERT, VK_DELETE, VK_END, VK_DOWN, VK_NEXT, VK_LEFT, VK_CLEAR,
		VK_RIGHT, VK_HOME, VK_UP, VK_PRIOR:
		if extended {
			return tao.KeyLocationStandard
		}
		return tao.KeyLocationNumpad
	case VK_NUMPAD0, VK_NUMPAD1, VK_NUMPAD2, VK_NUMPAD3, VK_NUMPAD4,
		VK_NUMPAD5, VK_NUMPAD6, VK_NUMPAD7, VK_NUMPAD8, VK_NUMPAD9,
		VK_DECIMAL, VK_DIVIDE, VK_MULTIPLY, VK_SUBTRACT, VK_ADD, VK_ABNT_C2:
		return tao.KeyLocationNumpad
	default:
		return tao.KeyLocationStandard
	}
}

// graphemeCount counts extended grapheme clusters (UAX #29 rules GB3..GB13)
// for dead-key fallback detection in PartialKeyEventInfo::finalize.
func graphemeCount(s string) int {
	if s == "" {
		return 0
	}
	runes := []rune(s)
	count := 1
	prev := graphemeClassOf(runes[0])
	riRun := 0
	if prev == gbpRI {
		riRun = 1
	}
	for i := 1; i < len(runes); i++ {
		cur := graphemeClassOf(runes[i])
		if isGraphemeBreak(prev, cur, riRun) {
			count++
		}
		if cur == gbpRI {
			riRun++
		} else {
			riRun = 0
		}
		prev = cur
	}
	return count
}

type gbp uint8

const (
	gbpOther gbp = iota
	gbpCR
	gbpLF
	gbpControl
	gbpExtend
	gbpZWJ
	gbpSpacingMark
	gbpRI
	gbpL
	gbpV
	gbpT
	gbpLV
	gbpLVT
)

func isGraphemeBreak(prev, cur gbp, riRun int) bool {
	if prev == gbpCR && cur == gbpLF {
		return false
	}
	if prev == gbpControl || prev == gbpCR || prev == gbpLF ||
		cur == gbpControl || cur == gbpCR || cur == gbpLF {
		return true
	}
	if prev == gbpL && (cur == gbpL || cur == gbpV || cur == gbpLV || cur == gbpLVT) {
		return false
	}
	if (prev == gbpLV || prev == gbpV) && (cur == gbpV || cur == gbpT) {
		return false
	}
	if (prev == gbpLVT || prev == gbpT) && cur == gbpT {
		return false
	}
	if cur == gbpExtend || cur == gbpZWJ || cur == gbpSpacingMark {
		return false
	}
	if prev == gbpZWJ {
		return false
	}
	if prev == gbpRI && cur == gbpRI && riRun%2 == 1 {
		return false
	}
	return true
}

func graphemeClassOf(r rune) gbp {
	switch {
	case r == '\r':
		return gbpCR
	case r == '\n':
		return gbpLF
	case r == 0x200D:
		return gbpZWJ
	case r < 0x20 || (r >= 0x7F && r <= 0x9F) || unicode.Is(unicode.Cf, r):
		return gbpControl
	case r >= 0x1F1E6 && r <= 0x1F1FF:
		return gbpRI
	case (r >= 0x1100 && r <= 0x115F) || (r >= 0xA960 && r <= 0xA97C):
		return gbpL
	case (r >= 0x1160 && r <= 0x11A7) || (r >= 0xD7B0 && r <= 0xD7C6):
		return gbpV
	case (r >= 0x11A8 && r <= 0x11FF) || (r >= 0xD7CB && r <= 0xD7FB):
		return gbpT
	case r >= 0xAC00 && r <= 0xD7A3:
		if (r-0xAC00)%28 == 0 {
			return gbpLV
		}
		return gbpLVT
	case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r):
		return gbpExtend
	case unicode.Is(unicode.Mc, r):
		return gbpSpacingMark
	default:
		return gbpOther
	}
}
