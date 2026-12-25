//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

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
