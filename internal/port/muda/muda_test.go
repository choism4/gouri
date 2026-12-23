// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package muda

import (
	"bytes"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

// --- Recording fake backend ---

type callRec struct {
	op   string
	arg1 any
	arg2 any
}

type fakeMenu struct {
	calls        []callRec
	attachErr    error
	destroyOrder []string
	closed       atomic.Int64
	mu           sync.Mutex
}

func (m *fakeMenu) rec(op string, a1, a2 any) {
	m.mu.Lock()
	m.calls = append(m.calls, callRec{op: op, arg1: a1, arg2: a2})
	m.mu.Unlock()
}

func (m *fakeMenu) Attach(item MenuItemKind, op AddOp) error {
	m.rec("Attach", item.ID().String(), op)
	return m.attachErr
}
func (m *fakeMenu) RemoveAt(pos int, item MenuItemKind) {
	m.rec("RemoveAt", pos, item.ID().String())
}
func (m *fakeMenu) Destroy(children []MenuItemKind) {
	ids := make([]string, len(children))
	for i, c := range children {
		ids[i] = c.ID().String()
	}
	m.mu.Lock()
	m.destroyOrder = ids
	m.mu.Unlock()
	m.rec("Destroy", ids, nil)
}
func (m *fakeMenu) Close() {
	m.closed.Add(1)
	m.rec("Close", nil, nil)
}

type fakeMenuItem struct {
	action     MenuItemAction
	calls      []callRec
	accelErr   error
	attachErr  error
	textOver   *string
	enOver     *bool
	chkOver    *bool
	closed     atomic.Int64
	lastIcon   *IconType
	dispatched []bool
	mu         sync.Mutex
}

func (i *fakeMenuItem) rec(op string, a1, a2 any) {
	i.mu.Lock()
	i.calls = append(i.calls, callRec{op: op, arg1: a1, arg2: a2})
	i.mu.Unlock()
}

func (i *fakeMenuItem) Text() (string, bool) {
	if i.textOver != nil {
		return *i.textOver, true
	}
	return "", false
}
func (i *fakeMenuItem) SetText(text string, acc *MenuAccelerator) {
	i.rec("SetText", text, acc)
}
func (i *fakeMenuItem) SetStyledText(text string, parts []StyledTextPart, acc *MenuAccelerator) {
	i.rec("SetStyledText", text, parts)
}
func (i *fakeMenuItem) IsEnabled() (bool, bool) {
	if i.enOver != nil {
		return *i.enOver, true
	}
	return false, false
}
func (i *fakeMenuItem) SetEnabled(enabled bool) { i.rec("SetEnabled", enabled, nil) }
func (i *fakeMenuItem) SetAccelerator(text string, acc *MenuAccelerator) error {
	i.rec("SetAccelerator", text, acc)
	return i.accelErr
}
func (i *fakeMenuItem) IsChecked() (bool, bool) {
	if i.chkOver != nil {
		return *i.chkOver, true
	}
	return false, false
}
func (i *fakeMenuItem) SetChecked(checked bool) {
	i.mu.Lock()
	i.dispatched = append(i.dispatched, checked)
	i.mu.Unlock()
	i.rec("SetChecked", checked, nil)
}
func (i *fakeMenuItem) SetIcon(icon *IconType) {
	i.mu.Lock()
	i.lastIcon = icon.Clone()
	i.mu.Unlock()
	i.rec("SetIcon", icon, nil)
}
func (i *fakeMenuItem) Attach(item MenuItemKind, op AddOp) error {
	i.rec("Attach", item.ID().String(), op)
	return i.attachErr
}
func (i *fakeMenuItem) RemoveAt(pos int, item MenuItemKind) {
	i.rec("RemoveAt", pos, item.ID().String())
}
func (i *fakeMenuItem) Destroy(children []MenuItemKind) {
	ids := make([]string, len(children))
	for idx, c := range children {
		ids[idx] = c.ID().String()
	}
	i.rec("Destroy", ids, nil)
}
func (i *fakeMenuItem) Close() {
	i.closed.Add(1)
	i.rec("Close", nil, nil)
}

type fakePlatformIcon struct {
	label  string
	closed atomic.Int64
}

func (f *fakePlatformIcon) String() string { return f.label }
func (f *fakePlatformIcon) Close()         { f.closed.Add(1) }

type fakeIconBackend struct {
	mutate bool
	err    BadIcon
	last   *fakePlatformIcon
}

func (b *fakeIconBackend) IconFromRGBA(rgba []byte, w, h uint32) (PlatformIcon, BadIcon) {
	if b.err != nil {
		return nil, b.err
	}
	if b.mutate && len(rgba) >= 4 {
		rgba[0], rgba[2] = rgba[2], rgba[0]
	}
	ic := &fakePlatformIcon{label: "fake"}
	b.last = ic
	return ic, nil
}

type fakeBackend struct {
	appName      string
	hasAppName   bool
	dispatchFn   func(func())
	menus        []*fakeMenu
	items        []*fakeMenuItem
	submenus     []*fakeMenuItem
	nextAccelErr error
}

func (b *fakeBackend) NewMenu() PlatformMenu {
	m := &fakeMenu{}
	b.menus = append(b.menus, m)
	return m
}
func (b *fakeBackend) NewMenuItem(a MenuItemAction) PlatformMenuItem {
	i := &fakeMenuItem{action: a, accelErr: b.nextAccelErr}
	b.items = append(b.items, i)
	return i
}
func (b *fakeBackend) NewSubmenu(a MenuItemAction) PlatformMenuItem {
	i := &fakeMenuItem{action: a}
	b.submenus = append(b.submenus, i)
	return i
}
func (b *fakeBackend) AppName() (string, bool) { return b.appName, b.hasAppName }
func (b *fakeBackend) DispatchOnMainThread(fn func()) {
	if b.dispatchFn != nil {
		b.dispatchFn(fn)
		return
	}
	fn()
}

// --- Upstream unit tests carried over ---

func TestMenuIdEqAndOrder(t *testing.T) {
	// menu_id::tests::is_eq
	id := NewMenuId("123")
	if !id.Equal(NewMenuId("123")) || id.Equal(NewMenuId("456")) {
		t.Fatal("MenuId.Equal mismatch")
	}
	if DefaultMenuId().String() != "" {
		t.Fatal("DefaultMenuId must be empty")
	}
	if NewMenuId("a").Compare(NewMenuId("b")) >= 0 || NewMenuId("b").Compare(NewMenuId("b")) != 0 {
		t.Fatal("MenuId.Compare mismatch")
	}
}

func TestStateCellClonesAndWeakHandles(t *testing.T) {
	// state_cell::tests::clones_and_weak_handles_share_state
	cell := NewStateCell(1)
	cloned := cell.Clone()
	weak := cell.Downgrade()
	if !cell.PtrEq(cloned) {
		t.Fatal("cloned StateCell must share pointer identity")
	}
	if cell.PtrEq(NewStateCell(1)) {
		t.Fatal("distinct StateCells must not share pointer identity")
	}
	cell.Mut(func(v *int) { *v = 42 })
	var got int
	cloned.Read(func(v *int) { got = *v })
	if got != 42 {
		t.Fatalf("cloned read = %d, want 42", got)
	}
	upgraded, ok := weak.Upgrade()
	if !ok {
		t.Fatal("weak.Upgrade failed")
	}
	upgraded.Read(func(v *int) { got = *v })
	if got != 42 {
		t.Fatalf("weak read = %d, want 42", got)
	}
	var zeroWeak WeakStateCell[int]
	if _, ok := zeroWeak.Upgrade(); ok {
		t.Fatal("zero WeakStateCell must not upgrade")
	}
}

func TestItemsIDsAndIntoID(t *testing.T) {
	// items::tests::it_returns_same_id + test_convert_from_id_and_into_id
	b := &fakeBackend{}
	m := NewMenuWithID(b, NewMenuId("m1"))
	defer m.Close()
	if m.ID().String() != "m1" {
		t.Fatalf("menu id = %q", m.ID())
	}
	it := NewMenuItemWithID(b, NewMenuId("i1"), "Item", true, nil)
	if it.ID().String() != "i1" {
		t.Fatalf("item id = %q", it.ID())
	}
	gotID := it.IntoID()
	if gotID.String() != "i1" {
		t.Fatalf("IntoID = %q", gotID)
	}
	if b.items[0].closed.Load() != 1 {
		t.Fatalf("IntoID should close sole handle, closed=%d", b.items[0].closed.Load())
	}
	// Auto-generated IDs are unique.
	a := NewMenuItem(b, "A", true, nil)
	c := NewMenuItem(b, "C", true, nil)
	defer a.Close()
	defer c.Close()
	if a.ID().Equal(c.ID()) {
		t.Fatal("auto-generated IDs collided")
	}
}

func TestAboutMetadataFullVersionAndCopy(t *testing.T) {
	// predefined::tests::test_about_metadata
	if _, ok := (AboutMetadata{}).FullVersion(); ok {
		t.Fatal("empty AboutMetadata should have no full version")
	}
	v := "Version: 1.inner"
	sv := "Universal"
	if got, ok := (AboutMetadata{Version: &v}).FullVersion(); !ok || got != v {
		t.Fatalf("FullVersion = (%q, %v), want %q", got, ok, v)
	}
	if got, ok := (AboutMetadata{Version: &v, ShortVersion: &sv}).FullVersion(); !ok || got != "Version: 1.inner (Universal)" {
		t.Fatalf("FullVersion = (%q, %v)", got, ok)
	}

	// Builder copies slices & pointers and retains icon clone.
	rawIc := &fakePlatformIcon{label: "about"}
	ic := NewIcon(rawIc, nil)
	authors := []string{"Alice"}
	name := "Orig"
	meta := NewAboutMetadataBuilder().
		Name(&name).
		Version(&v).
		ShortVersion(&sv).
		Authors(authors).
		Icon(&ic).
		Build()
	name = "Mutated"
	authors[0] = "Bob"
	ic.Close()
	if *meta.Name != "Orig" || meta.Authors[0] != "Alice" {
		t.Fatalf("AboutMetadataBuilder did not copy inputs: %+v", meta)
	}
	if rawIc.closed.Load() != 0 {
		t.Fatal("closing caller icon released AboutMetadata icon clone")
	}
	meta.Icon.Close()
	if rawIc.closed.Load() != 1 {
		t.Fatalf("expected about icon closed once, got %d", rawIc.closed.Load())
	}
}

// --- Icon ownership (PR #143 3 cases + muda-specific checks) ---

func TestIconValidationAndOwnership(t *testing.T) {
	if PixelSize != 4 {
		t.Fatalf("PixelSize = %d, want 4", PixelSize)
	}
	// muda checks len%4 BEFORE dimensions, and allows 0x0 with empty slice!
	if _, err := NewRgbaIconFromRGBA(nil, 0, 0); err != nil {
		t.Fatalf("muda allows 0x0 with empty slice, got %v", err)
	}
	if _, err := NewRgbaIconFromRGBA([]byte{1, 2, 3}, 0, 0); err == nil {
		t.Fatal("expected ByteCountNotDivisibleBy4 for 3 bytes on 0x0")
	} else if want := "The length of the `rgba` argument (3) isn't divisible by 4, making it impossible to interpret as 32bpp RGBA pixels."; err.Error() != want {
		t.Fatalf("err = %q, want %q", err.Error(), want)
	}
	if _, err := NewRgbaIconFromRGBA(make([]byte, 8), 2, 2); err == nil {
		t.Fatal("expected DimensionsVsPixelCount")
	}
	base := errors.New("boom")
	osErr := BadIconOsError{Err: base}
	if !errors.Is(osErr, base) {
		t.Fatal("BadIconOsError.Unwrap failed")
	}
	// IconFromRGBA copies caller slice.
	caller := []byte{1, 2, 3, 4}
	ib := &fakeIconBackend{mutate: true}
	ic, err := IconFromRGBA(ib, caller, 1, 1)
	if err != nil {
		t.Fatalf("IconFromRGBA: %v", err)
	}
	if !bytes.Equal(caller, []byte{1, 2, 3, 4}) {
		t.Fatalf("caller slice mutated: %v", caller)
	}
	// Plain copy close does not steal Clone's ref.
	plain := ic
	keep := ic.Clone()
	ic.Close()
	plain.Close()
	if ib.last.closed.Load() != 0 {
		t.Fatal("plain copy close freed live clone")
	}
	// Clone of closed plain copy while another clone is alive returns zero and does not leak.
	if stale := plain.Clone(); stale != (Icon{}) {
		t.Fatalf("Clone of closed handle returned non-zero: %+v", stale)
	}
	keep.Close()
	if ib.last.closed.Load() != 1 {
		t.Fatalf("expected closed once, got %d", ib.last.closed.Load())
	}
	// Clone after final Close returns zero and does not double-free.
	if dead := keep.Clone(); dead != (Icon{}) {
		t.Fatal("Clone after final Close must return zero Icon")
	}
	// Nil/zero checks.
	if got := NewIcon(nil, nil); got != (Icon{}) {
		t.Fatal("NewIcon(nil) must return zero Icon")
	}
	var zero Icon
	if zero.Clone() != (Icon{}) {
		t.Fatal("zero Icon.Clone must return zero Icon")
	}
	zero.Close()
	var nilPtr *Icon
	nilPtr.Close()
	// Concurrent Close on same handle while Clone alive.
	for iter := 0; iter < 100; iter++ {
		raw := &fakePlatformIcon{label: "race"}
		h := NewIcon(raw, nil)
		k := h.Clone()
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			hc := h
			wg.Add(1)
			go func() {
				defer wg.Done()
				hc.Close()
			}()
		}
		wg.Wait()
		if raw.closed.Load() != 0 {
			t.Fatalf("iter %d: concurrent close stole ref", iter)
		}
		k.Close()
		if raw.closed.Load() != 1 {
			t.Fatalf("iter %d: expected close once, got %d", iter, raw.closed.Load())
		}
	}
}

