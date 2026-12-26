// Package tray implements Gouri's system tray (status bar / notification area)
// plugin with Tauri v2 compatible APIs, Zero-Cgo macOS/Windows/Linux backends,
// and plugin:tray|* IPC commands.
package tray

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

const (
	// PluginName is the identifier of the tray plugin.
	PluginName = "tray"

	// EventTrayEvent is emitted onto core.App whenever the tray icon receives user interaction.
	EventTrayEvent = "tauri://tray-event"

	// Standard Tauri v2 tray IPC commands.
	CmdNew               = "plugin:tray|new"
	CmdSetIcon           = "plugin:tray|set_icon"
	CmdSetTooltip        = "plugin:tray|set_tooltip"
	CmdSetTitle          = "plugin:tray|set_title"
	CmdSetMenu           = "plugin:tray|set_menu"
	CmdSetVisible        = "plugin:tray|set_visible"
	CmdSetIconAsTemplate = "plugin:tray|set_icon_as_template"
	CmdGetByID           = "plugin:tray|get_by_id"
	CmdRemoveByID        = "plugin:tray|remove_by_id"
	// CmdSetShowMenuOnLeftClick toggles whether a left click opens the tray menu.
	CmdSetShowMenuOnLeftClick = "plugin:tray|set_show_menu_on_left_click"
)

// EventType describes the kind of tray icon interaction.
type EventType string

const (
	EventClick       EventType = "Click"
	EventDoubleClick EventType = "DoubleClick"
	EventEnter       EventType = "Enter"
	EventMove        EventType = "Move"
	EventLeave       EventType = "Leave"
)

// Position is a physical screen position (top-left origin), as in Tauri's TrayIconEvent.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Size is a physical size.
type Size struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Rect is the physical screen rectangle of the tray icon.
type Rect struct {
	Position Position `json:"position"`
	Size     Size     `json:"size"`
}

// Event describes a tray icon interaction payload emitted as tauri://tray-event.
// Position is the cursor position and Rect the icon bounds, both in physical pixels
// with a top-left screen origin; they are omitted when the backend cannot provide them.
type Event struct {
	ID          string    `json:"id"`
	Type        EventType `json:"type"`
	Button      string    `json:"button,omitempty"`
	ButtonState string    `json:"buttonState,omitempty"`
	Position    *Position `json:"position,omitempty"`
	Rect        *Rect     `json:"rect,omitempty"`
}

// ClickHandler is invoked when the user clicks the tray icon.
type ClickHandler func(ev Event)

// MenuItemClickHandler is invoked when a menu item attached to the tray icon is clicked.
type MenuItemClickHandler func(ev menu.Event)

// Options configures a newly created TrayIcon.
type Options struct {
	ID              string
	Title           string
	Tooltip         string
	Icon            []byte
	IconAsTemplate  bool
	Menu            *menu.Menu
	MenuOnLeftClick *bool
	Visible         *bool
	Backend         Backend
}

// Backend abstracts OS-native system tray status icon creation and mutation.
type Backend interface {
	Create(icon *TrayIcon) (uintptr, error)
	SetTitle(handle uintptr, title string) error
	SetTooltip(handle uintptr, tooltip string) error
	SetIcon(handle uintptr, pngBytes []byte, template bool) error
	SetIconAsTemplate(handle uintptr, template bool) error
	SetMenu(handle uintptr, m *menu.Menu) error
	SetVisible(handle uintptr, visible bool) error
	Remove(handle uintptr) error
}

// leftClickBackend is a Backend that opens the menu itself. The others ask ShowMenuOnLeftClick at each click.
type leftClickBackend interface {
	SetShowMenuOnLeftClick(handle uintptr, enable bool) error
}

var nextTrayRID atomic.Uint64

