// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/android/ndk_glue.rs.
// Native calls and file descriptor redirection are in the generated Android main package.
// The input queue and content rect callbacks are commented out upstream.
package android

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	rusturl "github.com/choism4/gouri/internal/port/url"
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
	activity, manager Ref
	resumed           bool
	claimed           bool
}

type Glue struct {
	mu          sync.Mutex
	first       sync.Once
	hooks       Hooks
	pkg         string
	application Ref
	contexts    map[ActivityID]AndroidContext
	launches    map[*launch]struct{}
	pending     map[ActivityID]chan completion
}

func New(pkg string, h Hooks) *Glue {
	return &Glue{pkg: pkg, hooks: h, contexts: make(map[ActivityID]AndroidContext), launches: make(map[*launch]struct{}), pending: make(map[ActivityID]chan completion)}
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
	g.contexts[id] = AndroidContext{lifetime: old.lifetime, Name: name, activity: owned[0], manager: owned[1], resumed: old.resumed, claimed: old.claimed}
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
	result := completion{c.lifetime, c.Name}
	for launch := range g.launches {
		if _, exists := launch.completed[id]; !exists {
			launch.completed[id] = result
		}
	}
	ready := g.pending[id]
	delete(g.pending, id)
	g.mu.Unlock()
	if ready != nil {
		ready <- result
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
	defer g.releaseActivity(e, id)
	g.hooks.Lifecycle(id, "destroy")
}
func (g *Glue) releaseActivity(e Env, id ActivityID) {
	g.mu.Lock()
	c := g.contexts[id]
	delete(g.contexts, id)
	g.mu.Unlock()
	c.release(e)
}

func (g *Glue) firstContext(unused bool) (ActivityID, AndroidContext, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.firstLocked(unused)
}
func (g *Glue) firstLocked(unused bool) (ActivityID, AndroidContext, bool) {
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
	g.mu.Lock()
	defer g.mu.Unlock()
	_, c, ok := g.firstLocked(false)
	if !ok {
		return 0, errors.New("missing main activity")
	}
	return e.Local(c.manager)
}

// CreateActivity must run off the UI thread. Never hold the lock over Java calls.
func (g *Glue) CreateActivity(e Env, parent ActivityID, name string) (ActivityID, error) {
	id, _, err := g.createActivity(e, parent, nil, name)
	return id, err
}

// A fast launch may complete on the UI thread before startActivity even
// returns its ID. Remember the first completion during this call, including
// when the child is destroyed and its numeric ID reused before the return.
type completion struct {
	token *byte
	name  string
}
type launch struct{ completed map[ActivityID]completion }

// Require a new lifetime with the requested class. Even when
// two calls overlap, a single completion may satisfy at most one caller.
// Equal random IDs and classes cannot distinguish which caller started it.
func (g *Glue) claimLocked(id ActivityID, name string, result completion) (ActivityID, *byte, error) {
	c := g.contexts[id]
	if result.token == nil || result.token != c.lifetime || result.name != name || c.claimed {
		return 0, nil, ErrNoAvailableActivity
	}
	c.claimed = true
	g.contexts[id] = c
	return id, result.token, nil
}

func (g *Glue) createActivity(e Env, parent ActivityID, lifetime *byte, name string) (ActivityID, *byte, error) {
	a, err := g.localForLifetime(e, parent, lifetime)
	if err != nil {
		return 0, nil, err
	}
	cls, err := e.AppClass(a, strings.ReplaceAll(g.pkg+"/"+name, "/", "."))
	if err != nil {
		return 0, nil, err
	}
	call := &launch{completed: make(map[ActivityID]completion)}
	g.mu.Lock()
	// A zero completion reserves every existing ID, including activities
	// between a configuration destroy and their replacement onCreate.
	for id := range g.contexts {
		call.completed[id] = completion{}
	}
	for id := range g.pending {
		call.completed[id] = completion{}
	}
	g.launches[call] = struct{}{}
	g.mu.Unlock()
	id, err := e.StartActivity(a, cls)
	g.mu.Lock()
	delete(g.launches, call)
	if err != nil {
		g.mu.Unlock()
		return 0, nil, err
	}
	if result, exists := call.completed[id]; exists {
		defer g.mu.Unlock()
		return g.claimLocked(id, name, result)
	}
	if g.pending[id] != nil {
		g.mu.Unlock()
		return 0, nil, fmt.Errorf("already waiting for %d", id)
	}
	ready := make(chan completion, 1)
	g.pending[id] = ready
	g.mu.Unlock()
	select {
	case result := <-ready:
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.claimLocked(id, name, result)
	case <-time.After(5 * time.Second):
		g.mu.Lock()
		if g.pending[id] == ready {
			delete(g.pending, id)
		}
		g.mu.Unlock()
		return 0, nil, fmt.Errorf("timeout creating activity %s", name)
	}
}

func (g *Glue) localActivity(e Env, id ActivityID) (Ref, error) {
	return g.localForLifetime(e, id, nil)
}
func (g *Glue) localForLifetime(e Env, id ActivityID, token *byte) (Ref, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.contexts[id]
	if c.activity == 0 || (token != nil && c.lifetime != token) {
		return 0, ErrNoAvailableActivity
	}
	return e.Local(c.activity)
}

// MatchActivity uses only NewLocalRef and IsSameObject under the registry
// lock. Neither may enter Java. Even on allocation failure we can identify
// the final destroy recipient without letting a global escape the lock.
func (g *Glue) MatchActivity(e Env, id ActivityID, same func(Ref) bool) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	global := g.contexts[id].activity
	if global == 0 {
		return false, nil
	}
	local, err := e.Local(global)
	if err != nil {
		return same(global), err
	}
	return same(local), nil
}