// --- Full NativeIcon.FreedesktopName table ---

func TestNativeIconFreedesktopNames(t *testing.T) {
	cases := []struct {
		n    NativeIconValue
		win  bool
		want string
	}{
		{NativeIconFromKind(NativeIconAdd), false, "list-add-symbolic"},
		{NativeIconFromKind(NativeIconAdvanced), false, "preferences-system-symbolic"},
		{NativeIconFromKind(NativeIconBluetooth), false, "bluetooth-symbolic"},
		{NativeIconFromKind(NativeIconBookmarks), false, "user-bookmarks-symbolic"},
		{NativeIconFromKind(NativeIconCaution), false, "dialog-warning-symbolic"},
		{NativeIconFromKind(NativeIconColorPanel), false, "applications-graphics-symbolic"},
		{NativeIconFromKind(NativeIconColumnView), false, "view-list-symbolic"},
		{NativeIconFromKind(NativeIconComputer), false, "computer-symbolic"},
		{NativeIconFromKind(NativeIconEnterFullScreen), false, "view-fullscreen-symbolic"},
		{NativeIconFromKind(NativeIconEveryone), false, "system-users-symbolic"},
		{NativeIconFromKind(NativeIconExitFullScreen), false, "view-restore-symbolic"},
		{NativeIconFromKind(NativeIconFlowView), false, "view-grid-symbolic"},
		{NativeIconFromKind(NativeIconFolder), false, "folder-symbolic"},
		{NativeIconFromKind(NativeIconFolderBurnable), false, "media-optical-symbolic"},
		{NativeIconFromKind(NativeIconFolderSmart), false, "folder-saved-search-symbolic"},
		{NativeIconFromKind(NativeIconFollowLinkFreestanding), false, "insert-link-symbolic"},
		{NativeIconFromKind(NativeIconFontPanel), false, "preferences-desktop-font-symbolic"},
		{NativeIconFromKind(NativeIconGoLeft), false, "go-previous-symbolic"},
		{NativeIconFromKind(NativeIconGoRight), false, "go-next-symbolic"},
		{NativeIconFromKind(NativeIconHome), false, "user-home-symbolic"},
		{NativeIconFromKind(NativeIconIChatTheater), false, "camera-video-symbolic"},
		{NativeIconFromKind(NativeIconIconView), false, "view-grid-symbolic"},
		{NativeIconFromKind(NativeIconInfo), false, "dialog-information-symbolic"},
		{NativeIconFromKind(NativeIconInvalidDataFreestanding), false, "dialog-error-symbolic"},
		{NativeIconFromKind(NativeIconLeftFacingTriangle), false, "pan-start-symbolic"},
		{NativeIconFromKind(NativeIconListView), false, "view-list-symbolic"},
		{NativeIconFromKind(NativeIconLockLocked), false, "changes-prevent-symbolic"},
		{NativeIconFromKind(NativeIconLockUnlocked), false, "changes-allow-symbolic"},
		{NativeIconFromKind(NativeIconMenuMixedState), false, "list-remove-symbolic"},
		{NativeIconFromKind(NativeIconMenuOnState), false, "object-select-symbolic"},
		{NativeIconFromKind(NativeIconMobileMe), false, "network-server-symbolic"},
		{NativeIconFromKind(NativeIconMultipleDocuments), false, "edit-copy-symbolic"},
		{NativeIconFromKind(NativeIconNetwork), false, "network-workgroup-symbolic"},
		{NativeIconFromKind(NativeIconPath), false, "document-open-recent-symbolic"},
		{NativeIconFromKind(NativeIconPreferencesGeneral), false, "preferences-system-symbolic"},
		{NativeIconFromKind(NativeIconQuickLook), false, "document-preview-symbolic"},
		{NativeIconFromKind(NativeIconRefreshFreestanding), false, "view-refresh-symbolic"},
		{NativeIconFromKind(NativeIconRefresh), false, "view-refresh-symbolic"},
		{NativeIconFromKind(NativeIconRemove), false, "list-remove-symbolic"},
		{NativeIconFromKind(NativeIconRevealFreestanding), false, "folder-open-symbolic"},
		{NativeIconFromKind(NativeIconRightFacingTriangle), false, "pan-end-symbolic"},
		{NativeIconFromKind(NativeIconShare), false, "emblem-shared-symbolic"},
		{NativeIconFromKind(NativeIconSlideshow), false, "view-presentation-symbolic"},
		{NativeIconFromKind(NativeIconSmartBadge), false, "emblem-favorite-symbolic"},
		{NativeIconFromKind(NativeIconStatusAvailable), false, "user-available-symbolic"},
		{NativeIconFromKind(NativeIconStatusNone), false, "user-offline-symbolic"},
		{NativeIconFromKind(NativeIconStatusPartiallyAvailable), false, "user-idle-symbolic"},
		{NativeIconFromKind(NativeIconStatusUnavailable), false, "user-busy-symbolic"},
		{NativeIconFromKind(NativeIconStopProgressFreestanding), false, "process-stop-symbolic"},
		{NativeIconFromKind(NativeIconStopProgress), false, "process-stop-symbolic"},
		{NativeIconFromKind(NativeIconTrashEmpty), false, "user-trash-symbolic"},
		{NativeIconFromKind(NativeIconTrashFull), false, "user-trash-full-symbolic"},
		{NativeIconFromKind(NativeIconUser), false, "avatar-default-symbolic"},
		{NativeIconFromKind(NativeIconUserAccounts), false, "system-users-symbolic"},
		{NativeIconFromKind(NativeIconUserGroup), false, "system-users-symbolic"},
		{NativeIconFromKind(NativeIconUserGuest), false, "avatar-default-symbolic"},
		{NativeIconFromName("custom-sym"), false, "custom-sym"},
		{NativeIconFromID(42), true, "unknown"},
	}
	for _, tc := range cases {
		if got := tc.n.FreedesktopName(tc.win); got != tc.want {
			t.Errorf("FreedesktopName(%+v, win=%v) = %q, want %q", tc.n, tc.win, got, tc.want)
		}
	}
}