// TrayIcon represents an active OS system tray / menu bar status icon.
type TrayIcon struct {
	mu              sync.RWMutex
	rid             uint64
	id              string
	title           string
	tooltip         string
	iconBytes       []byte
	iconAsTemplate  bool
	menuMu          sync.Mutex
	menuOnOwner     bool
	menu            *menu.Menu
	forwarder       *atomic.Pointer[TrayIcon]
	menuOnLeftClick bool
	visible         bool
	removed         bool
	backend         Backend
	handle          uintptr

	clickHandlers    []ClickHandler
	eventHandlers    []func(Event)
	menuItemHandlers []MenuItemClickHandler
	onEmit           func(Event)

	// queue holds native events not yet delivered; queueRunning is set while one
	// goroutine drains it, so handlers see events one at a time in arrival order.
	queueMu      sync.Mutex
	queue        []Event
	queueRunning bool
}

// New creates and registers a new native TrayIcon configured with opts.
// On macOS 26, make the icon once the application is up to reduce the chance of losing the first click.
func New(opts Options) (*TrayIcon, error) {
	rid := nextTrayRID.Add(1)
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = "tray-" + strconv.FormatUint(rid, 10)
	}
	b := opts.Backend
	if b == nil {
		b = defaultBackend()
	}
	visible := true
	if opts.Visible != nil {
		visible = *opts.Visible
	}
	menuOnLeft := true
	if opts.MenuOnLeftClick != nil {
		menuOnLeft = *opts.MenuOnLeftClick
	}

	t := &TrayIcon{
		rid:             rid,
		id:              id,
		title:           opts.Title,
		tooltip:         opts.Tooltip,
		iconBytes:       append([]byte(nil), opts.Icon...),
		iconAsTemplate:  opts.IconAsTemplate,
		menu:            opts.Menu,
		menuOnLeftClick: menuOnLeft,
		visible:         visible,
		backend:         b,
	}

	h, err := b.Create(t)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	t.handle = h
	t.attachMenuForwarder(opts.Menu)
	t.mu.Unlock()
	return t, nil
}

// ID returns the tray icon string identifier.
func (t *TrayIcon) ID() string { return t.id }

// RID returns the unique numeric resource identifier for IPC calls.
func (t *TrayIcon) RID() uint64 { return t.rid }

// Title returns the current tray title.
func (t *TrayIcon) Title() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.title
}

// SetTitle updates the tray icon title (displayed next to the icon on macOS).
func (t *TrayIcon) SetTitle(title string) error {
	t.mu.Lock()
	if t.removed {
		t.mu.Unlock()
		return fmt.Errorf("%s: tray icon %q has been removed", plugin.ErrCodeNotFound, t.id)
	}
	t.title = title
	h, b := t.handle, t.backend
	t.mu.Unlock()
	if b != nil {
		return b.SetTitle(h, title)
	}
	return nil
}

// Tooltip returns the current tray tooltip text.
func (t *TrayIcon) Tooltip() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.tooltip
}

// SetTooltip updates the hover tooltip text.
func (t *TrayIcon) SetTooltip(tooltip string) error {
	t.mu.Lock()
	if t.removed {
		t.mu.Unlock()
		return fmt.Errorf("%s: tray icon %q has been removed", plugin.ErrCodeNotFound, t.id)
	}
	t.tooltip = tooltip
	h, b := t.handle, t.backend
	t.mu.Unlock()
	if b != nil {
		return b.SetTooltip(h, tooltip)
	}
	return nil
}

// Icon returns a copy of the configured icon bytes.
func (t *TrayIcon) Icon() []byte {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return append([]byte(nil), t.iconBytes...)
}

// SetIcon updates the tray icon image from PNG (or OS-supported image) bytes.
func (t *TrayIcon) SetIcon(pngBytes []byte) error {
	t.mu.Lock()
	if t.removed {
		t.mu.Unlock()
		return fmt.Errorf("%s: tray icon %q has been removed", plugin.ErrCodeNotFound, t.id)
	}
	t.iconBytes = append([]byte(nil), pngBytes...)
	tmpl := t.iconAsTemplate
	h, b := t.handle, t.backend
	t.mu.Unlock()
	if b != nil {
		return b.SetIcon(h, pngBytes, tmpl)
	}
	return nil
}

// ShowMenuOnLeftClick reports whether a left click opens the attached menu
// (a right click always does).
func (t *TrayIcon) ShowMenuOnLeftClick() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.menuOnLeftClick
}

