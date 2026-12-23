// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/android/ndk_glue.rs.
// Native calls and thread creation are in the generated Android main package.
// The input queue and content rect callbacks are commented out upstream.
package android

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

type ActivityID int32
type Ref uintptr
type Rect struct{ Left, Top, Right, Bottom uint32 }

// Env is scoped to one local JNI frame. Only Global results outlive it.
type Env interface {
	Global(Ref) (Ref, error)
	Local(Ref) (Ref, error)
	DeleteGlobal(Ref)
	AppClass(Ref, string) (Ref, error)
	StartActivity(Ref, Ref) (ActivityID, error)
}

// Hooks are synchronous. Object arguments are borrowed only during the call.
type Hooks interface {
	First()
	Setup(ActivityID, Ref)
	Lifecycle(ActivityID, string)
	Intent(Ref)
}

type AndroidContext struct {
	lifetime          *byte
	Name              string
	WindowCreated     bool // tao always inserts false and never sets it
	setupDone         bool
	activity, manager Ref
	resumed           bool
}

type Glue struct {
	mu          sync.Mutex
	first       sync.Once
	hooks       Hooks
	pkg         string
	application Ref
	contexts    map[ActivityID]AndroidContext
	pending     map[ActivityID]chan struct{}
}

func New(pkg string, h Hooks) *Glue {
	return &Glue{pkg: pkg, hooks: h, contexts: make(map[ActivityID]AndroidContext), pending: make(map[ActivityID]chan struct{})}
}

func (g *Glue) OnFirstActivityCreate() { g.first.Do(g.hooks.First) }

func (g *Glue) OnCreate(e Env, id ActivityID, name string, app, activity, manager, intent Ref) error {
	// Acquire before publication. Roll back partial allocation on any failure.
	var owned []Ref
	defer func() {
		for _, r := range owned {
			e.DeleteGlobal(r)
		}
	}()
	for _, r := range []Ref{activity, manager, app} {
		global, err := e.Global(r)
		if err != nil {
			return err
		}
		owned = append(owned, global)
	}
	g.mu.Lock()
	old := g.contexts[id]
	if old.lifetime == nil {
		old.lifetime = new(byte)
	}
	g.contexts[id] = AndroidContext{lifetime: old.lifetime, Name: name, activity: owned[0], manager: owned[1], resumed: old.resumed}
	owned = owned[2:]
	if g.application == 0 {
		g.application = owned[0]
		owned = nil
	}
	g.mu.Unlock()
	old.release(e)
	g.hooks.Setup(id, activity)
	// Android serializes lifecycle calls on the UI thread. Workers can arrive
	// before, during or after Setup. Publish completion and take the waiter
	// in the same critical section used to register it.
	g.mu.Lock()
	c := g.contexts[id]
	if c.lifetime != old.lifetime {
		g.mu.Unlock()
		return errors.New("activity destroyed during setup")
	}
	c.setupDone = true
	g.contexts[id] = c
	ready := g.pending[id]
	delete(g.pending, id)
	g.mu.Unlock()
	if ready != nil {
		close(ready)
	}
	if intent != 0 {
		g.OnNewIntent(intent)
	}
	return nil
}

func (c AndroidContext) release(e Env) {
	if c.activity != 0 {
		e.DeleteGlobal(c.activity)
	}
	if c.manager != 0 {
		e.DeleteGlobal(c.manager)
	}
}

func (g *Glue) OnResume(id ActivityID) {
	g.mu.Lock()
	c := g.contexts[id]
	notify := c.resumed && c.activity != 0
	if c.activity != 0 {
		c.resumed = true
		g.contexts[id] = c
	}
	g.mu.Unlock()
	if notify {
		g.hooks.Lifecycle(id, "resume")
	}
}
func (g *Glue) OnStart(id ActivityID) { g.hooks.Lifecycle(id, "start") }
func (g *Glue) OnStop(id ActivityID)  { g.hooks.Lifecycle(id, "stop") }
func (g *Glue) OnPause(id ActivityID) { g.hooks.Lifecycle(id, "pause") }
func (g *Glue) OnWindowFocusChanged(id ActivityID, focus bool) {
	if focus {
		g.hooks.Lifecycle(id, "focused")
	} else {
		g.hooks.Lifecycle(id, "unfocused")
	}
}
func (g *Glue) OnLowMemory()           { g.hooks.Lifecycle(0, "low-memory") }
func (g *Glue) OnNewIntent(intent Ref) { g.hooks.Intent(intent) }

func (g *Glue) OnDestroy(e Env, id ActivityID, changing bool) {
	if changing {
		return
	}
	g.hooks.Lifecycle(id, "destroy")
	g.mu.Lock()
	c := g.contexts[id]
	delete(g.contexts, id)
	g.mu.Unlock()
	c.release(e)
}

func (g *Glue) firstContext(unused bool) (ActivityID, AndroidContext, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var first ActivityID
	var found bool
	for id, c := range g.contexts {
		if c.activity != 0 && (!unused || !c.WindowCreated) && (!found || id < first) {
			first, found = id, true
		}
	}
	return first, g.contexts[first], found
}
func (g *Glue) MainAndroidContext() (ActivityID, AndroidContext, bool) { return g.firstContext(false) }
func (g *Glue) NextAvailableActivity() (ActivityID, AndroidContext, bool) {
	return g.firstContext(true)
}
func (g *Glue) ActivityWindowManager(e Env, id ActivityID) (Ref, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.contexts[id].manager
	if r == 0 {
		return 0, errors.New("missing window manager")
	}
	return e.Local(r)
}
func (g *Glue) MainWindowManager(e Env) (Ref, error) {
	id, _, ok := g.MainAndroidContext()
	if !ok {
		return 0, errors.New("missing main activity")
	}
	return g.ActivityWindowManager(e, id)
}

