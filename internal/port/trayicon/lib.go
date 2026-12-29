// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/lib.rs.
//
// Package trayicon translates the platform-independent part of tray-icon 0.25.1:
// identifiers, counter, errors, icon validation, attributes, builder, handle
// lifecycle, geometry/mouse types, event JSON serialization, and the global
// OnceCell event handler vs unbounded channel dispatch. Platform backends live
// in separate slices implementing PlatformBackend and PlatformTrayIcon.

package trayicon

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/serdejson"
)

var defaultCounter = NewCounter()

// Uint128 represents Rust's u128 for TrayIconAttributes.GUID (Windows only).
type Uint128 struct {
	Hi uint64
	Lo uint64
}

// The imported Tauri crate selects its tray-icon behavior. Existing
// projects keep 0.25's image sizing and AppIndicator file handling.
type Version uint8

const (
	Version025 Version = iota
	Version027
)

// TrayIconAttributes mirrors tray_icon::TrayIconAttributes.
type TrayIconAttributes struct {
	Version          Version
	Tooltip          *string
	Menu             muda.ContextMenu
	Icon             *Icon
	NativeIcon       *muda.NativeIconValue
	AutosaveName     *string
	TempDirPath      *string
	IconIsTemplate   bool
	MenuOnLeftClick  bool
	MenuOnRightClick bool
	Title            *string
	GUID             *Uint128
}

// DefaultTrayIconAttributes matches <TrayIconAttributes as Default>::default.
func DefaultTrayIconAttributes() TrayIconAttributes {
	return TrayIconAttributes{
		MenuOnLeftClick:  true,
		MenuOnRightClick: true,
	}
}

// TrayIconBuilder mirrors tray_icon::TrayIconBuilder.
type TrayIconBuilder struct {
	id    TrayIconId
	attrs TrayIconAttributes
}

// NewTrayIconBuilder matches TrayIconBuilder::new (assigns a unique id and default attrs).
func NewTrayIconBuilder() *TrayIconBuilder {
	return &TrayIconBuilder{
		id:    newUniqueTrayIconId(),
		attrs: DefaultTrayIconAttributes(),
	}
}

// DefaultTrayIconBuilder matches <TrayIconBuilder as Default>::default
// (empty TrayIconId and default attrs).
func DefaultTrayIconBuilder() *TrayIconBuilder {
	return &TrayIconBuilder{
		id:    DefaultTrayIconId(),
		attrs: DefaultTrayIconAttributes(),
	}
}

func (b *TrayIconBuilder) WithID(id TrayIconId) *TrayIconBuilder {
	b.id = id
	return b
}

// WithMenu borrows menu until Build is called; closing menu before Build causes
// Build to return an error.
func (b *TrayIconBuilder) WithMenu(menu muda.ContextMenu) *TrayIconBuilder {
	b.attrs.Menu = menu
	return b
}

// WithIcon borrows icon until Build is called; closing icon before Build causes
// Build to return an error.
func (b *TrayIconBuilder) WithIcon(icon Icon) *TrayIconBuilder {
	cp := icon
	b.attrs.Icon = &cp
	b.attrs.NativeIcon = nil
	return b
}

func (b *TrayIconBuilder) WithIconTemplated(icon Icon) *TrayIconBuilder {
	return b.WithIcon(icon).WithIconAsTemplate(true)
}

func (b *TrayIconBuilder) WithNativeIcon(icon muda.NativeIconValue) *TrayIconBuilder {
	b.attrs.NativeIcon = &icon
	b.attrs.Icon = nil
	return b
}

func (b *TrayIconBuilder) WithAutosaveName(name string) *TrayIconBuilder {
	b.attrs.AutosaveName = &name
	return b
}

func (b *TrayIconBuilder) WithTooltip(s string) *TrayIconBuilder {
	cp := s
	b.attrs.Tooltip = &cp
	return b
}

func (b *TrayIconBuilder) WithTitle(title string) *TrayIconBuilder {
	cp := title
	b.attrs.Title = &cp
	return b
}