// --- Shared handles, Menu.Remove back-to-front, Submenu cycles, ContextMenu quirks ---

func TestSharedItemAcrossMenusAndRemoval(t *testing.T) {
	b := &fakeBackend{}
	m1 := NewMenu(b)
	m2 := NewMenu(b)
	item := NewMenuItemWithID(b, NewMenuId("shared"), "Shared", true, nil)
	other := NewMenuItemWithID(b, NewMenuId("other"), "Other", true, nil)

	// Append same item twice in m1 and once in m2.
	if err := m1.AppendItems([]IsMenuItem{item, other, item}); err != nil {
		t.Fatal(err)
	}
	if err := m2.Append(item); err != nil {
		t.Fatal(err)
	}
	item.Close()
	other.Close()

	// Closing m1 must destroy m1's children in order and leave shared alive in m2.
	m1.Close()
	if !reflect.DeepEqual(b.menus[0].destroyOrder, []string{"shared", "other", "shared"}) {
		t.Fatalf("m1 destroyOrder = %v", b.menus[0].destroyOrder)
	}
	if b.items[0].closed.Load() != 0 {
		t.Fatal("shared item closed while still owned by m2")
	}
	if b.items[1].closed.Load() != 1 {
		t.Fatal("other item should have closed with m1")
	}

	// Remove back-to-front on duplicates.
	m3 := NewMenu(b)
	dup := NewMenuItemWithID(b, NewMenuId("d"), "Dup", true, nil)
	keep := NewMenuItemWithID(b, NewMenuId("k"), "Keep", true, nil)
	_ = m3.AppendItems([]IsMenuItem{dup, keep, dup})
	if err := m3.Remove(dup); err != nil {
		t.Fatalf("Remove dup: %v", err)
	}
	var rmPositions []int
	for _, c := range b.menus[2].calls {
		if c.op == "RemoveAt" {
			rmPositions = append(rmPositions, c.arg1.(int))
		}
	}
	if !reflect.DeepEqual(rmPositions, []int{2, 0}) {
		t.Fatalf("RemoveAt positions = %v, want [2 0]", rmPositions)
	}
	if err := m3.Remove(dup); !errors.Is(err, ErrNotAChildOfThisMenu) {
		t.Fatalf("second Remove err = %v, want ErrNotAChildOfThisMenu", err)
	}
	dup.Close()
	keep.Close()
	m3.Close()

	// Clone on a closed Menu while another clone is alive returns nil and does not leak.
	mLive := NewMenu(b)
	mLiveClone := mLive.Clone()
	mLive.Close()
	if mLive.Clone() != nil {
		t.Fatal("Clone on closed Menu while clone is alive must return nil")
	}
	mLiveClone.Close()
	if b.menus[3].closed.Load() != 1 {
		t.Fatalf("expected mLive closed once, got %d", b.menus[3].closed.Load())
	}

	// Closing m2 releases final shared reference.
	m2.Close()
	if b.items[0].closed.Load() != 1 {
		t.Fatalf("expected shared item closed once after m2.Close, got %d", b.items[0].closed.Load())
	}
	// Double-close on Menu is a no-op; Clone after Close returns nil.
	m2.Close()
	if b.menus[1].closed.Load() != 1 {
		t.Fatalf("double-close ran platform Close twice: %d", b.menus[1].closed.Load())
	}
	if m2.Clone() != nil {
		t.Fatal("Clone after Close on Menu must return nil")
	}
}