// DestroyCallback resolves an activity even if getId threw. If the
// configuration query fails, conservatively release the matched instance.
// A stale callback must never release a replacement's globals.
func (g *Glue) DestroyCallback(e Env, id ActivityID, idErr error, same func(Ref) bool, changing func() (bool, error)) (bool, error) {
	if idErr != nil {
		g.mu.Lock()
		found := false
		for key, c := range g.contexts {
			if same(c.activity) {
				id = key
				found = true
				break
			}
		}
		g.mu.Unlock()
		if !found {
			return false, idErr
		}
	}
	matched, err := g.MatchActivity(e, id, same)
	if !matched {
		return false, errors.Join(idErr, err)
	}
	rotating, queryErr := changing()
	// The Java query can re-enter the lifecycle and replace this activity.
	g.mu.Lock()
	current := g.contexts[id].activity
	stillMatched := current != 0 && same(current)
	g.mu.Unlock()
	if !stillMatched {
		return false, errors.Join(idErr, err, queryErr)
	}
	g.OnDestroy(e, id, queryErr == nil && rotating)
	return true, errors.Join(idErr, err, queryErr)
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

// URLParser separates the shared WHATWG parser from tao.EventOpened,
// whose public representation remains net/url.
type URLParser interface{ Canonical(string) (string, error) }
type sharedParser struct{}

func (sharedParser) Canonical(raw string) (string, error) {
	u, err := rusturl.Parse(raw)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

type Events struct {
	Parser URLParser
	closed bool
	mu     sync.Mutex
	urls   []string
}

func (q *Events) TakeIntentURLs() []*url.URL {
	q.mu.Lock()
	defer q.mu.Unlock()
	raw := q.urls
	q.urls = nil
	// EventOpened compares URL.String(). Opaque carries the already
	// serialized suffix verbatim, including bare percent and empty fragment.
	var urls []*url.URL
	for _, text := range raw {
		scheme, rest, _ := strings.Cut(text, ":")
		urls = append(urls, &url.URL{Scheme: scheme, Opaque: rest})
	}
	return urls
}
func (q *Events) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	q.urls = nil
}
func (q *Events) Closed() bool { q.mu.Lock(); defer q.mu.Unlock(); return q.closed }
func (q *Events) Lifecycle(n Native, id ActivityID, kind string) error {
	if q.Closed() {
		return nil
	}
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
	if q.Closed() {
		return nil
	}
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
	urls := make(map[string]struct{})
	add := func(raw string) bool {
		parser := q.Parser
		if parser == nil {
			parser = sharedParser{}
		}
		canonical, err := parser.Canonical(raw)
		if err != nil {
			return false
		}
		urls[canonical] = struct{}{}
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
	if q.closed {
		q.mu.Unlock()
		return nil
	}
	for u := range urls {
		q.urls = append(q.urls, u)
	}
	q.mu.Unlock()
	return n.Write(Record{Kind: Opened})
}

// AndroidLog maps tao's log levels to android_LogPriority. The host writes
// synchronously. Callers supply strings without interior NULs, like CStr.
type LogLevel uint8

const (
	LogError LogLevel = iota
	LogWarn
	LogInfo
	LogDebug
	LogTrace
)

type LogWriter func(priority int32, tag, message string)

func AndroidLog(write LogWriter, level LogLevel, tag, message string) {
	priority := [...]int32{6, 5, 4, 3, 2}
	write(priority[level], tag, message)
}

func FindClass(env JNI, activity Ref, name string) (Ref, error) {
	javaName, err := env.NewString(strings.ReplaceAll(name, "/", "."))
	if err != nil {
		return 0, JniCallErrorFrom(err)
	}
	return JNICallMethod[Ref](env, activity, "getAppClass", "(Ljava/lang/String;)Ljava/lang/Class;", javaName)
}

// ActivityIDOf returns an error in place of tao's unwrap. Unlike a call
// through the macro, getId does not consume a pending Java exception.
func ActivityIDOf(env JNI, activity Ref) (ActivityID, error) {
	id, err := callMethod[int32](env, activity, "getId", "()I")
	return ActivityID(id), err
}

// WindowManager returns a local reference in the caller's frame. Like the
// cloned global in tao, it survives retirement of the activity during use.
func (g *Glue) WindowManager(e Env, id ActivityID) (Ref, error) {
	return g.ActivityWindowManager(e, id)
}

// The getters are live, but both writers are commented out in tao 0.37.3.
// No mutable storage or lock is needed for these immutable defaults.
func InputQueue() Ref   { return 0 }
func ContentRect() Rect { return Rect{} }

// NewEventPipe returns a lazy, single pipe per host. The host unregisters
// the read descriptor before closing both files on the looper thread.
func NewEventPipe() func() ([2]*os.File, error) {
	return sync.OnceValues(func() ([2]*os.File, error) {
		r, w, err := os.Pipe()
		return [2]*os.File{r, w}, err
	})
}

// Use the bridge's fixed-width representation on both ends instead of
// depending on Rust enum padding. One read corresponds to one tao poll;
// propagate the short read instead of unwrapping a missing event.
func PollEvents(r io.Reader) (Record, error) {
	var buf [5]byte
	n, err := r.Read(buf[:])
	if n != len(buf) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return Record{}, err
	}
	return Record{Kind: Kind(buf[0]), ID: ActivityID(binary.LittleEndian.Uint32(buf[1:]))}, nil
}

// Wake writes a single record atomically to the pipe. This is distinct
// from ALooper_wake. Return a write failure instead of asserting success.
func Wake(w io.Writer, event Record) error {
	var buf [5]byte
	buf[0] = byte(event.Kind)
	binary.LittleEndian.PutUint32(buf[1:], uint32(event.ID))
	n, err := w.Write(buf[:])
	if err == nil && n != len(buf) {
		return io.ErrShortWrite
	}
	return err
}

func forwardLogs(reader io.ReadCloser, write LogWriter) {
	defer reader.Close()
	lines := bufio.NewReader(reader)
	for {
		s, err := lines.ReadString('\n')
		if (err == nil || err == io.EOF) && len(s) > 0 && utf8.ValidString(s) && !strings.ContainsRune(s, 0) {
			AndroidLog(write, LogInfo, "RustStdoutStderr", s)
		}
		if err != nil {
			return
		}
	}
}

// StartMain is the body of the first-activity hook. The adapter redirects
// stdout/stderr and transfers the read end. Its lifetime follows the log
// writers, not the first activity. Only Attach may publish the looper.
// Return registration failures instead of panicking on the new thread.
func (b *Backend) StartMain(redirect func() (io.ReadCloser, error), write LogWriter, main func(*EventLoop)) error {
	reader, err := redirect()
	if err != nil {
		return err
	}
	go forwardLogs(reader, write)
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		loop, err := b.Attach()
		ready <- err
		if err != nil {
			return
		}
		defer loop.Close()
		main(loop)
	}()
	return <-ready
}
