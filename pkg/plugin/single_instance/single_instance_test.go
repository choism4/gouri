package single_instance_test

import (
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin/single_instance"
)

func TestSocketPathAvoidsMacOSSunPathLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sun_path limit applies to Unix domain sockets")
	}
	longDir := filepath.Join(t.TempDir(), strings.Repeat("nested-dir-segment-", 6))
	longID := "com.example." + strings.Repeat("very-long-application-identifier-", 4)

	sock1 := single_instance.SocketPathFor(longDir, longID)
	if len(sock1) >= 104 {
		t.Fatalf("SocketPathFor length = %d (%q), must be < 104 for macOS sun_path", len(sock1), sock1)
	}

	sock2 := single_instance.SocketPathFor(longDir+"-other", longID)
	if sock1 == sock2 {
		t.Fatalf("expected distinct long dirs to produce distinct socket paths, both got %q", sock1)
	}
}

func TestSingleInstanceLockAndArgForwarding(t *testing.T) {
	dir := t.TempDir()
	id := "com.example.gouri.singleinstance.test"

	receivedCh := make(chan single_instance.SecondInstancePayload, 4)
	primaryGuard, primary, err := single_instance.Acquire(
		id,
		single_instance.WithDir(dir),
		single_instance.WithArgs([]string{"app", "--first"}),
		single_instance.WithCwd("/primary"),
		single_instance.WithOnSecondInstance(func(args []string, cwd string) {
			receivedCh <- single_instance.SecondInstancePayload{Args: args, Cwd: cwd}
		}),
	)
	if err != nil {
		t.Fatalf("primary Acquire() error: %v", err)
	}
	if !primary || primaryGuard == nil {
		t.Fatalf("expected primary=true and non-nil guard, got primary=%v guard=%v", primary, primaryGuard)
	}
	t.Cleanup(func() { _ = primaryGuard.Close() })

	if runtime.GOOS != "windows" && len(primaryGuard.SocketPath()) >= 104 {
		t.Fatalf("socket path %q exceeds 104 bytes", primaryGuard.SocketPath())
	}

	// Second instance forwards args + cwd to primary and returns primary=false.
	wantArgs := []string{"app", "--open", "myapp://doc/123"}
	wantCwd := "/workspace/project"
	secGuard, secPrimary, err := single_instance.Acquire(
		id,
		single_instance.WithDir(dir),
		single_instance.WithArgs(wantArgs),
		single_instance.WithCwd(wantCwd),
		single_instance.WithDialTimeout(2*time.Second),
	)
	if err != nil {
		t.Fatalf("secondary Acquire() error: %v", err)
	}
	if secPrimary || secGuard != nil {
		t.Fatalf("expected secondary primary=false guard=nil, got primary=%v guard=%v", secPrimary, secGuard)
	}

	select {
	case got := <-receivedCh:
		if !reflect.DeepEqual(got.Args, wantArgs) {
			t.Fatalf("forwarded args = %v, want %v", got.Args, wantArgs)
		}
		if got.Cwd != wantCwd {
			t.Fatalf("forwarded cwd = %q, want %q", got.Cwd, wantCwd)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for forwarded second-instance args")
	}

	// Releasing primary allows a new instance to become primary.
	if err := primaryGuard.Close(); err != nil {
		t.Fatalf("primary Close() error: %v", err)
	}

	nextGuard, nextPrimary, err := single_instance.Acquire(id, single_instance.WithDir(dir))
	if err != nil {
		t.Fatalf("re-Acquire() after Close error: %v", err)
	}
	if !nextPrimary || nextGuard == nil {
		t.Fatalf("expected next instance to become primary after Close")
	}
	_ = nextGuard.Close()
}

type mockApp struct {
	mu     sync.Mutex
	events []struct {
		name    string
		payload any
	}
}

func (m *mockApp) Configure(core.Config) error                          { return nil }
func (m *mockApp) Bind(string, core.InvokeHandler)                      {}
func (m *mockApp) BindStruct(any) error                                 { return nil }
func (m *mockApp) CreateWindow(core.WindowOptions) (core.Window, error) { return nil, nil }
func (m *mockApp) Run() error                                           { return nil }
func (m *mockApp) Quit()                                                {}
func (m *mockApp) Emit(event string, payload any) error {
	m.mu.Lock()
	m.events = append(m.events, struct {
		name    string
		payload any
	}{name: event, payload: payload})
	m.mu.Unlock()
	return nil
}

func TestSingleInstancePluginEmitsAppEvent(t *testing.T) {
	dir := t.TempDir()
	id := "com.example.gouri.plugin.test"

	app := &mockApp{}
	gotCb := make(chan []string, 1)
	p := single_instance.NewPlugin(
		id,
		single_instance.WithDir(dir),
		single_instance.WithOnSecondInstance(func(args []string, _ string) {
			gotCb <- args
		}),
	)
	if p.Name() != single_instance.PluginName {
		t.Fatalf("Name() = %q, want %q", p.Name(), single_instance.PluginName)
	}
	if err := p.Register(app); err != nil {
		t.Fatalf("Register() error: %v", err)
	}
	primary, err := p.Acquire()
	if err != nil || !primary {
		t.Fatalf("Acquire() = (%v, %v), want (true, nil)", primary, err)
	}
	t.Cleanup(func() { _ = p.Close() })

	_, secPrimary, err := single_instance.Acquire(
		id,
		single_instance.WithDir(dir),
		single_instance.WithArgs([]string{"app", "file.txt"}),
		single_instance.WithCwd("/tmp"),
	)
	if err != nil || secPrimary {
		t.Fatalf("secondary Acquire() = (%v, %v), want (false, nil)", secPrimary, err)
	}

	select {
	case args := <-gotCb:
		if !reflect.DeepEqual(args, []string{"app", "file.txt"}) {
			t.Fatalf("callback args = %v", args)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for plugin callback")
	}

	// Wait briefly for Emit to complete right after callback.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		n := len(app.events)
		app.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	app.mu.Lock()
	defer app.mu.Unlock()
	if len(app.events) != 1 || app.events[0].name != single_instance.EventSecondInstance {
		t.Fatalf("unexpected app events: %+v", app.events)
	}
}

func TestSingleInstanceRegisterAndAcquire(t *testing.T) {
	dir := t.TempDir()
	id := "com.example.gouri.singleinstance.registeracquire"
	app := &mockApp{}

	p := single_instance.NewPlugin(id, single_instance.WithDir(dir))
	primary, err := p.RegisterAndAcquire(app)
	if err != nil || !primary {
		t.Fatalf("RegisterAndAcquire() = (%v, %v), want (true, nil)", primary, err)
	}
	t.Cleanup(func() { _ = p.Close() })

	// Calling RegisterAndAcquire again on nil app rejects cleanly.
	pNil := single_instance.NewPlugin(id, single_instance.WithDir(dir))
	if _, err := pNil.RegisterAndAcquire(nil); err == nil {
		t.Fatal("expected error for RegisterAndAcquire(nil)")
	}
}

// Closing the primary while it is still serving a second instance must not hang:
// the listener has to be woken even though the pipe/socket is busy at that moment.
func TestSingleInstanceCloseWhileServingSecondInstance(t *testing.T) {
	dir := t.TempDir()
	id := "com.example.gouri.singleinstance.closebusy"

	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	primaryGuard, primary, err := single_instance.Acquire(
		id,
		single_instance.WithDir(dir),
		single_instance.WithOnSecondInstance(func([]string, string) {
			entered <- struct{}{}
			<-release
		}),
	)
	if err != nil || !primary {
		t.Fatalf("primary Acquire() = (%v, %v)", primary, err)
	}

	go func() {
		_, _, _ = single_instance.Acquire(id, single_instance.WithDir(dir), single_instance.WithDialTimeout(2*time.Second))
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("second instance never reached the primary")
	}

	closed := make(chan error, 1)
	go func() { closed <- primaryGuard.Close() }()
	time.Sleep(100 * time.Millisecond) // Close is now racing the busy listener
	close(release)

	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Guard.Close() hung while a second instance was being served")
	}

	next, nextPrimary, err := single_instance.Acquire(id, single_instance.WithDir(dir))
	if err != nil || !nextPrimary {
		t.Fatalf("re-Acquire() after Close = (%v, %v)", nextPrimary, err)
	}
	_ = next.Close()
}