func (b *TrayIconBuilder) WithTempDirPath(p string) *TrayIconBuilder {
	cp := p
	b.attrs.TempDirPath = &cp
	return b
}

func (b *TrayIconBuilder) WithIconAsTemplate(isTemplate bool) *TrayIconBuilder {
	b.attrs.IconIsTemplate = isTemplate
	return b
}

func (b *TrayIconBuilder) WithMenuOnLeftClick(enable bool) *TrayIconBuilder {
	b.attrs.MenuOnLeftClick = enable
	return b
}

func (b *TrayIconBuilder) WithMenuOnRightClick(enable bool) *TrayIconBuilder {
	b.attrs.MenuOnRightClick = enable
	return b
}

func (b *TrayIconBuilder) WithGUID(guid Uint128) *TrayIconBuilder {
	cp := guid
	b.attrs.GUID = &cp
	return b
}

// ID returns the TrayIconId that will be assigned when Build is called.
func (b *TrayIconBuilder) ID() TrayIconId { return b.id }

// Build creates and registers the TrayIcon using backend.
// It refuses an Icon or ContextMenu handle that was closed after WithIcon / WithMenu.
func (b *TrayIconBuilder) Build(backend PlatformBackend) (*TrayIcon, error) {
	if b.attrs.Icon != nil && b.attrs.Icon.Inner() == nil {
		return nil, errors.New("trayicon: icon passed to WithIcon was closed before Build")
	}
	if b.attrs.Menu != nil {
		cl := b.attrs.Menu.CloneContextMenu()
		if cl == nil {
			return nil, errors.New("trayicon: menu passed to WithMenu was closed before Build")
		}
		cl.Close()
	}
	return NewTrayIconWithID(backend, b.id, b.attrs)
}

type trayIconValue struct {
	platform PlatformTrayIcon
	borrow   platformBorrow
}

// TrayIcon is a reference-counted handle to a system tray icon.
// The underlying PlatformTrayIcon is closed once the last owner closes.
type TrayIcon struct {
	id  TrayIconId
	ref *owner[trayIconValue]
}

// NewTrayIcon mirrors TrayIcon::new (assigns a unique id).
func NewTrayIcon(backend PlatformBackend, attrs TrayIconAttributes) (*TrayIcon, error) {
	return NewTrayIconWithID(backend, newUniqueTrayIconId(), attrs)
}

// NewTrayIconWithID mirrors TrayIcon::with_id.
func NewTrayIconWithID(backend PlatformBackend, id TrayIconId, attrs TrayIconAttributes) (*TrayIcon, error) {
	if backend == nil {
		return nil, fmt.Errorf("trayicon: nil PlatformBackend")
	}
	pt, err := backend.NewTrayIcon(id, attrs)
	if err != nil {
		return nil, err
	}
	if pt == nil {
		return nil, errors.New("trayicon: PlatformBackend.NewTrayIcon returned nil PlatformTrayIcon")
	}
	return &TrayIcon{
		id:  id,
		ref: newOwner(trayIconValue{platform: pt}, func(v *trayIconValue) { v.platform.Close() }),
	}, nil
}

// Clone returns an additional owner sharing the same underlying PlatformTrayIcon,
// or nil if this handle is already closed.
func (t *TrayIcon) Clone() *TrayIcon {
	if t == nil {
		return nil
	}
	c := t.ref.clone()
	if c == nil {
		return nil
	}
	return &TrayIcon{id: t.id, ref: c}
}

// Close releases this owner. When the last owner closes, PlatformTrayIcon.Close runs.
// Inside WithPlatform, WithPlatformMut, ShowMenu, Rect, or any setter, Close waits
// until the call returns; inside SendTrayIconEvent, Close runs immediately.
func (t *TrayIcon) Close() {
	if t == nil {
		return
	}
	t.ref.close()
}

// ID returns the tray icon id (remains readable after Close).
func (t *TrayIcon) ID() TrayIconId {
	if t == nil {
		return TrayIconId{}
	}
	return t.id
}