func TestSubmenuCycleDetectionAndContextMenuQuirk(t *testing.T) {
	b := &fakeBackend{}
	a := NewSubmenuWithID(b, NewMenuId("a"), "A", true)
	sub := NewSubmenuWithID(b, NewMenuId("b"), "B", true)
	c := NewSubmenuWithID(b, NewMenuId("c"), "C", true)
	defer a.Close()
	defer sub.Close()
	defer c.Close()

	// Self-cycle.
	if err := a.Append(a); !errors.Is(err, ErrWouldCreateCycle) {
		t.Fatalf("self-cycle err = %v, want ErrWouldCreateCycle", err)
	}
	// Transitive cycle: a -> b -> c -> a.
	if err := a.Append(sub); err != nil {
		t.Fatal(err)
	}
	if err := sub.Append(c); err != nil {
		t.Fatal(err)
	}
	if err := c.Append(a); !errors.Is(err, ErrWouldCreateCycle) {
		t.Fatalf("transitive cycle err = %v, want ErrWouldCreateCycle", err)
	}

	// ContextMenu quirk matching muda 0.20.0 src/context_menu.rs:151:
	// AsSubmenuUnchecked calls AsMenu() and reports "Not a Submenu".
	menu := NewMenu(b)
	defer menu.Close()
	if got, err := ContextMenuAsSubmenuUnchecked(menu); err != nil || got != menu {
		t.Fatalf("ContextMenuAsSubmenuUnchecked(menu) = (%v, %v), want (menu, nil)", got, err)
	}
	if _, err := ContextMenuAsSubmenuUnchecked(a); err == nil || err.Error() != "Not a Submenu" {
		t.Fatalf("ContextMenuAsSubmenuUnchecked(submenu) err = %v, want Not a Submenu", err)
	}
	if _, err := ContextMenuAsMenuUnchecked(a); err == nil || err.Error() != "Not a Menu" {
		t.Fatalf("ContextMenuAsMenuUnchecked(submenu) err = %v, want Not a Menu", err)
	}
}

