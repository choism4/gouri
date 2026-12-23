// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/android/ndk_glue.rs.
// A2 supplies the looper, logging, input queue and intent consumer.
package android

import (
	"errors"
	"fmt"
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
	g.contexts[id] = AndroidContext{Name: name, activity: owned[0], manager: owned[1], resumed: old.resumed}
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