// WithPlatform performs a shared borrow (RefCell::borrow) of the underlying
// PlatformTrayIcon, keeping it alive until fn returns. Nested shared borrows are
// allowed; returns ErrBusy if a mutable borrow is active, ErrClosed if closed, or
// the error of ThreadChecker on a wrong thread.
func (t *TrayIcon) WithPlatform(fn func(PlatformTrayIcon)) error {
	if t == nil {
		return ErrClosed
	}
	var borrowErr error
	ok := t.ref.with(func(v *trayIconValue) {
		if c, ok := v.platform.(ThreadChecker); ok {
			if borrowErr = c.CheckThread(); borrowErr != nil {
				return
			}
		}
		release, err := v.borrow.borrow()
		if err != nil {
			borrowErr = err
			return
		}
		defer release()
		fn(v.platform)
	})
	if !ok {
		return ErrClosed
	}
	return borrowErr
}

// WithPlatformMut performs an exclusive borrow (RefCell::borrow_mut) of the
// underlying PlatformTrayIcon, keeping it alive until fn returns. Returns
// ErrBusy if any shared or mutable borrow is active, ErrClosed if closed, or
// the error of ThreadChecker on a wrong thread.
func (t *TrayIcon) WithPlatformMut(fn func(PlatformTrayIcon)) error {
	if t == nil {
		return ErrClosed
	}
	var borrowErr error
	ok := t.ref.with(func(v *trayIconValue) {
		if c, ok := v.platform.(ThreadChecker); ok {
			if borrowErr = c.CheckThread(); borrowErr != nil {
				return
			}
		}
		release, err := v.borrow.borrowMut()
		if err != nil {
			borrowErr = err
			return
		}
		defer release()
		fn(v.platform)
	})
	if !ok {
		return ErrClosed
	}
	return borrowErr
}

func (t *TrayIcon) SetIcon(icon *Icon) error {
	var err error
	if berr := t.WithPlatformMut(func(p PlatformTrayIcon) { err = p.SetIcon(icon) }); berr != nil {
		return berr
	}
	return err
}

func (t *TrayIcon) SetMenu(menu muda.ContextMenu) error {
	var err error
	if berr := t.WithPlatformMut(func(p PlatformTrayIcon) { err = p.SetMenu(menu) }); berr != nil {
		return berr
	}
	return err
}

func (t *TrayIcon) SetTooltip(tooltip *string) error {
	var err error
	if berr := t.WithPlatformMut(func(p PlatformTrayIcon) { err = p.SetTooltip(tooltip) }); berr != nil {
		return berr
	}
	return err
}

func (t *TrayIcon) SetTitle(title *string) error {
	return t.WithPlatformMut(func(p PlatformTrayIcon) { p.SetTitle(title) })
}

func (t *TrayIcon) SetVisible(visible bool) error {
	var err error
	if berr := t.WithPlatformMut(func(p PlatformTrayIcon) { err = p.SetVisible(visible) }); berr != nil {
		return berr
	}
	return err
}

func (t *TrayIcon) SetTempDirPath(path *string) error {
	return t.WithPlatformMut(func(p PlatformTrayIcon) { p.SetTempDirPath(path) })
}

// ErrStockIconUnavailable means Windows has no stock equivalent.
var ErrStockIconUnavailable = errors.New("failed to load a Windows stock icon")

func (t *TrayIcon) SetNativeIcon(icon *muda.NativeIconValue) error {
	var err error
	if borrowErr := t.WithPlatformMut(func(p PlatformTrayIcon) { err = p.SetNativeIcon(icon) }); borrowErr != nil {
		return borrowErr
	}
	return err
}

func (t *TrayIcon) SetIconAsTemplate(isTemplate bool) error {
	return t.WithPlatformMut(func(p PlatformTrayIcon) { p.SetIconAsTemplate(isTemplate) })
}