// CreateActivity must run off the UI thread. Never hold the lock over Java calls.
func (g *Glue) CreateActivity(e Env, parent ActivityID, name string) (ActivityID, error) {
	a, err := g.localActivity(e, parent)
	if err != nil {
		return 0, err
	}
	cls, err := e.AppClass(a, strings.ReplaceAll(g.pkg+"/"+name, "/", "."))
	if err != nil {
		return 0, err
	}
	id, err := e.StartActivity(a, cls)
	if err != nil {
		return 0, err
	}
	ready := make(chan struct{})
	g.mu.Lock()
	if g.contexts[id].setupDone {
		g.mu.Unlock()
		return id, nil
	}
	if g.pending[id] != nil {
		g.mu.Unlock()
		return 0, fmt.Errorf("already waiting for %d", id)
	}
	g.pending[id] = ready
	g.mu.Unlock()
	select {
	case <-ready:
		return id, nil
	case <-time.After(5 * time.Second):
		g.mu.Lock()
		if g.pending[id] == ready {
			delete(g.pending, id)
		}
		g.mu.Unlock()
		return 0, fmt.Errorf("timeout creating activity %s", name)
	}
}

func (g *Glue) localActivity(e Env, id ActivityID) (Ref, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.contexts[id].activity
	if r == 0 {
		return 0, errors.New("missing activity")
	}
	return e.Local(r)
}

// Additional ndk_glue.rs glue for the event loop. A local copy is valid
// only in this callback. Never use a reclaimed global from a snapshot.
func (g *Glue) firstNamed(name *string) (ActivityID, AndroidContext, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var first ActivityID
	found := false
	for id, c := range g.contexts {
		if (name == nil || c.Name == *name) && (!found || id < first) {
			first, found = id, true
		}
	}
	return first, g.contexts[first], found
}
func (g *Glue) LocalActivity(e Env, id ActivityID) (Ref, error) { return g.localActivity(e, id) }

const (
	PipeIdent  = 0
	InputIdent = 1
)

type Kind uint8

const (
	Resume Kind = iota
	Pause
	LowMemory
	Focused
	Unfocused
	Created
	Started
	Resized
	RedrawNeeded
	Stopped
	Destroyed
	ContentRectChanged
	Opened
)

// Fixed size pipe payload. No Go pointers cross the pipe.
type Record struct {
	Kind Kind
	ID   ActivityID
}
type Events struct {
	mu   sync.Mutex
	urls []*url.URL
}

func (q *Events) TakeIntentURLs() []*url.URL {
	q.mu.Lock()
	defer q.mu.Unlock()
	urls := q.urls
	q.urls = nil
	return urls
}
func (q *Events) Lifecycle(n Native, id ActivityID, kind string) error {
	var k Kind
	switch kind {
	case "resume":
		k = Resume
	case "pause":
		k = Pause
	case "low-memory":
		k = LowMemory
	case "focused":
		k = Focused
	case "unfocused":
		k = Unfocused
	case "start":
		k = Started
	case "stop":
		k = Stopped
	case "destroy":
		k = Destroyed
	default:
		return fmt.Errorf("unknown activity event %q", kind)
	}
	return n.Write(Record{k, id})
}

type IntentReader interface {
	Action() (string, error)
	MIME() string
	Text() string
	ClipURIs() ([]string, error)
	Stream() (string, error)
	Data() string
}

func (q *Events) HandleIntent(n Native, i IntentReader) error {
	action, err := i.Action()
	if err != nil {
		return err
	}
	const view = "android.intent.action.VIEW"
	switch action {
	case view, "android.intent.action.SEND", "android.intent.action.SEND_MULTIPLE":
	default:
		return nil
	}
	urls := make(map[string]*url.URL)
	add := func(raw string) bool {
		u, err := url.Parse(raw)
		if err != nil || !u.IsAbs() {
			return false
		}
		urls[u.String()] = u
		return true
	}
	if i.MIME() == "text/plain" {
		if text := i.Text(); text != "" && !add(text) {
			var encoded strings.Builder
			for _, b := range []byte(text) {
				if b <= 32 || b >= 127 || strings.IndexByte("\"#%&<>?[\\]^`{|}", b) >= 0 {
					fmt.Fprintf(&encoded, "%%%02X", b)
				} else {
					encoded.WriteByte(b)
				}
			}
			add("data:text/plain," + encoded.String())
		}
	}
	clips, err := i.ClipURIs()
	if err != nil {
		return err
	}
	for _, s := range clips {
		add(s)
	}
	stream, err := i.Stream()
	if err != nil {
		return err
	}
	add(stream)
	if action == view {
		add(i.Data())
	}
	if len(urls) == 0 {
		return nil
	}
	q.mu.Lock()
	for _, u := range urls {
		q.urls = append(q.urls, u)
	}
	q.mu.Unlock()
	return n.Write(Record{Kind: Opened})
}
