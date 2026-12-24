package linux

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

// RunPageTrustChild runs guitest.PageTrust in a process of its own.
func RunPageTrustChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pages := &guitest.PageTrust{SkipFrames: true}
	app, err := NewApp(WithLogger(slog.New(slog.NewJSONHandler(pages, nil))), WithAssetProvider("gouri", pages.Assets()), WithSmokeTest(100*time.Second))
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	pages.Bind(func(cmd string, h func(context.Context, json.RawMessage) (any, error)) { app.Bind(cmd, h) })
	w, err := app.CreateWindow(core.WindowOptions{Label: "main", Width: 320, Height: 200})
	if err != nil {
		fmt.Fprintln(os.Stderr, "create window:", err)
		return 2
	}
	result := make(chan error, 1)
	loopRuns := make(chan struct{})
	DispatchMainAsync(func() { close(loopRuns) })
	go func() {
		defer app.Quit()
		<-loopRuns // until then a call from here would not go to the main thread
		result <- pages.Check(w.(*Window))
	}()
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 1
	}
	select {
	case err = <-result:
	default:
		err = fmt.Errorf("the application ended before the check")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n%s", err, pages.Log())
		return 1
	}
	fmt.Println("PAGE_TRUST_OK")
	return 0
}