func (t *TrayIcon) SetIconWithAsTemplate(icon *Icon, isTemplate bool) error {
	var err error
	if berr := t.WithPlatformMut(func(p PlatformTrayIcon) { err = p.SetIconWithAsTemplate(icon, isTemplate) }); berr != nil {
		return berr
	}
	return err
}

func (t *TrayIcon) SetShowMenuOnLeftClick(enable bool) error {
	return t.WithPlatformMut(func(p PlatformTrayIcon) { p.SetShowMenuOnLeftClick(enable) })
}

func (t *TrayIcon) SetShowMenuOnRightClick(enable bool) error {
	return t.WithPlatformMut(func(p PlatformTrayIcon) { p.SetShowMenuOnRightClick(enable) })
}

func (t *TrayIcon) ShowMenu() error {
	return t.WithPlatform(func(p PlatformTrayIcon) { p.ShowMenu() })
}

// Rect returns the place of the tray icon. ok is false if it has none, where upstream returns None.
func (t *TrayIcon) Rect() (rect Rect, ok bool, err error) {
	err = t.WithPlatform(func(p PlatformTrayIcon) { rect, ok = p.Rect() })
	return rect, ok, err
}

// IconIsTemplate reads the stored template flag, including while hidden.
func (t *TrayIcon) IconIsTemplate() (v bool, err error) {
	err = t.WithPlatform(func(p PlatformTrayIcon) {
		if m, ok := p.(interface{ IconIsTemplate() bool }); ok {
			v = m.IconIsTemplate()
		}
	})
	return
}

// AppIndicator mirrors TrayIcon::app_indicator (Linux/BSD AppIndicator backend
// only). ok is false when the active backend is not AppIndicator.
func (t *TrayIcon) AppIndicator() (ptr uintptr, ok bool, err error) {
	err = t.WithPlatform(func(p PlatformTrayIcon) {
		if ai, has := p.(interface{ AppIndicator() uintptr }); has {
			ptr = ai.AppIndicator()
			ok = true
		}
	})
	return ptr, ok, err
}

// MouseButtonState mirrors tray_icon::MouseButtonState.
type MouseButtonState int

const (
	MouseButtonStateUp MouseButtonState = iota
	MouseButtonStateDown
)

func (s MouseButtonState) String() string {
	switch s {
	case MouseButtonStateUp:
		return "Up"
	case MouseButtonStateDown:
		return "Down"
	default:
		return fmt.Sprintf("MouseButtonState(%d)", s)
	}
}

func (s MouseButtonState) MarshalJSON() ([]byte, error) {
	switch s {
	case MouseButtonStateUp:
		return []byte(`"Up"`), nil
	case MouseButtonStateDown:
		return []byte(`"Down"`), nil
	default:
		return nil, fmt.Errorf("unknown MouseButtonState: %d", s)
	}
}

func (s *MouseButtonState) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw {
	case "Up":
		*s = MouseButtonStateUp
	case "Down":
		*s = MouseButtonStateDown
	default:
		return fmt.Errorf("unknown variant %q, expected `Up` or `Down`", raw)
	}
	return nil
}

// MouseButton mirrors tray_icon::MouseButton.
type MouseButton int

const (
	MouseButtonLeft MouseButton = iota
	MouseButtonRight
	MouseButtonMiddle
)

func (b MouseButton) String() string {
	switch b {
	case MouseButtonLeft:
		return "Left"
	case MouseButtonRight:
		return "Right"
	case MouseButtonMiddle:
		return "Middle"
	default:
		return fmt.Sprintf("MouseButton(%d)", b)
	}
}

func (b MouseButton) MarshalJSON() ([]byte, error) {
	switch b {
	case MouseButtonLeft:
		return []byte(`"Left"`), nil
	case MouseButtonRight:
		return []byte(`"Right"`), nil
	case MouseButtonMiddle:
		return []byte(`"Middle"`), nil
	default:
		return nil, fmt.Errorf("unknown MouseButton: %d", b)
	}
}