// SetShowMenuOnLeftClick configures whether a left click opens the attached menu.
func (t *TrayIcon) SetShowMenuOnLeftClick(enable bool) error {
	t.mu.Lock()
	if t.removed {
		t.mu.Unlock()
		return fmt.Errorf("%s: tray icon %q has been removed", plugin.ErrCodeNotFound, t.id)
	}
	t.menuOnLeftClick = enable
	h, b := t.handle, t.backend
	t.mu.Unlock()
	if b, ok := b.(leftClickBackend); ok {
		return b.SetShowMenuOnLeftClick(h, enable)
	}
	return nil
}

// IsIconAsTemplate reports whether the macOS template image flag is set.
func (t *TrayIcon) IsIconAsTemplate() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.iconAsTemplate
}

// SetIconAsTemplate configures whether macOS renders the icon as a monochrome template image.
func (t *TrayIcon) SetIconAsTemplate(template bool) error {
	t.mu.Lock()
	if t.removed {
		t.mu.Unlock()
		return fmt.Errorf("%s: tray icon %q has been removed", plugin.ErrCodeNotFound, t.id)
	}
	t.iconAsTemplate = template
	h, b := t.handle, t.backend
	t.mu.Unlock()
	if b != nil {
		return b.SetIconAsTemplate(h, template)
	}
	return nil
}

// Menu returns the currently attached menu, if any.
func (t *TrayIcon) Menu() *menu.Menu {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.menu
}

// SetMenu attaches (or clears, when m is nil) a native menu on the tray icon.
func (t *TrayIcon) SetMenu(m *menu.Menu) error {
	// The port publishes the menu on the owner thread. Other backends need
	// installation and publication to run together here.
	if !t.menuOnOwner {
		t.menuMu.Lock()
		defer t.menuMu.Unlock()
	}
	t.mu.RLock()
	if t.removed {
		t.mu.RUnlock()
		return fmt.Errorf("%s: tray icon %q has been removed", plugin.ErrCodeNotFound, t.id)
	}
	h, b := t.handle, t.backend
	t.mu.RUnlock()

	if b != nil {
		if err := b.SetMenu(h, m); err != nil {
			return err
		}
	}
	if !t.menuOnOwner {
		t.menuInstalled(m)
	}
	return nil
}

func (t *TrayIcon) menuInstalled(m *menu.Menu) {
	t.mu.Lock()
	if !t.removed && t.menu != m {
		t.menu = m
		t.attachMenuForwarder(m)
	}
	t.mu.Unlock()
}

// IsVisible reports whether the tray icon is currently visible.
func (t *TrayIcon) IsVisible() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.visible && !t.removed
}

// SetVisible shows or hides the tray icon.
func (t *TrayIcon) SetVisible(visible bool) error {
	t.mu.Lock()
	if t.removed {
		t.mu.Unlock()
		return fmt.Errorf("%s: tray icon %q has been removed", plugin.ErrCodeNotFound, t.id)
	}
	t.visible = visible
	h, b := t.handle, t.backend
	t.mu.Unlock()
	if b != nil {
		return b.SetVisible(h, visible)
	}
	return nil
}

// Remove destroys and removes the tray icon from the OS status bar.
func (t *TrayIcon) Remove() error {
	t.mu.Lock()
	if t.removed {
		t.mu.Unlock()
		return nil
	}
	t.removed = true
	t.attachMenuForwarder(nil)
	t.visible = false
	h, b := t.handle, t.backend
	t.handle = 0
	t.mu.Unlock()
	if b != nil {
		return b.Remove(h)
	}
	return nil
}

// OnEvent registers a callback for every tray icon event (Click, DoubleClick, Enter,
// Move, Leave), like Tauri's on_tray_icon_event.
func (t *TrayIcon) OnEvent(cb func(ev Event)) {
	if cb == nil {
		return
	}
	t.mu.Lock()
	t.eventHandlers = append(t.eventHandlers, cb)
	t.mu.Unlock()
}

// OnClick registers a callback invoked when the tray icon is clicked or double-clicked.
// Pointer events (Enter, Move, Leave) go only to OnEvent handlers and IPC listeners.
func (t *TrayIcon) OnClick(cb ClickHandler) {
	if cb == nil {
		return
	}
	t.mu.Lock()
	t.clickHandlers = append(t.clickHandlers, cb)
	t.mu.Unlock()
}

