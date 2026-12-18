package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

// The commands upstream's JavaScript API sends besides notify and the
// permission commands. Upstream registers only register_action_types,
// remove_active and the listener commands on desktop; Gouri implements the
// scheduling and channel commands of its mobile plugins too.
const (
	CmdRegisterActionTypes = "plugin:notification|register_action_types"
	CmdRegisterListener    = "plugin:notification|register_listener"
	CmdRemoveListener      = "plugin:notification|remove_listener"
	CmdCancel              = "plugin:notification|cancel"
	CmdGetPending          = "plugin:notification|get_pending"
	CmdRemoveActive        = "plugin:notification|remove_active"
	CmdGetActive           = "plugin:notification|get_active"
	CmdCreateChannel       = "plugin:notification|create_channel"
	CmdDeleteChannel       = "plugin:notification|delete_channel"
	CmdListChannels        = "plugin:notification|list_channels"
)

// The events of addPluginListener('notification', ...).
const (
	// EventNotification carries the options of each notification Gouri shows,
	// as onNotificationReceived reports them on mobile.
	EventNotification = "notification"
	// EventActionPerformed carries an ActionPerformed (onAction).
	EventActionPerformed = "actionPerformed"
)

// maxActive bounds the notifications get_active remembers; the oldest are
// forgotten first, as a notification center drops old entries.
const maxActive = 256

// ActionType is a registered action type (registerActionTypes).
type ActionType struct {
	ID      string            `json:"id"`
	Actions []json.RawMessage `json:"actions"`
	raw     json.RawMessage
}

// NotificationChannel is a channel of createChannel. Desktop systems have no
// channels; Gouri keeps them so channels() lists what the app created.
type NotificationChannel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	raw  json.RawMessage
}

// ChannelSenderResolver returns the sender that reaches the window of the IPC
// context, for the channels of register_listener.
type ChannelSenderResolver func(ctx context.Context) ipc.ChannelSender

// WithChannelSenderResolver sets how register_listener reaches the calling
// window.
func WithChannelSenderResolver(r ChannelSenderResolver) Option {
	return func(p *Plugin) { p.resolve = r }
}

// WithWindowEval resolves the calling window by its label and evaluates
// listener messages there.
func WithWindowEval(eval func(label, js string) error) Option {
	return func(p *Plugin) {
		if eval == nil {
			return
		}
		p.resolve = func(ctx context.Context) ipc.ChannelSender {
			label := callerLabel(ctx)
			return ipc.ChannelSenderFunc(func(js string) error { return eval(label, js) })
		}
	}
}

func callerLabel(ctx context.Context) string {
	if label := ipc.NativeWindowLabelFromContext(ctx); label != "" {
		return label
	}
	return ipc.WindowLabelFromContext(ctx)
}

type timer interface{ Stop() bool }

type listener struct {
	event   string
	window  string
	channel *ipc.Channel[json.RawMessage]
}

type pendingNotification struct {
	id       int
	opts     NotificationOptions
	raw      map[string]json.RawMessage
	schedule json.RawMessage
	plan     plan
	at       time.Time
	timer    timer
	// gen tells a timer that fires after a cancel or a replacement apart.
	gen uint64
}

type state struct {
	mu          sync.Mutex
	actionTypes map[string]ActionType
	channels    map[string]NotificationChannel
	listeners   []listener
	pending     map[int]*pendingNotification
	active      []map[string]json.RawMessage
	gen         uint64
	closed      bool
	// inflight counts the scheduled notifications being shown, for Close.
	inflight sync.WaitGroup
}

func (p *Plugin) initState() {
	p.st = &state{
		actionTypes: map[string]ActionType{},
		channels:    map[string]NotificationChannel{},
		pending:     map[int]*pendingNotification{},
	}
	p.now = time.Now
	p.afterFunc = func(d time.Duration, f func()) timer { return time.AfterFunc(d, f) }
}

func (p *Plugin) registerExtendedOn(b plugin.CommandBinder) {
	b.Bind(CmdRegisterActionTypes, p.handleRegisterActionTypes)
	b.Bind(CmdRegisterListener, p.handleRegisterListener)
	b.Bind(CmdRemoveListener, p.handleRemoveListener)
	b.Bind(CmdCancel, p.handleCancel)
	b.Bind(CmdGetPending, p.handleGetPending)
	b.Bind(CmdRemoveActive, p.handleRemoveActive)
	b.Bind(CmdGetActive, p.handleGetActive)
	b.Bind(CmdCreateChannel, p.handleCreateChannel)
	b.Bind(CmdDeleteChannel, p.handleDeleteChannel)
	b.Bind(CmdListChannels, p.handleListChannels)
}

