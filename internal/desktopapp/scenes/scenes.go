//go:build (darwin && !ios) || windows || (linux && !android)

// Package scenes plays an application of internal/desktopapp in real windows and checks what it does. The packages
// pkg/runtime/darwin, linux and windows run the same scenes, because they offer the same application.
//
// A process has one application, and the desktop systems want its main thread. So every scene is a process of its own:
// the test binary starts itself again, and Main plays the scene there.
package scenes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

const env = "GOURI_SCENE"

// marker is the last line of a scene that went well.
const marker = "\nscene: ok"

// limit ends an application that hangs.
const limit = 80 * time.Second

// Main is the TestMain of a package that uses Run. own are its scenes beside those of this package.
func Main(m *testing.M, own map[string]func() error) {
	name := os.Getenv(env)
	if name == "" {
		os.Exit(m.Run())
	}
	play := all[name]
	if play == nil {
		play = own[name]
	}
	if play == nil {
		play = func() error { return errors.New("there is no such scene") }
	}
	if err := play(); err != nil {
		fmt.Println("\nscene:", name+":", err)
		os.Exit(1)
	}
	fmt.Println(marker)
	os.Exit(0)
}

// Run plays the scene and returns what it wrote.
func Run(t *testing.T, name string, environment ...string) string {
	t.Helper()
	return RunFor(t, limit, name, environment...)
}

// RunFor is Run for a scene that takes longer. It must raise the limit of Play itself, with WithSmokeTest.
func RunFor(t *testing.T, limit time.Duration, name string, environment ...string) string {
	t.Helper()
	guitest.Require(t)
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("there is no display") // the job with one refuses a skipped test
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit+30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	cmd.Env = append(append(os.Environ(), env+"="+name, "GOTRACEBACK=all"), environment...)
	if runtime.GOOS != "windows" {
		// A process that hangs so that its own limit does not end it writes its goroutines.
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGQUIT) }
		cmd.WaitDelay = 10 * time.Second
	}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), marker) {
		t.Fatalf("scene %q: %v\n%s", name, err, out)
	}
	return string(out)
}

// Log keeps what an application logs.
type Log struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *Log) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(b)
}

func (l *Log) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// Play makes an application, calls prepare on the main goroutine and plays while its loop runs. A hidden window keeps
// it alive meanwhile. A panic that the application logs is an error too. The application runs as in a smoke test, where
// Window.Focus does nothing.
func Play(prepare func(*desktopapp.App) error, play func(*desktopapp.App) error, opts ...desktopapp.Option) error {
	return PlayWithFocus(prepare, play, append([]desktopapp.Option{desktopapp.WithSmokeTest(limit)}, opts...)...)
}

// PlayWithFocus is Play for a scene that looks at Window.Focus. Only Run ends an application that hangs then.
func PlayWithFocus(prepare func(*desktopapp.App) error, play func(*desktopapp.App) error, opts ...desktopapp.Option) error {
	log := &Log{}
	opts = append([]desktopapp.Option{
		desktopapp.WithLogger(slog.New(slog.NewJSONHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))),
	}, opts...)
	app, err := desktopapp.New(publicassets.Serve, opts...)
	if err != nil {
		return err
	}
	if prepare != nil {
		if err := prepare(app); err != nil {
			return err
		}
	}
	if _, err := app.CreateWindow(core.WindowOptions{Label: "keep", URL: "about:blank", Width: 200, Height: 120, Visible: Hidden()}); err != nil {
		return err
	}
	result := make(chan error, 1)
	go func() {
		defer app.Quit()
		defer func() {
			if r := recover(); r != nil {
				result <- fmt.Errorf("panic: %v", r)
			}
		}()
		app.DispatchMainSync(func() {}) // from here on the loop turns
		result <- play(app)
	}()
	err = app.Run()
	select {
	case e := <-result:
		err = errors.Join(e, err)
	case <-time.After(5 * time.Second):
		err = errors.Join(errors.New("the application ended before the scene"), err)
	}
	if strings.Contains(log.String(), `"panic"`) {
		err = errors.Join(err, errors.New("a panic was logged"))
	}
	if err != nil {
		return fmt.Errorf("%w\n%s", err, log)
	}
	return nil
}

// Hidden is for WindowOptions.Visible.
func Hidden() *bool { return new(bool) }

// Until waits for cond.
func Until(what string, cond func() bool) error { return Within(20*time.Second, what, cond) }

// Within is Until with a limit of its own.
func Within(limit time.Duration, what string, cond func() bool) error {
	for end := time.Now().Add(limit); ; time.Sleep(10 * time.Millisecond) {
		if cond() {
			return nil
		}
		if time.Now().After(end) {
			return errors.New("waited in vain for: " + what)
		}
	}
}