// OnMenuItemClick registers a callback invoked when an item in the tray's menu is clicked.
func (t *TrayIcon) OnMenuItemClick(cb MenuItemClickHandler) {
	if cb == nil {
		return
	}
	t.mu.Lock()
	t.menuItemHandlers = append(t.menuItemHandlers, cb)
	t.mu.Unlock()
}

// DispatchClick dispatches a tray click event to Go OnClick handlers and IPC listeners.
func (t *TrayIcon) DispatchClick(button, buttonState string) {
	t.dispatchClickAt(button, buttonState, nil, nil)
}

func (t *TrayIcon) dispatchClickAt(button, buttonState string, pos *Position, rect *Rect) {
	t.dispatchEvent(t.clickEvent(button, buttonState, pos, rect))
}

// clickEvent builds a Click event at pos within the icon rect.
func (t *TrayIcon) clickEvent(button, buttonState string, pos *Position, rect *Rect) Event {
	return Event{ID: t.id, Type: EventClick, Button: button, ButtonState: buttonState, Position: pos, Rect: rect}
}

// pointerEvent builds an Enter, Move or Leave event (Tauri's TrayIconEvent variants
// that carry no button).
func (t *TrayIcon) pointerEvent(kind EventType, pos *Position, rect *Rect) Event {
	return Event{ID: t.id, Type: kind, Position: pos, Rect: rect}
}

// enqueueEvent hands a native event to the handlers without blocking the caller (the
// main thread). Events are delivered one at a time in the order they were enqueued.
func (t *TrayIcon) enqueueEvent(ev Event) {
	t.queueMu.Lock()
	t.queue = append(t.queue, ev)
	if t.queueRunning {
		t.queueMu.Unlock()
		return
	}
	t.queueRunning = true
	t.queueMu.Unlock()
	go func() {
		for {
			t.queueMu.Lock()
			if len(t.queue) == 0 {
				t.queueRunning = false
				t.queueMu.Unlock()
				return
			}
			next := t.queue[0]
			t.queue = t.queue[1:]
			t.queueMu.Unlock()
			t.dispatchEvent(next)
		}
	}()
}

func (t *TrayIcon) dispatchEvent(ev Event) {
	t.mu.RLock()
	var clicks []ClickHandler
	if ev.Type == EventClick || ev.Type == EventDoubleClick {
		clicks = append(clicks, t.clickHandlers...)
	}
	all := append(([]func(Event))(nil), t.eventHandlers...)
	onEmit := t.onEmit
	t.mu.RUnlock()

	for _, h := range clicks {
		func() {
			defer func() { _ = recover() }()
			h(ev)
		}()
	}
	for _, h := range all {
		func() {
			defer func() { _ = recover() }()
			h(ev)
		}()
	}
	if onEmit != nil {
		onEmit(ev)
	}
}

// Called with t.mu held. OnEvent keeps the callback for the life of the menu.
// Let it hold the icon only while this attachment is current.
func (t *TrayIcon) attachMenuForwarder(m *menu.Menu) {
	if t.forwarder != nil {
		t.forwarder.Store(nil)
		t.forwarder = nil
	}
	if m == nil {
		return
	}
	link := new(atomic.Pointer[TrayIcon])
	link.Store(t)
	t.forwarder = link
	m.OnEvent(func(ev menu.Event) {
		t := link.Load()
		if t == nil {
			return
		}
		t.mu.RLock()
		if t.forwarder != link {
			t.mu.RUnlock()
			return
		}
		handlers := append([]MenuItemClickHandler(nil), t.menuItemHandlers...)
		t.mu.RUnlock()
		for _, h := range handlers {
			func(fn MenuItemClickHandler) {
				defer func() { _ = recover() }()
				fn(ev)
			}(h)
		}
	})
}

// Option configures a tray Plugin.
type Option func(*Plugin)

