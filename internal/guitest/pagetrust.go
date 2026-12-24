//go:build !gate4

package guitest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/invokekey"
)

// PageWindow is a window of the runtime under test.
type PageWindow interface {
	LoadHTML(html, baseURL string) error
	LoadURL(rawURL string) error
	Eval(js string) error
}

// PageTrust checks in a real webview which pages count as the application's
// own. The application under test has no policy, so its own commands run for
// its own pages and are refused for all others.
type PageTrust struct {
	// FramesReport is set when the webview delivers messages of frames.
	FramesReport bool
	// SkipFrames leaves the frame out, for a webview whose messages do not
	// name their frame.
	SkipFrames bool

	mu      sync.Mutex
	ran     map[string]int
	answers []string // what the packaged page reported
	log     strings.Builder
}

// The commands the pages send, one per page.
const (
	fromDocument  = "trust_document"
	fromFrame     = "trust_frame"
	frameFinished = "trust_frame_finished"
	fromBlank     = "trust_blank"
	fromSite      = "trust_site"
	fromSecond    = "trust_second_document"
	fromLeaving   = "trust_leaving"
	fromRequests  = "trust_requests"
	byRequest     = "trust_by_request"
	byNavigation  = "trust_by_navigation"
)

// Bind registers the commands with bind, which is App.Bind.
func (p *PageTrust) Bind(bind func(cmd string, h func(context.Context, json.RawMessage) (any, error))) {
	p.bindAnswers(bind)
	for _, cmd := range []string{fromDocument, fromFrame, frameFinished, fromBlank, fromSite, fromSecond, fromLeaving, fromRequests, byRequest, byNavigation} {
		bind(cmd, func(context.Context, json.RawMessage) (any, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.ran == nil {
				p.ran = map[string]int{}
			}
			p.ran[cmd]++
			return nil, nil
		})
	}
}

// Write receives the log of the application.
func (p *PageTrust) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.log.Write(b)
}

func (p *PageTrust) runs(cmd string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ran[cmd]
}

func (p *PageTrust) refused(cmd string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, line := range strings.Split(p.log.String(), "\n") {
		if strings.Contains(line, "ipc_permission_denied") && strings.Contains(line, `"cmd":"`+cmd+`"`) {
			return true
		}
	}
	return false
}

// refusedRequest reports whether a request for cmd arrived and was refused.
func (p *PageTrust) refusedRequest(cmd string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, line := range strings.Split(p.log.String(), "\n") {
		if strings.Contains(line, "ipc_request_refused") && strings.Contains(line, cmd) {
			return true
		}
	}
	return false
}

// ownOrigin is the origin of the application's pages.
func ownOrigin() string {
	if runtime.GOOS == "windows" {
		return "http://gouri.localhost"
	}
	return "gouri://localhost"
}

// post is JavaScript that sends cmd past the bridge. It knows the invoke key, so
// that only the page decides.
func post(cmd string) string {
	return `(function () {
  var m = JSON.stringify({ id: "` + cmd + `", cmd: "` + cmd + `", args: {}, ` + invokekey.Field + `: "` + invokekey.Value() + `" });
  var h = window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.gouri;
  if (h) { h.postMessage(m); } else { window.chrome.webview.postMessage(m); }
})();`
}

