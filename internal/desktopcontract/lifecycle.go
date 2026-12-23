package desktopcontract

import (
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/choism4/gouri/pkg/core"
)

// Lifecycle plays the life of an application and writes down what an application can see of it.
// The current backends and internal/desktopadapter play the same scenes and must give the same
// traces. It leaves out what the backends do differently today, for example whether work that is
// posted on the main thread runs at once.
type Lifecycle struct {
	mu    sync.Mutex
	trace []string
	asked chan struct{}
}

// LifecycleApp is an application that has Destroyed, CloseRequested and ExitRequested as its hooks.
type LifecycleApp struct {
	Configure func(core.Config) error
	Create    func(core.WindowOptions) (closeWindow func() error, err error)
	// RequestClose closes a window as the user does, so that CloseRequested can refuse. It may
	// return before that.
	RequestClose func(label string) error
	Async        func(func())
	Sync         func(func())
	Quit         func()
	Run          func() error
}

func (l *Lifecycle) note(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.trace = append(l.trace, fmt.Sprintf(format, args...))
}

// Destroyed is the hook OnWindowDestroyed.
func (l *Lifecycle) Destroyed(label string) { l.note("destroyed %s", label) }

// ExitRequested is the hook OnExitRequested. It refuses.
func (l *Lifecycle) ExitRequested() bool { l.note("exit requested"); return false }

// CloseRequested is the hook OnWindowCloseRequested. It refuses for the window "tray", as an
// application does that hides its window and lives on in the tray.
func (l *Lifecycle) CloseRequested(label string) bool {
	l.note("close requested %s", label)
	if label != "tray" {
		return true
	}
	l.asked <- struct{}{}
	return false
}

type scene struct {
	name string
	// play is called on the main thread before Run. What it returns runs on another goroutine,
	// once the loop turns.
	play func(*Lifecycle, LifecycleApp) (running func(), err error)
	want []string
}

var scenes = []scene{
	{"work, close and quit", func(l *Lifecycle, a LifecycleApp) (func(), error) {
		first, err := l.create(a, "first")
		if err != nil {
			return nil, err
		}
		for _, label := range []string{"second", "third"} {
			if _, err := l.create(a, label); err != nil {
				return nil, err
			}
		}
		if _, err := a.Create(window("first")); err != nil {
			l.note("%v", err)
		}
		return func() {
			a.Async(func() { l.note("work 1") })
			a.Async(func() { l.note("work 2") })
			a.Sync(func() { a.Sync(func() { l.note("work inside work") }) })
			a.Sync(func() { l.note("work 3") })
			l.note("waited")
			_ = first()
			l.note("closed")
			_ = first()
			a.Sync(func() { a.Quit(); a.Quit(); l.note("quit") })
		}, nil
	}, []string{"new first", "new second", "new third", `window "first" already exists`,
		"work 1", "work 2", "work inside work", "work 3", "waited",
		"destroyed first", "closed", "quit", "destroyed second", "destroyed third", "returned"}},

	{"quit before run", func(l *Lifecycle, a LifecycleApp) (func(), error) {
		_, err := l.create(a, "own")
		a.Quit()
		return nil, err
	}, []string{"new own", "destroyed own", "returned"}},

	{"quit before run with a configured window", func(_ *Lifecycle, a LifecycleApp) (func(), error) {
		err := a.Configure(core.Config{ProductName: "Demo", Identifier: "org.example.demo",
			App: core.AppConfig{Windows: []core.WindowOptions{window("configured")}}})
		a.Quit()
		return nil, err
	}, []string{"destroyed configured", "returned"}},

	{"the last window", func(l *Lifecycle, a LifecycleApp) (func(), error) {
		first, err1 := l.create(a, "first")
		second, err2 := l.create(a, "second")
		return func() {
			_ = first()
			a.Sync(func() { l.note("still running") })
			_ = second()
		}, errors.Join(err1, err2)
	}, []string{"new first", "new second", "destroyed first", "still running", "destroyed second", "returned"}},

	{"a window closed before run", func(l *Lifecycle, a LifecycleApp) (func(), error) {
		first, err := l.create(a, "first")
		if err != nil {
			return nil, err
		}
		_ = first()
		l.note("closed")
		return func() {
			a.Sync(func() { l.note("still running") })
			second, err := l.create(a, "second")
			if err != nil {
				a.Quit()
				return
			}
			_ = second()
		}, nil
	}, []string{"new first", "destroyed first", "closed", "still running", "new second", "destroyed second", "returned"}},

	{"in the tray", func(l *Lifecycle, a LifecycleApp) (func(), error) {
		_, err := l.create(a, "tray")
		return func() {
			l.check(a.RequestClose("tray"))
			<-l.asked
			a.Sync(func() { l.note("still running") })
			a.Quit() // the entry of the tray menu
		}, err
	}, []string{"new tray", "close requested tray", "still running", "destroyed tray", "returned"}},

	// Tauri would ask with ExitRequested here.
	{"the user closes the last window", func(l *Lifecycle, a LifecycleApp) (func(), error) {
		_, err := l.create(a, "main")
		return func() { l.check(a.RequestClose("main")) }, err
	}, []string{"new main", "close requested main", "destroyed main", "returned"}},

	{"configured after the first window", func(l *Lifecycle, a LifecycleApp) (func(), error) {
		first, err := l.create(a, "first")
		if err != nil {
			return nil, err
		}
		l.check(a.Configure(core.Config{ProductName: "Late",
			App: core.AppConfig{WithGlobalTauri: true, Windows: []core.WindowOptions{window("configured")}}}))
		_ = first()
		return func() {
			l.check(a.Configure(core.Config{ProductName: "Later"}))
			l.note("running")
			a.Quit()
		}, nil
	}, []string{"new first", "destroyed first", "running", "destroyed configured", "returned"}},
}

func window(label string) core.WindowOptions {
	hidden := false
	return core.WindowOptions{Label: label, URL: "about:blank", Visible: &hidden}
}

func (l *Lifecycle) check(err error) {
	if err != nil {
		l.note("%v", err)
	}
}

func (l *Lifecycle) create(a LifecycleApp, label string) (func() error, error) {
	closeWindow, err := a.Create(window(label))
	if err != nil {
		l.note("no %s: %v", label, err)
		return nil, err
	}
	l.note("new %s", label)
	return closeWindow, nil
}

// LifecycleScenes are the names for Play. Each needs an application of its own.
func LifecycleScenes() []string {
	var names []string
	for _, s := range scenes {
		names = append(names, s.name)
	}
	return names
}

// Play runs a scene on the main thread and compares its trace.
func (l *Lifecycle) Play(name string, a LifecycleApp) error {
	i := slices.IndexFunc(scenes, func(s scene) bool { return s.name == name })
	if i < 0 {
		return fmt.Errorf("no scene %q", name)
	}
	l.asked = make(chan struct{}, 1)
	running, err := scenes[i].play(l, a)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if running == nil {
			return
		}
		// Not from the main thread, where one backend runs it at once.
		turns := make(chan struct{})
		a.Async(func() { close(turns) })
		<-turns
		running()
	}()
	if err := a.Run(); err != nil {
		return err
	}
	l.note("returned")
	<-done
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Equal(l.trace, scenes[i].want) {
		return fmt.Errorf("got  %q\nwant %q", l.trace, scenes[i].want)
	}
	return nil
}