// --- Builders (Rule B: Build returns item directly and ignores SetAccelerator error) ---

func TestBuildersAndRuleB(t *testing.T) {
	b := &fakeBackend{nextAccelErr: errors.New("platform accel unsupported")}
	rawIc := &fakePlatformIcon{label: "bi"}
	ic := NewIcon(rawIc, nil)
	defer ic.Close()

	// MenuItemBuilder ignores SetAccelerator error (matching upstream `let _ =`).
	mb, err := NewMenuItemBuilder().
		ID(NewMenuId("m")).
		Text("Plain").
		Enabled(false).
		AcceleratorString(TargetOSMacOS, "CmdOrCtrl+S")
	if err != nil {
		t.Fatalf("AcceleratorString: %v", err)
	}
	parts := []StyledTextPart{{Text: "Foo ", Style: TextStyleDefault}, {Text: "Bar", Style: TextStyleSecondary}}
	item := mb.StyledText(parts).Build(b)
	defer item.Close()
	parts[0].Text = "MUTATED"
	if item.Text() != "Foo Bar" || item.IsEnabled() {
		t.Fatalf("MenuItemBuilder result: text=%q enabled=%v", item.Text(), item.IsEnabled())
	}

	// CheckMenuItemBuilder.
	chk := NewCheckMenuItemBuilder().Text("Chk").Checked(true).Build(b)
	defer chk.Close()
	if !chk.IsChecked() || !chk.IsEnabled() {
		t.Fatalf("CheckMenuItemBuilder result: checked=%v enabled=%v", chk.IsChecked(), chk.IsEnabled())
	}

	// IconMenuItemBuilder mutual exclusion: NativeIcon overrides Icon and closes builder's clone.
	nv := NativeIconFromKind(NativeIconAdd)
	ib := NewIconMenuItemBuilder().Text("Ic").Icon(&ic).NativeIcon(&nv)
	ico := ib.Build(b)
	defer ico.Close()
	ib.Close()
	if rawIc.closed.Load() != 0 {
		t.Fatal("caller still holds ic")
	}
	var iconState *IconType
	ico.state.Read(func(s *IconMenuItemState) { iconState = s.Icon })
	if iconState == nil || iconState.Native == nil || iconState.Custom != nil {
		t.Fatalf("NativeIcon should override Icon, got %+v", iconState)
	}

	// SubmenuBuilder.String omits items/icon (matches Rust Debug).
	sb := NewSubmenuBuilder().Text("File").Enabled(false).Icon(ic)
	defer sb.Close()
	if got := sb.String(); got != `SubmenuBuilder { text: "File", enabled: false }` {
		t.Fatalf("SubmenuBuilder.String = %q", got)
	}
}