func invalidArgs(format string, args ...any) error {
	return fmt.Errorf("%s: %s", plugin.ErrCodeInvalidArgs, fmt.Sprintf(format, args...))
}

func decodeArgs(payload json.RawMessage, v any) error {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	if err := json.Unmarshal(trimmed, v); err != nil {
		return invalidArgs("%v", err)
	}
	return nil
}

// show delivers a notification now: through the backend, then into the
// active list and to the "notification" listeners.
func (p *Plugin) show(ctx context.Context, id int, opts NotificationOptions, raw map[string]json.RawMessage) error {
	if err := p.Notify(ctx, opts); err != nil {
		return err
	}
	entry := activeEntry(id, raw)
	p.st.mu.Lock()
	p.st.active = slices.DeleteFunc(p.st.active, func(a map[string]json.RawMessage) bool { return entryID(a) == id })
	p.st.active = append(p.st.active, entry)
	if over := len(p.st.active) - maxActive; over > 0 {
		p.st.active = slices.Delete(p.st.active, 0, over)
	}
	p.st.mu.Unlock()
	p.emit(EventNotification, notificationPayload(id, raw))
	return nil
}

func entryID(entry map[string]json.RawMessage) int {
	var id int
	_ = json.Unmarshal(entry["id"], &id)
	return id
}

// notificationPayload is the options of a notification with its id.
func notificationPayload(id int, raw map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(raw)+1)
	for k, v := range raw {
		out[k] = v
	}
	out["id"] = mustJSON(id)
	return out
}

// activeEntry is the ActiveNotification of a shown notification: the fields
// of the JavaScript ActiveNotification type, with the defaults of upstream's
// mobile plugins for the ones the options leave out.
func activeEntry(id int, raw map[string]json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{
		"id":           mustJSON(id),
		"groupSummary": json.RawMessage("false"),
		"data":         json.RawMessage("{}"),
		"extra":        json.RawMessage("{}"),
		"attachments":  json.RawMessage("[]"),
	}
	for _, k := range []string{"tag", "title", "body", "group", "groupSummary", "extra", "attachments", "actionTypeId", "schedule", "sound"} {
		if v, ok := raw[k]; ok && isSet(v) {
			out[k] = v
		}
	}
	return out
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// notifyRequest decodes the options of notify: flat, or under "options" as
// upstream's notify command takes them.
func decodeNotifyRequest(payload json.RawMessage) (NotificationOptions, map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return NotificationOptions{}, nil, invalidArgs("notification requires options payload")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return NotificationOptions{}, nil, invalidArgs("notification options: %v", err)
	}
	if nested, ok := raw["options"]; ok && isSet(nested) {
		raw = nil
		if err := json.Unmarshal(nested, &raw); err != nil {
			return NotificationOptions{}, nil, invalidArgs("notification options: %v", err)
		}
	}
	// JavaScript drops undefined fields; null ones count as unset too.
	for k, v := range raw {
		if !isSet(v) {
			delete(raw, k)
		}
	}
	var opts NotificationOptions
	b, _ := json.Marshal(raw)
	if err := json.Unmarshal(b, &opts); err != nil {
		return NotificationOptions{}, nil, invalidArgs("notification options: %v", err)
	}
	return opts, raw, nil
}

func (p *Plugin) handleNotify(ctx context.Context, payload json.RawMessage) (any, error) {
	opts, raw, err := decodeNotifyRequest(payload)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(opts.Title) == "" {
		return nil, invalidArgs("notification requires non-empty \"title\"")
	}
	id := opts.ID
	if id == 0 {
		// Upstream's mobile plugins pick a random identifier too.
		id = int(rand.Int32N(1<<31-1)) + 1
	}
	if s, ok := raw["schedule"]; ok {
		var sched Schedule
		if err := json.Unmarshal(s, &sched); err != nil {
			return nil, invalidArgs("notification schedule: %v", err)
		}
		return nil, p.schedule(id, opts, raw, s, sched)
	}
	return nil, p.show(ctx, id, opts, raw)
}

// schedule queues a notification. A pending notification with the same id
// is replaced, as on Android and iOS.
func (p *Plugin) schedule(id int, opts NotificationOptions, raw map[string]json.RawMessage, rawSchedule json.RawMessage, sched Schedule) error {
	if p.backend == nil {
		return fmt.Errorf("%s: notification backend is not configured", plugin.ErrCodeUnsupported)
	}
	now := p.now()
	pl, err := sched.plan(now)
	if err != nil {
		return invalidArgs("notification schedule: %v", err)
	}
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	if p.st.closed {
		return fmt.Errorf("%s: notification plugin is closed", plugin.ErrCodeUnsupported)
	}
	if old := p.st.pending[id]; old != nil {
		old.timer.Stop()
	}
	p.st.gen++
	n := &pendingNotification{id: id, opts: opts, raw: raw, schedule: rawSchedule, plan: pl, at: pl.first, gen: p.st.gen}
	p.st.pending[id] = n
	p.armLocked(n, now)
	return nil
}

