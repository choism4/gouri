//go:build darwin && !ios

package darwin

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func init() {
	registerNativeScenario("scheme_request_body", scenarioSchemeRequestBody)
	registerNativeScenario("scheme_respond_after_close", scenarioSchemeRespondAfterClose)
}

const schemeBodyPage = `<!doctype html><html><body><script>
(async function() {
  const enc = new TextEncoder();
  await fetch("probe://localhost/echo?kind=string", { method: "POST", body: "plain-text-body" });
  await fetch("probe://localhost/echo?kind=bytes", { method: "POST", body: enc.encode("typed-array-body") });
  const fd = new FormData();
  fd.append("field", "form-value");
  await fetch("probe://localhost/echo?kind=form", { method: "POST", body: fd });
  await fetch("probe://localhost/echo?kind=params", { method: "POST", body: new URLSearchParams({a: "1"}) });
  const f = document.createElement("form"); f.method = "post"; f.action = "probe://localhost/echo?kind=nav";
  const i = document.createElement("input"); i.name = "q"; i.value = "nav-value"; f.appendChild(i); document.body.appendChild(f); f.submit();
})();
</script></body></html>`

// Custom scheme handlers must see request bodies from fetch() and form posts.
// (WebKit itself drops Blob bodies for WKURLSchemeHandler requests: neither
// HTTPBody nor HTTPBodyStream is set, in wry as well, so Blob is not covered.)
func scenarioSchemeRequestBody(app *App, _ *slog.Logger) error {
	var mu sync.Mutex
	bodies := map[string]string{}
	app.RegisterSchemeHandler("probe", SchemeHandlerFunc(func(task SchemeTask) {
		u := task.URL()
		if strings.Contains(u, "/echo") {
			kind := u[strings.Index(u, "kind=")+len("kind="):]
			mu.Lock()
			bodies[kind] = string(task.Body())
			mu.Unlock()
			_ = task.Respond(200, map[string]string{"Content-Type": "text/plain", "Access-Control-Allow-Origin": "*"}, []byte("ok"))
			return
		}
		_ = task.Respond(200, map[string]string{"Content-Type": "text/html; charset=utf-8"}, []byte(schemeBodyPage))
	}))
	wc, err := app.CreateWindow(core.WindowOptions{Label: "scheme-body", Width: 300, Height: 200, URL: "probe://localhost/"})
	if err != nil {
		return err
	}
	ok := waitFor(10*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(bodies) == 5
	})
	mu.Lock()
	got := map[string]string{}
	for k, v := range bodies {
		got[k] = v
	}
	mu.Unlock()
	if !ok {
		return scenarioErrorf("only %d of 5 POST requests reached the scheme handler: %v", len(got), got)
	}
	want := map[string]string{"string": "plain-text-body", "bytes": "typed-array-body", "params": "a=1", "nav": "q=nav-value"}
	for k, v := range want {
		if got[k] != v {
			return scenarioErrorf("%s body = %q, want %q (all bodies: %v)", k, got[k], v, got)
		}
	}
	if !strings.Contains(got["form"], "form-value") {
		return scenarioErrorf("form body = %q, want multipart containing form-value", got["form"])
	}
	return wc.(*Window).Close()
}

// An asynchronous handler may answer after WebKit stopped the task because its
// window closed. Answering must be a no-op, never a message to a dead task.
func scenarioSchemeRespondAfterClose(app *App, _ *slog.Logger) error {
	pending := make(chan SchemeTask, 16)
	app.RegisterSchemeHandler("slow", SchemeHandlerFunc(func(task SchemeTask) {
		if strings.HasSuffix(task.URL(), "/") {
			_ = task.Respond(200, map[string]string{"Content-Type": "text/html"}, []byte(`<!doctype html><img src="slow://localhost/a.png"><img src="slow://localhost/b.png">`))
			return
		}
		pending <- task
	}))
	for i := 0; i < 3; i++ {
		wc, err := app.CreateWindow(core.WindowOptions{Label: "slow", Width: 200, Height: 150, URL: "slow://localhost/"})
		if err != nil {
			return err
		}
		var tasks []SchemeTask
		deadline := time.After(5 * time.Second)
		for len(tasks) < 2 {
			select {
			case task := <-pending:
				tasks = append(tasks, task)
			case <-deadline:
				return scenarioErrorf("image requests never reached the handler")
			}
		}
		if err := wc.(*Window).Close(); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond)
		objc.DispatchMainSync(func() {})
		for _, task := range tasks {
			_ = task.Respond(200, map[string]string{"Content-Type": "image/png"}, []byte("late"))
			task.Fail(nil)
		}
		time.Sleep(100 * time.Millisecond)
		objc.DispatchMainSync(func() {})
	}
	return nil
}

func TestDarwinSchemeHandlerReceivesRequestBodies(t *testing.T) {
	runNativeScenario(t, "scheme_request_body")
}

func TestDarwinSchemeRespondAfterWindowCloseIsSafe(t *testing.T) {
	runNativeScenario(t, "scheme_respond_after_close", "NSZombieEnabled=YES")
}

// WebKit can hand out a new WKURLSchemeTask at the address of a stopped one.
// Finishing the stale task must not unregister or over-release the new task.
func TestDarwinSchemeTaskAddressReuseKeepsNewTask(t *testing.T) {
	if err := objc.LoadFrameworks(); err != nil {
		t.Fatal(err)
	}
	objc.AutoreleasePool(func() {
		raw := pureobjc.ID(objc.Class("NSObject")).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		defer objc.Release(raw)

		stale := &darwinSchemeTask{rawTask: objc.Retain(raw)}
		registerSchemeTask(stale)
		stale.markStopped()

		fresh := &darwinSchemeTask{rawTask: objc.Retain(raw)}
		registerSchemeTask(fresh)
		before := objc.SendUintptr(raw, objc.Sel("retainCount"))

		// The stale task's queued response unwinds after the new task started.
		stale.releaseFromRegistry()

		schemeTaskMu.Lock()
		current := schemeActiveTask[raw]
		schemeTaskMu.Unlock()
		if current != fresh {
			t.Fatalf("stale task removed the live task from the registry (current=%p, fresh=%p)", current, fresh)
		}
		if after := objc.SendUintptr(raw, objc.Sel("retainCount")); after != before {
			t.Fatalf("stale task released the live task: retainCount %d -> %d", before, after)
		}
		if got := lookupSchemeTask(raw); got != fresh {
			t.Fatalf("lookupSchemeTask = %p, want fresh task %p", got, fresh)
		}
		fresh.markStopped()
		if lookupSchemeTask(raw) != nil {
			t.Fatal("stopped task still registered")
		}
	})
}

// WKDownload refuses to overwrite an existing file, so the default destination
// must not collide with a previous download of the same name.
func TestDarwinDefaultDownloadDestinationAvoidsExistingFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dl := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dl, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := defaultDownloadDestination("report.tar.gz"); got != filepath.Join(dl, "report.tar.gz") {
		t.Fatalf("first destination = %q", got)
	}
	for _, name := range []string{"report.tar.gz", "report (1).tar.gz"} {
		if err := os.WriteFile(filepath.Join(dl, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := defaultDownloadDestination("report.tar.gz"), filepath.Join(dl, "report (2).tar.gz"); got != want {
		t.Fatalf("destination with existing files = %q, want %q", got, want)
	}
	if err := os.WriteFile(filepath.Join(dl, "README"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := defaultDownloadDestination("README"), filepath.Join(dl, "README (1)"); got != want {
		t.Fatalf("extensionless destination = %q, want %q", got, want)
	}
}