func (b *MouseButton) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw {
	case "Left":
		*b = MouseButtonLeft
	case "Right":
		*b = MouseButtonRight
	case "Middle":
		*b = MouseButtonMiddle
	default:
		return fmt.Errorf("unknown variant %q, expected `Left`, `Right`, or `Middle`", raw)
	}
	return nil
}

type jsonPhysicalSize struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

type jsonPhysicalPositionF64 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Rect mirrors tray_icon::Rect using dpi.PhysicalSize and dpi.PhysicalPositionF64.
type Rect struct {
	Size     dpi.PhysicalSize
	Position dpi.PhysicalPositionF64
}

// DefaultRect mirrors <Rect as Default>::default.
func DefaultRect() Rect { return Rect{} }

func (r Rect) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Size     jsonPhysicalSize        `json:"size"`
		Position jsonPhysicalPositionF64 `json:"position"`
	}{
		Size:     jsonPhysicalSize{Width: r.Size.Width, Height: r.Size.Height},
		Position: jsonPhysicalPositionF64{X: r.Position.X, Y: r.Position.Y},
	})
}

// Keep ordered members until the field type consumes them. In particular,
// nested geometry must still see duplicate members when decoding an event.
func decodeRequiredField[T any](m map[string]any, name string) (T, error) {
	var v T
	if m[name] == nil {
		return v, fmt.Errorf("invalid type: null for field %q", name)
	}
	raw, err := serdejson.Marshal(m[name])
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return v, fmt.Errorf("invalid field %q: %w", name, err)
	}
	return v, nil
}

func (s *jsonPhysicalSize) UnmarshalJSON(data []byte) error {
	m, err := serdejson.DecodeStruct(data, serdejson.Field{Name: "width"}, serdejson.Field{Name: "height"})
	if err != nil {
		return err
	}
	w, err := decodeRequiredField[uint32](m, "width")
	if err != nil {
		return err
	}
	h, err := decodeRequiredField[uint32](m, "height")
	if err != nil {
		return err
	}
	s.Width = w
	s.Height = h
	return nil
}

func (p *jsonPhysicalPositionF64) UnmarshalJSON(data []byte) error {
	m, err := serdejson.DecodeStruct(data, serdejson.Field{Name: "x"}, serdejson.Field{Name: "y"})
	if err != nil {
		return err
	}
	x, err := decodeRequiredField[float64](m, "x")
	if err != nil {
		return err
	}
	y, err := decodeRequiredField[float64](m, "y")
	if err != nil {
		return err
	}
	p.X = x
	p.Y = y
	return nil
}

func (r *Rect) UnmarshalJSON(data []byte) error {
	m, err := serdejson.DecodeStruct(data, serdejson.Field{Name: "size"}, serdejson.Field{Name: "position"})
	if err != nil {
		return err
	}
	sz, err := decodeRequiredField[jsonPhysicalSize](m, "size")
	if err != nil {
		return err
	}
	pos, err := decodeRequiredField[jsonPhysicalPositionF64](m, "position")
	if err != nil {
		return err
	}
	r.Size = dpi.PhysicalSize{Width: sz.Width, Height: sz.Height}
	r.Position = dpi.PhysicalPositionF64{X: pos.X, Y: pos.Y}
	return nil
}

// TrayIconEventKind identifies the serde "type" tag of TrayIconEvent.
type TrayIconEventKind string

const (
	TrayIconEventClick       TrayIconEventKind = "Click"
	TrayIconEventDoubleClick TrayIconEventKind = "DoubleClick"
	TrayIconEventEnter       TrayIconEventKind = "Enter"
	TrayIconEventMove        TrayIconEventKind = "Move"
	TrayIconEventLeave       TrayIconEventKind = "Leave"
)

// TrayIconEvent mirrors tray_icon::TrayIconEvent.
// Serializes with serde's internally tagged representation (`"type"`), and
// camelCase `"buttonState"` on Click.
type TrayIconEvent struct {
	Kind        TrayIconEventKind
	Id          TrayIconId
	Position    dpi.PhysicalPositionF64
	Rect        Rect
	Button      MouseButton
	ButtonState MouseButtonState
}