func (p *Plugin) armLocked(n *pendingNotification, now time.Time) {
	gen := n.gen
	n.timer = p.afterFunc(max(n.at.Sub(now), 0), func() { p.fire(n.id, gen) })
}

// fire shows a due notification and queues its next occurrence.
func (p *Plugin) fire(id int, gen uint64) {
	p.st.mu.Lock()
	n := p.st.pending[id]
	if n == nil || n.gen != gen || p.st.closed {
		p.st.mu.Unlock()
		return
	}
	now := p.now()
	if n.plan.next == nil {
		delete(p.st.pending, id)
	} else {
		next, ok := n.plan.next(n.at)
		// After a sleep, skip the occurrences that were missed.
		for ok && !next.After(now) {
			next, ok = n.plan.next(next)
		}
		if ok {
			n.at = next
			p.armLocked(n, now)
		} else {
			delete(p.st.pending, id)
		}
	}
	opts, raw := n.opts, n.raw
	p.st.inflight.Add(1)
	defer p.st.inflight.Done()
	p.st.mu.Unlock()
	if err := p.show(context.Background(), id, opts, raw); err != nil {
		slog.Warn("notification_scheduled_show_failed", "id", id, "error", err.Error())
	}
}

// Close stops the scheduled notifications and waits for one being shown, so
// nothing fires after it returns.
func (p *Plugin) Close() error {
	p.st.mu.Lock()
	p.st.closed = true
	for id, n := range p.st.pending {
		n.timer.Stop()
		delete(p.st.pending, id)
	}
	p.st.mu.Unlock()
	p.st.inflight.Wait()
	return nil
}

func (p *Plugin) handleCancel(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Notifications *[]int `json:"notifications"`
	}
	if err := decodeArgs(payload, &args); err != nil {
		return nil, err
	}
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	for id, n := range p.st.pending {
		if args.Notifications == nil || slices.Contains(*args.Notifications, id) {
			n.timer.Stop()
			delete(p.st.pending, id)
		}
	}
	return nil, nil
}

// PendingNotification is an entry of get_pending.
type PendingNotification struct {
	ID       int             `json:"id"`
	Title    string          `json:"title,omitempty"`
	Body     string          `json:"body,omitempty"`
	Schedule json.RawMessage `json:"schedule"`
}

func (p *Plugin) handleGetPending(_ context.Context, _ json.RawMessage) (any, error) {
	p.st.mu.Lock()
	out := make([]PendingNotification, 0, len(p.st.pending))
	for _, n := range p.st.pending {
		out = append(out, PendingNotification{ID: n.id, Title: n.opts.Title, Body: n.opts.Body, Schedule: n.schedule})
	}
	p.st.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (p *Plugin) handleGetActive(_ context.Context, _ json.RawMessage) (any, error) {
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	out := make([]map[string]json.RawMessage, len(p.st.active))
	copy(out, p.st.active)
	return out, nil
}

func (p *Plugin) handleRemoveActive(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Notifications *[]struct {
			ID int `json:"id"`
		} `json:"notifications"`
	}
	if err := decodeArgs(payload, &args); err != nil {
		return nil, err
	}
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	if args.Notifications == nil {
		p.st.active = nil
		return nil, nil
	}
	p.st.active = slices.DeleteFunc(p.st.active, func(a map[string]json.RawMessage) bool {
		id := entryID(a)
		return slices.ContainsFunc(*args.Notifications, func(n struct {
			ID int `json:"id"`
		}) bool {
			return n.ID == id
		})
	})
	return nil, nil
}

func (p *Plugin) handleRegisterActionTypes(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Types []json.RawMessage `json:"types"`
	}
	if err := decodeArgs(payload, &args); err != nil {
		return nil, err
	}
	types := make([]ActionType, 0, len(args.Types))
	for _, raw := range args.Types {
		var t ActionType
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, invalidArgs("action type: %v", err)
		}
		if t.ID == "" {
			return nil, invalidArgs("action type requires an id")
		}
		t.raw = raw
		types = append(types, t)
	}
	p.st.mu.Lock()
	for _, t := range types {
		p.st.actionTypes[t.ID] = t
	}
	p.st.mu.Unlock()
	return nil, nil
}

// ActionTypes returns the registered action types, by id.
func (p *Plugin) ActionTypes() map[string]ActionType {
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	out := make(map[string]ActionType, len(p.st.actionTypes))
	for k, v := range p.st.actionTypes {
		out[k] = v
	}
	return out
}