// --- PredefinedMenuItem tables ---

func TestPredefinedTables(t *testing.T) {
	app := "Foo & Bar"
	if got := (PredefinedMenuItemType{Kind: PredefinedAbout}).DefaultText(TargetOSMacOS, &app); got != "About Foo && Bar" {
		t.Fatalf("macOS About escaped = %q, want %q", got, "About Foo && Bar")
	}
	if got := (PredefinedMenuItemType{Kind: PredefinedQuit}).DefaultText(TargetOSWindows, &app); got != "&Exit" {
		t.Fatalf("windows Quit = %q, want &Exit", got)
	}
	if got := (PredefinedMenuItemType{Kind: PredefinedCloseWindow}).DefaultText(TargetOSWindows, &app); got != "Close" {
		t.Fatalf("windows CloseWindow = %q, want Close", got)
	}
	if got := (PredefinedMenuItemType{Kind: PredefinedMaximize}).DefaultText(TargetOSMacOS, &app); got != "Zoom" {
		t.Fatalf("macOS Maximize = %q, want Zoom", got)
	}
	if got := (PredefinedMenuItemType{Kind: PredefinedMaximize}).DefaultText(TargetOSLinux, &app); got != "Ma&ximize" {
		t.Fatalf("linux Maximize = %q, want Ma&ximize", got)
	}
	// SectionHeader supported on macOS, disabled everywhere.
	sh := PredefinedMenuItemType{Kind: PredefinedSectionHeader}
	if !sh.IsSupported(TargetOSMacOS, 0) || sh.IsEnabled(TargetOSMacOS, 0) {
		t.Fatal("SectionHeader must be supported on macOS but disabled")
	}
	if sh.IsSupported(TargetOSWindows, 0) || sh.IsSupported(TargetOSLinux, 3) || sh.IsSupported(TargetOSLinux, 4) {
		t.Fatal("SectionHeader must be unsupported outside macOS")
	}
	// Linux no-GTK supports only Separator.
	for k := PredefinedSeparator; k <= PredefinedEmojiAndSymbols; k++ {
		want := k == PredefinedSeparator
		if got := (PredefinedMenuItemType{Kind: k}).IsSupported(TargetOSLinux, 0); got != want {
			t.Errorf("Linux no-GTK kind %d supported=%v, want %v", k, got, want)
		}
	}
}