// ID returns the TrayIconId which triggered this event (TrayIconEvent::id).
func (e TrayIconEvent) ID() TrayIconId {
	switch e.Kind {
	case TrayIconEventClick, TrayIconEventDoubleClick, TrayIconEventEnter, TrayIconEventMove, TrayIconEventLeave:
		return e.Id
	default:
		return e.Id
	}
}

func (e TrayIconEvent) MarshalJSON() ([]byte, error) {
	pos := jsonPhysicalPositionF64{X: e.Position.X, Y: e.Position.Y}
	switch e.Kind {
	case TrayIconEventClick:
		return json.Marshal(struct {
			Type        TrayIconEventKind       `json:"type"`
			ID          TrayIconId              `json:"id"`
			Position    jsonPhysicalPositionF64 `json:"position"`
			Rect        Rect                    `json:"rect"`
			Button      MouseButton             `json:"button"`
			ButtonState MouseButtonState        `json:"buttonState"`
		}{
			Type:        e.Kind,
			ID:          e.Id,
			Position:    pos,
			Rect:        e.Rect,
			Button:      e.Button,
			ButtonState: e.ButtonState,
		})
	case TrayIconEventDoubleClick:
		return json.Marshal(struct {
			Type     TrayIconEventKind       `json:"type"`
			ID       TrayIconId              `json:"id"`
			Position jsonPhysicalPositionF64 `json:"position"`
			Rect     Rect                    `json:"rect"`
			Button   MouseButton             `json:"button"`
		}{
			Type:     e.Kind,
			ID:       e.Id,
			Position: pos,
			Rect:     e.Rect,
			Button:   e.Button,
		})
	case TrayIconEventEnter, TrayIconEventMove, TrayIconEventLeave:
		return json.Marshal(struct {
			Type     TrayIconEventKind       `json:"type"`
			ID       TrayIconId              `json:"id"`
			Position jsonPhysicalPositionF64 `json:"position"`
			Rect     Rect                    `json:"rect"`
		}{
			Type:     e.Kind,
			ID:       e.Id,
			Position: pos,
			Rect:     e.Rect,
		})
	default:
		return nil, fmt.Errorf("unknown TrayIconEvent kind: %q", e.Kind)
	}
}

func (e *TrayIconEvent) UnmarshalJSON(data []byte) error {
	tree, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	common := []serdejson.Field{{Name: "id"}, {Name: "position"}, {Name: "rect"}}
	tag, m, err := serdejson.Tagged(tree, "type", map[string][]serdejson.Field{
		"Click":       append(common, serdejson.Field{Name: "button"}, serdejson.Field{Name: "buttonState"}),
		"DoubleClick": append(common, serdejson.Field{Name: "button"}),
		"Enter":       common, "Move": common, "Leave": common,
	})
	if err != nil {
		return err
	}
	typ := TrayIconEventKind(tag)
	id, err := decodeRequiredField[TrayIconId](m, "id")
	if err != nil {
		return err
	}
	pos, err := decodeRequiredField[jsonPhysicalPositionF64](m, "position")
	if err != nil {
		return err
	}
	rect, err := decodeRequiredField[Rect](m, "rect")
	if err != nil {
		return err
	}
	out := TrayIconEvent{
		Kind:     typ,
		Id:       id,
		Position: dpi.PhysicalPositionF64{X: pos.X, Y: pos.Y},
		Rect:     rect,
	}
	switch typ {
	case TrayIconEventClick:
		btn, err := decodeRequiredField[MouseButton](m, "button")
		if err != nil {
			return err
		}
		st, err := decodeRequiredField[MouseButtonState](m, "buttonState")
		if err != nil {
			return err
		}
		out.Button = btn
		out.ButtonState = st
	case TrayIconEventDoubleClick:
		btn, err := decodeRequiredField[MouseButton](m, "button")
		if err != nil {
			return err
		}
		out.Button = btn
	case TrayIconEventEnter, TrayIconEventMove, TrayIconEventLeave:
		// No extra fields.
	default:
		return fmt.Errorf("unknown TrayIconEvent type %q", typ)
	}
	*e = out
	return nil
}