func (p *Plugin) handleCreateChannel(_ context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	var ch NotificationChannel
	if err := decodeArgs(trimmed, &ch); err != nil {
		return nil, err
	}
	if ch.ID == "" || ch.Name == "" {
		return nil, invalidArgs("channel requires an id and a name")
	}
	ch.raw = append(json.RawMessage(nil), trimmed...)
	p.st.mu.Lock()
	p.st.channels[ch.ID] = ch
	p.st.mu.Unlock()
	return nil, nil
}

func (p *Plugin) handleDeleteChannel(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := decodeArgs(payload, &args); err != nil {
		return nil, err
	}
	p.st.mu.Lock()
	delete(p.st.channels, args.ID)
	p.st.mu.Unlock()
	return nil, nil
}

func (p *Plugin) handleListChannels(_ context.Context, _ json.RawMessage) (any, error) {
	p.st.mu.Lock()
	out := make([]json.RawMessage, 0, len(p.st.channels))
	ids := make([]string, 0, len(p.st.channels))
	for id := range p.st.channels {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		out = append(out, p.st.channels[id].raw)
	}
	p.st.mu.Unlock()
	return out, nil
}

func (p *Plugin) handleRegisterListener(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Event   string                        `json:"event"`
		Handler *ipc.Channel[json.RawMessage] `json:"handler"`
	}
	if err := decodeArgs(payload, &args); err != nil {
		return nil, err
	}
	if args.Handler == nil {
		return nil, invalidArgs("missing required key handler")
	}
	var sender ipc.ChannelSender
	if p.resolve != nil {
		sender = p.resolve(ctx)
	}
	if sender == nil {
		return nil, fmt.Errorf("%s: notification plugin has no channel sender (use WithWindowEval or WithChannelSenderResolver)", plugin.ErrCodeUnsupported)
	}
	args.Handler.Bind(sender)
	p.st.mu.Lock()
	p.st.listeners = append(p.st.listeners, listener{event: args.Event, window: callerLabel(ctx), channel: args.Handler})
	p.st.mu.Unlock()
	return nil, nil
}

// handleRemoveListener removes a listener of the calling window; channel ids
// are only unique within a webview.
func (p *Plugin) handleRemoveListener(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Event     string `json:"event"`
		ChannelID uint64 `json:"channelId"`
	}
	if err := decodeArgs(payload, &args); err != nil {
		return nil, err
	}
	window := callerLabel(ctx)
	p.st.mu.Lock()
	p.st.listeners = slices.DeleteFunc(p.st.listeners, func(l listener) bool {
		return l.event == args.Event && l.channel.ID() == args.ChannelID && l.window == window
	})
	p.st.mu.Unlock()
	return nil, nil
}

// RemoveWindowListeners drops the listeners of a window whose page navigated
// away or that was closed; hosts call it from their webview reset hooks.
func (p *Plugin) RemoveWindowListeners(label string) {
	p.st.mu.Lock()
	p.st.listeners = slices.DeleteFunc(p.st.listeners, func(l listener) bool { return l.window == label })
	p.st.mu.Unlock()
}

// emit sends payload to the listeners of event. A listener whose window can
// no longer be reached is dropped.
func (p *Plugin) emit(event string, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	p.st.mu.Lock()
	targets := make([]listener, 0, len(p.st.listeners))
	for _, l := range p.st.listeners {
		if l.event == event {
			targets = append(targets, l)
		}
	}
	p.st.mu.Unlock()
	var dead []*ipc.Channel[json.RawMessage]
	for _, l := range targets {
		if err := l.channel.Send(b); err != nil {
			dead = append(dead, l.channel)
		}
	}
	if len(dead) > 0 {
		p.st.mu.Lock()
		p.st.listeners = slices.DeleteFunc(p.st.listeners, func(l listener) bool { return slices.Contains(dead, l.channel) })
		p.st.mu.Unlock()
	}
}

// ActionPerformed is the payload of an onAction event.
type ActionPerformed struct {
	ActionID     string                     `json:"actionId"`
	InputValue   *string                    `json:"inputValue"`
	Notification map[string]json.RawMessage `json:"notification"`
}

// PerformAction reports that the user performed actionID ("tap" for a click
// on the notification itself) on notification id, to the onAction listeners.
// The notification is the active entry of id, or null when it is unknown.
func (p *Plugin) PerformAction(actionID string, id int, inputValue *string) {
	ev := ActionPerformed{ActionID: actionID, InputValue: inputValue}
	p.st.mu.Lock()
	for _, a := range p.st.active {
		if entryID(a) == id {
			ev.Notification = a
		}
	}
	p.st.mu.Unlock()
	p.emit(EventActionPerformed, ev)
}