// WithBackend injects a custom Backend (useful for tests).
func WithBackend(backend Backend) Option {
	return func(p *Plugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// WithMenuPlugin links a *menu.Plugin so plugin:tray|set_menu can resolve menus created via plugin:menu|new.
func WithMenuPlugin(mp *menu.Plugin) Option {
	return func(p *Plugin) {
		p.menuPlugin = mp
	}
}

// Plugin manages TrayIcon instances and exposes plugin:tray|* IPC commands.
type Plugin struct {
	mu         sync.RWMutex
	app        core.App
	backend    Backend
	menuPlugin *menu.Plugin
	byRID      map[uint64]*TrayIcon
	byID       map[string]*TrayIcon
}

// NewPlugin creates a new tray Plugin configured with opts.
func NewPlugin(opts ...Option) *Plugin {
	p := &Plugin{
		backend: defaultBackend(),
		byRID:   make(map[uint64]*TrayIcon),
		byID:    make(map[string]*TrayIcon),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns "tray".
func (p *Plugin) Name() string {
	return PluginName
}

// Register attaches app and binds all plugin:tray|* IPC commands.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:tray|* IPC commands onto r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return p.registerOn(r)
}

// SetApp attaches a core.App used to emit EventTrayEvent ("tauri://tray-event").
func (p *Plugin) SetApp(app core.App) {
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
}

// GetByID returns the managed TrayIcon with id, if present.
func (p *Plugin) GetByID(id string) (*TrayIcon, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	t, ok := p.byID[id]
	return t, ok
}

// RemoveByID removes and destroys the managed TrayIcon with id.
func (p *Plugin) RemoveByID(id string) error {
	p.mu.Lock()
	t, ok := p.byID[id]
	if ok {
		delete(p.byID, id)
		delete(p.byRID, t.RID())
	}
	p.mu.Unlock()
	if !ok {
		return fmt.Errorf("%s: tray icon %q not found", plugin.ErrCodeNotFound, id)
	}
	return t.Remove()
}

func (p *Plugin) registerOn(b plugin.CommandBinder) error {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdNew, p.handleNew)
	b.Bind(CmdSetIcon, p.handleSetIcon)
	b.Bind(CmdSetTooltip, p.handleSetTooltip)
	b.Bind(CmdSetTitle, p.handleSetTitle)
	b.Bind(CmdSetMenu, p.handleSetMenu)
	b.Bind(CmdSetVisible, p.handleSetVisible)
	b.Bind(CmdSetIconAsTemplate, p.handleSetIconAsTemplate)
	b.Bind(CmdGetByID, p.handleGetByID)
	b.Bind(CmdRemoveByID, p.handleRemoveByID)
	b.Bind(CmdSetShowMenuOnLeftClick, p.handleSetShowMenuOnLeftClick)
	return nil
}

func (p *Plugin) emitTrayEvent(ev Event) {
	p.mu.RLock()
	app := p.app
	p.mu.RUnlock()
	if app != nil {
		_ = app.Emit(EventTrayEvent, ev)
	}
}

func (p *Plugin) lookupTray(rid uint64, id string) (*TrayIcon, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if rid != 0 {
		if t, ok := p.byRID[rid]; ok {
			return t, nil
		}
	}
	if id != "" {
		if t, ok := p.byID[id]; ok {
			return t, nil
		}
	}
	return nil, fmt.Errorf("%s: tray icon not found (rid=%d, id=%q)", plugin.ErrCodeNotFound, rid, id)
}

func (p *Plugin) handleNew(_ context.Context, payload json.RawMessage) (any, error) {
	var envelope struct {
		Options *ipcTrayOptions `json:"options"`
		ipcTrayOptions
	}
	if err := unmarshalOptional(payload, &envelope); err != nil {
		return nil, fmt.Errorf("%s: tray new options: %v", plugin.ErrCodeInvalidArgs, err)
	}
	opts := envelope.ipcTrayOptions
	if envelope.Options != nil {
		opts = *envelope.Options
	}

	iconBytes, err := decodeIconBytes(opts.Icon)
	if err != nil {
		return nil, fmt.Errorf("%s: tray icon: %v", plugin.ErrCodeInvalidArgs, err)
	}
	var resolvedMenu *menu.Menu
	if len(bytes.TrimSpace(opts.Menu)) > 0 && !bytes.Equal(bytes.TrimSpace(opts.Menu), []byte("null")) {
		resolvedMenu = p.resolveMenuRef(opts.Menu)
	}

	icon, err := New(Options{
		ID:              opts.ID,
		Title:           opts.Title,
		Tooltip:         opts.Tooltip,
		Icon:            iconBytes,
		IconAsTemplate:  opts.IconAsTemplate,
		Menu:            resolvedMenu,
		MenuOnLeftClick: firstBool(opts.ShowMenuOnLeftClick, opts.MenuOnLeftClick),
		Visible:         opts.Visible,
		Backend:         p.backend,
	})
	if err != nil {
		return nil, fmt.Errorf("%s: create tray icon: %v", plugin.ErrCodeInternal, err)
	}
	icon.mu.Lock()
	icon.onEmit = p.emitTrayEvent
	icon.mu.Unlock()

	p.mu.Lock()
	p.byRID[icon.RID()] = icon
	p.byID[icon.ID()] = icon
	p.mu.Unlock()

	return []any{icon.RID(), icon.ID()}, nil
}

type ipcTrayOptions struct {
	ID              string          `json:"id,omitempty"`
	Title           string          `json:"title,omitempty"`
	Tooltip         string          `json:"tooltip,omitempty"`
	Icon            json.RawMessage `json:"icon,omitempty"`
	IconAsTemplate  bool            `json:"iconAsTemplate,omitempty"`
	Menu            json.RawMessage `json:"menu,omitempty"`
	MenuOnLeftClick *bool           `json:"menuOnLeftClick,omitempty"`
	// ShowMenuOnLeftClick is the Tauri >= 2.2 name of MenuOnLeftClick.
	ShowMenuOnLeftClick *bool `json:"showMenuOnLeftClick,omitempty"`
	Visible             *bool `json:"visible,omitempty"`
}

func firstBool(values ...*bool) *bool {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

func (p *Plugin) handleSetShowMenuOnLeftClick(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID    uint64 `json:"rid"`
		ID     string `json:"id,omitempty"`
		OnLeft *bool  `json:"onLeft"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: tray set_show_menu_on_left_click args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if args.OnLeft == nil {
		return nil, fmt.Errorf("%s: tray set_show_menu_on_left_click requires boolean \"onLeft\"", plugin.ErrCodeInvalidArgs)
	}
	t, err := p.lookupTray(args.RID, args.ID)
	if err != nil {
		return nil, err
	}
	return nil, t.SetShowMenuOnLeftClick(*args.OnLeft)
}

func (p *Plugin) handleSetIcon(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID  uint64          `json:"rid"`
		ID   string          `json:"id,omitempty"`
		Icon json.RawMessage `json:"icon"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: tray set_icon args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	t, err := p.lookupTray(args.RID, args.ID)
	if err != nil {
		return nil, err
	}
	data, err := decodeIconBytes(args.Icon)
	if err != nil {
		return nil, fmt.Errorf("%s: tray set_icon data: %v", plugin.ErrCodeInvalidArgs, err)
	}
	return nil, t.SetIcon(data)
}

func (p *Plugin) handleSetTooltip(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID     uint64 `json:"rid"`
		ID      string `json:"id,omitempty"`
		Tooltip string `json:"tooltip"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: tray set_tooltip args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	t, err := p.lookupTray(args.RID, args.ID)
	if err != nil {
		return nil, err
	}
	return nil, t.SetTooltip(args.Tooltip)
}

func (p *Plugin) handleSetTitle(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID   uint64 `json:"rid"`
		ID    string `json:"id,omitempty"`
		Title string `json:"title"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: tray set_title args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	t, err := p.lookupTray(args.RID, args.ID)
	if err != nil {
		return nil, err
	}
	return nil, t.SetTitle(args.Title)
}

func (p *Plugin) handleSetMenu(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID  uint64          `json:"rid"`
		ID   string          `json:"id,omitempty"`
		Menu json.RawMessage `json:"menu"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: tray set_menu args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	t, err := p.lookupTray(args.RID, args.ID)
	if err != nil {
		return nil, err
	}
	m := p.resolveMenuRef(args.Menu)
	return nil, t.SetMenu(m)
}

func (p *Plugin) handleSetVisible(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID     uint64 `json:"rid"`
		ID      string `json:"id,omitempty"`
		Visible *bool  `json:"visible"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: tray set_visible args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if args.Visible == nil {
		return nil, fmt.Errorf("%s: tray set_visible requires boolean \"visible\"", plugin.ErrCodeInvalidArgs)
	}
	t, err := p.lookupTray(args.RID, args.ID)
	if err != nil {
		return nil, err
	}
	return nil, t.SetVisible(*args.Visible)
}

func (p *Plugin) handleSetIconAsTemplate(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		RID        uint64 `json:"rid"`
		ID         string `json:"id,omitempty"`
		AsTemplate *bool  `json:"asTemplate"`
		Template   *bool  `json:"iconAsTemplate"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: tray set_icon_as_template args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	val := args.AsTemplate
	if val == nil {
		val = args.Template
	}
	if val == nil {
		return nil, fmt.Errorf("%s: tray set_icon_as_template requires boolean \"asTemplate\"", plugin.ErrCodeInvalidArgs)
	}
	t, err := p.lookupTray(args.RID, args.ID)
	if err != nil {
		return nil, err
	}
	return nil, t.SetIconAsTemplate(*val)
}

func (p *Plugin) handleGetByID(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: tray get_by_id args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if strings.TrimSpace(args.ID) == "" {
		return nil, fmt.Errorf("%s: tray get_by_id requires non-empty \"id\"", plugin.ErrCodeInvalidArgs)
	}
	t, ok := p.GetByID(args.ID)
	if !ok {
		return nil, nil
	}
	return t.RID(), nil
}

func (p *Plugin) handleRemoveByID(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: tray remove_by_id args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if strings.TrimSpace(args.ID) == "" {
		return nil, fmt.Errorf("%s: tray remove_by_id requires non-empty \"id\"", plugin.ErrCodeInvalidArgs)
	}
	return nil, p.RemoveByID(args.ID)
}

func (p *Plugin) resolveMenuRef(raw json.RawMessage) *menu.Menu {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || p.menuPlugin == nil {
		return nil
	}
	// Tauri v2 tuple form: [rid, kind]
	if trimmed[0] == '[' {
		var tup []json.RawMessage
		if err := json.Unmarshal(trimmed, &tup); err == nil && len(tup) > 0 {
			var rid uint64
			if err := json.Unmarshal(tup[0], &rid); err == nil {
				if m, ok := p.menuPlugin.MenuByRID(rid); ok {
					return m
				}
			}
		}
		return nil
	}
	// Object form: { rid, id }
	var obj struct {
		RID uint64 `json:"rid"`
		ID  string `json:"id"`
	}
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		if obj.RID != 0 {
			if m, ok := p.menuPlugin.MenuByRID(obj.RID); ok {
				return m
			}
		}
		if obj.ID != "" {
			if m, ok := p.menuPlugin.MenuByID(obj.ID); ok {
				return m
			}
		}
	}
	// Numeric RID directly
	var rid uint64
	if err := json.Unmarshal(trimmed, &rid); err == nil && rid != 0 {
		if m, ok := p.menuPlugin.MenuByRID(rid); ok {
			return m
		}
	}
	return nil
}

func decodeIconBytes(raw json.RawMessage) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	// Byte array: [137, 80, 78, 71, ...]
	if trimmed[0] == '[' {
		var nums []int
		if err := json.Unmarshal(trimmed, &nums); err != nil {
			return nil, err
		}
		out := make([]byte, len(nums))
		for i, n := range nums {
			out[i] = byte(n)
		}
		return out, nil
	}
	// String: base64 data URI, raw base64, or filesystem path.
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil, err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, nil
		}
		if strings.HasPrefix(s, "data:") {
			if idx := strings.Index(s, ","); idx >= 0 {
				return base64.StdEncoding.DecodeString(s[idx+1:])
			}
		}
		if data, err := os.ReadFile(s); err == nil {
			return data, nil
		}
		if decoded, err := base64.StdEncoding.DecodeString(s); err == nil {
			return decoded, nil
		}
		return []byte(s), nil
	}
	return nil, nil
}

func unmarshalOptional(payload json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}