// --- Snapshot & MenuChangeEvent ---

func TestSnapshotLiveProjectionAndCheckActivate(t *testing.T) {
	SetSnapshotChangeNotify(true)
	defer SetSnapshotChangeNotify(false)

	var dispatched []func()
	b := &fakeBackend{dispatchFn: func(fn func()) { dispatched = append(dispatched, fn) }}

	menu := NewMenu(b)
	defer menu.Close()
	chk := NewCheckMenuItemWithID(b, NewMenuId("chk"), "Check", true, false, nil)
	sep := NewSeparator(b, TargetOSMacOS, 0)
	_ = menu.AppendItems([]IsMenuItem{chk, sep})

	snap := menu.SnapshotHandle()
	items := snap.Items()
	if len(items) != 2 {
		t.Fatalf("snapshot items len = %d, want 2", len(items))
	}
	chkSnap, ok := items[0].(CheckMenuItemSnapshot)
	if !ok {
		t.Fatalf("items[0] = %T, want CheckMenuItemSnapshot", items[0])
	}
	sepSnap, ok := items[1].(PredefinedMenuItemSnapshot)
	if !ok || !sepSnap.IsSeparator() {
		t.Fatalf("items[1] = %#v, want separator", items[1])
	}

	// Drain any prior change event.
	select {
	case <-MenuChangeEventReceiver():
	default:
	}
	chkSnap.Activate()
	if !chkSnap.IsChecked() {
		t.Fatal("Activate should toggle checked state immediately")
	}
	select {
	case <-MenuChangeEventReceiver():
	default:
		t.Fatal("expected MenuChangeEvent after StateCell.Mut")
	}
	// Run dispatched callback and verify platform SetChecked(true).
	if len(dispatched) != 1 {
		t.Fatalf("expected 1 dispatched callback, got %d", len(dispatched))
	}
	dispatched[0]()
	if !reflect.DeepEqual(b.items[0].dispatched, []bool{true}) {
		t.Fatalf("platform SetChecked calls = %v, want [true]", b.items[0].dispatched)
	}
	// Activating after final Close must not touch platform SetChecked.
	chkSnap.Activate()
	chk.Close()
	// Remove from menu so final ref closes.
	if rm, ok := menu.RemoveAt(0); ok {
		rm.Close()
	}
	dispatched[1]()
	if len(b.items[0].dispatched) != 1 {
		t.Fatalf("dispatched SetChecked ran after final Close: %v", b.items[0].dispatched)
	}
	// Drain emitted MenuEvent(s).
	var ids []string
	for {
		select {
		case ev := <-MenuEventReceiver():
			ids = append(ids, ev.ID().String())
		default:
			goto done
		}
	}
done:
	if !reflect.DeepEqual(ids, []string{"chk", "chk"}) {
		t.Fatalf("menu events = %v, want [chk chk]", ids)
	}
}