// TrayIconEventHandler is the callback registered via SetTrayIconEventHandler.
type TrayIconEventHandler func(event TrayIconEvent)

// EventReceiver is the receiving end of an unbounded FIFO channel
// (matching crossbeam_channel::unbounded and internal/port/muda.EventReceiver).
type EventReceiver struct {
	mu    sync.Mutex
	queue []TrayIconEvent
	ready chan struct{}
}

func newEventReceiver() *EventReceiver {
	return &EventReceiver{ready: make(chan struct{}, 1)}
}

func (r *EventReceiver) send(event TrayIconEvent) {
	r.mu.Lock()
	r.queue = append(r.queue, event)
	r.mu.Unlock()
	r.signal()
}

func (r *EventReceiver) signal() {
	select {
	case r.ready <- struct{}{}:
	default:
	}
}

// TryRecv returns the next event, or false if none is queued.
func (r *EventReceiver) TryRecv() (TrayIconEvent, bool) {
	r.mu.Lock()
	if len(r.queue) == 0 {
		r.mu.Unlock()
		return TrayIconEvent{}, false
	}
	event := r.queue[0]
	r.queue[0] = TrayIconEvent{}
	r.queue = r.queue[1:]
	more := len(r.queue) > 0
	if !more {
		r.queue = nil
	}
	r.mu.Unlock()
	if more {
		r.signal()
	}
	return event, true
}

// Recv blocks until the next event arrives.
func (r *EventReceiver) Recv() TrayIconEvent {
	for {
		if event, ok := r.TryRecv(); ok {
			return event
		}
		<-r.ready
	}
}

// Ready delivers a signal when events may be waiting; drain with TryRecv.
func (r *EventReceiver) Ready() <-chan struct{} { return r.ready }

// Len returns the number of queued events.
func (r *EventReceiver) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.queue)
}

// eventHub mirrors TRAY_CHANNEL + TRAY_EVENT_HANDLER (OnceCell<Option<Handler>>).
// First call of setHandler OR first send without a handler settles the slot forever.
type eventHub struct {
	channel *EventReceiver
	mu      sync.Mutex
	init    bool
	handler TrayIconEventHandler
}

func newEventHub() *eventHub {
	return &eventHub{channel: newEventReceiver()}
}

func (h *eventHub) receiver() *EventReceiver { return h.channel }

func (h *eventHub) setHandler(handler TrayIconEventHandler) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.init {
		h.init = true
		h.handler = handler
	}
}

func (h *eventHub) send(event TrayIconEvent) {
	h.mu.Lock()
	h.init = true
	handler := h.handler
	h.mu.Unlock()
	if handler != nil {
		handler(event)
		return
	}
	h.channel.send(event)
}

var defaultEventHub = newEventHub()

// TrayIconEventReceiver returns the process-wide receiver (TrayIconEvent::receiver).
// It receives no events if SetTrayIconEventHandler was called first with a non-nil handler.
func TrayIconEventReceiver() *EventReceiver { return defaultEventHub.receiver() }

// SetTrayIconEventHandler sets the process-wide handler (TrayIconEvent::set_event_handler).
// Mirrors OnceCell: only the first call counts (including nil, which locks the channel mode).
func SetTrayIconEventHandler(handler TrayIconEventHandler) {
	defaultEventHub.setHandler(handler)
}

// SendTrayIconEvent dispatches event to the registered handler if any, or to the
// unbounded channel otherwise (TrayIconEvent::send). No lock is held while the handler runs.
//
// Reentrancy: SendTrayIconEvent does not hold a TrayIcon owner reference, so Close
// called inside the handler runs PlatformTrayIcon.Close before the handler returns
// (matching upstream macOS on_tray_click). Backends must retain any native objects
// they still need until their native callback returns.
func SendTrayIconEvent(event TrayIconEvent) {
	defaultEventHub.send(event)
}
