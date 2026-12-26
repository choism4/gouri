//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/choism4/gouri/internal/desktopadapter"
)

type stoppedTask struct {
	task  SchemeTask
	stops int
}

func (h *stoppedTask) StartURLSchemeTask(t SchemeTask) { h.task = t }
func (h *stoppedTask) StopURLSchemeTask(SchemeTask)    { h.stops++ }

func TestPendingSchemeStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		window, closeWindow := context.WithCancel(context.Background())
		pending, stop := context.WithCancel(window)
		ctx := context.WithValue(window, (*desktopadapter.AsyncSchemeHandler)(nil), pending)
		h := &stoppedTask{}
		var queue []func()
		handle := made().tasksOn(h, func(f func()) { queue = append(queue, f) })
		handle(ctx, "GET", "probe://localhost/", nil, nil, func(int, map[string]string, []byte) {})
		stop()
		synctest.Wait()
		if h.task.Respond(200, nil, nil) == nil {
			t.Error("accepted a reply while the stop was queued")
		}
		closeWindow()
		synctest.Wait()
		for _, f := range queue {
			f()
		}
		if h.stops != 1 {
			t.Errorf("got %d stops, want one", h.stops)
		}
	})
}

type panics struct{}

func (panics) StartURLSchemeTask(SchemeTask) { panic("no such row") }
func (panics) StopURLSchemeTask(SchemeTask)  {}

// The page only gets the status 500, so the log has to say why.
func TestAPanicOfASchemeHandlerIsLogged(t *testing.T) {
	var log bytes.Buffer
	a := &App{}
	a.set.logger = slog.New(slog.NewTextHandler(&log, nil))
	defer func() {
		if r := recover(); r != "no such row" {
			t.Errorf("the adapter, which answers 500, got %v", r)
		}
		if got := log.String(); !strings.Contains(got, "probe://localhost/x") || !strings.Contains(got, "no such row") {
			t.Errorf("the log says %q", got)
		}
	}()
	a.tasks(panics{})(context.Background(), "GET", "probe://localhost/x", nil, nil, func(int, map[string]string, []byte) {})
}