// Check drives w, a window without a page, through the pages.
func (p *PageTrust) Check(w PageWindow) error {
	own := ownOrigin()
	site := map[string]string{
		"/": post(fromSite),
		// Goes on sending while another page is on its way.
		"/stays": `setInterval(function () { ` + post(fromLeaving) + ` }, 5);`,
		// Goes to a page of the application itself and sends at once.
		"/leaves": `location.href = "` + own + `/"; for (var i = 0; i < 50; i++) { ` + post(fromLeaving) + ` }`,
		// Requests that name no sender.
		"/requests": `document.addEventListener("DOMContentLoaded", function () {
  var url = "` + own + `/__ipc__/` + byRequest + `?id=1&w=main&a=%7B%7D";
  new Image().src = url;
  var f = document.createElement("iframe");
  f.src = url;
  document.body.appendChild(f);
  setTimeout(function () { ` + post(fromRequests) + ` }, 500);
});`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(rw, "<!doctype html><script>"+site[r.URL.Path]+"</script><body></body>")
	}))
	defer srv.Close()

	// A document the application loads itself, with a blank frame in it. The
	// mark in window tells later scripts that this document is still shown.
	inFrame, _ := json.Marshal(post(fromFrame))
	document := `<!doctype html><body><script>
window.ownDocument = true;
` + post(fromDocument) + `
var f = document.createElement("iframe");
document.body.appendChild(f);
try { f.contentWindow.eval(` + string(inFrame) + `); } catch (e) {}
setTimeout(function () { ` + post(frameFinished) + ` }, 300);
</script></body>`
	// Another document right before it: the webview may announce the first load
	// only after the application asked for the second.
	if err := w.LoadHTML("<!doctype html>", ""); err != nil {
		return err
	}
	if err := w.LoadHTML(document, ""); err != nil {
		return err
	}
	if !until(func() bool { return p.runs(fromDocument) == 1 && p.runs(frameFinished) == 1 }) {
		return errors.New("a document loaded with LoadHTML cannot call the application")
	}
	if p.FramesReport && !until(func() bool { return p.refused(fromFrame) }) {
		return errors.New("the message of the blank frame was not refused")
	}
	if !p.SkipFrames && p.runs(fromFrame) != 0 {
		return errors.New("a blank frame counts as the document of the application")
	}

	// The same window shows about:blank, which nobody loaded with LoadHTML.
	if err := w.LoadURL("about:blank"); err != nil {
		return err
	}
	if !until(func() bool {
		_ = w.Eval("if (!window.ownDocument) { " + post(fromBlank) + " }")
		return p.refused(fromBlank) || p.runs(fromBlank) != 0
	}) {
		return errors.New("about:blank did not send its message")
	}
	if p.runs(fromBlank) != 0 {
		return errors.New("about:blank counts as the document of the application")
	}

	// A page of another server.
	if err := w.LoadURL(srv.URL + "/"); err != nil {
		return err
	}
	if !until(func() bool { return p.refused(fromSite) || p.runs(fromSite) != 0 }) {
		return errors.New("the page of another site did not send its message")
	}
	if p.runs(fromSite) != 0 {
		return errors.New("a page of another site may call the application")
	}

	// Such a page starts a navigation to the application and goes on sending, or
	// the application starts it. The address the webview reports is the
	// application's then, but the page is not.
	if err := w.LoadURL(srv.URL + "/stays"); err != nil {
		return err
	}
	if !until(func() bool { return p.refused(fromLeaving) || p.runs(fromLeaving) != 0 }) {
		return errors.New("the page that goes on sending did not send its message")
	}
	if err := w.LoadURL(own + "/"); err != nil {
		return err
	}
	time.Sleep(time.Second)
	if err := w.LoadURL(srv.URL + "/leaves"); err != nil {
		return err
	}
	time.Sleep(time.Second)
	if p.runs(fromLeaving) != 0 {
		return errors.New("a page of another site may call the application while another page is loading")
	}

	// Images, frames and navigations name no sender.
	if err := w.LoadURL(srv.URL + "/requests"); err != nil {
		return err
	}
	if !until(func() bool { return p.refused(fromRequests) || p.runs(fromRequests) != 0 }) {
		return errors.New("the page with the requests did not finish")
	}
	if err := w.LoadURL(own + "/__ipc__/" + byNavigation + "?id=2&w=main&a=%7B%7D"); err != nil {
		return err
	}
	if !until(func() bool { return p.refusedRequest(byNavigation) || p.runs(byNavigation) != 0 }) {
		return errors.New("the navigation to a command did not arrive")
	}
	if p.runs(byRequest) != 0 || p.runs(byNavigation) != 0 {
		return errors.New("a request without a sender ran a command")
	}

	if err := p.checkAnswers(w); err != nil {
		return err
	}

	// The next document of the application is its own again.
	if err := w.LoadHTML("<!doctype html><script>"+post(fromSecond)+"</script>", ""); err != nil {
		return err
	}
	if !until(func() bool { return p.runs(fromSecond) == 1 }) {
		return errors.New("a second document loaded with LoadHTML cannot call the application")
	}
	return nil
}

// Log returns the log of the application, for the message of a failed test.
func (p *PageTrust) Log() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.log.String()
}

func until(cond func() bool) bool {
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}
