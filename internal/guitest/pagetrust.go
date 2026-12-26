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
	// Key returns the invoke key of the application.
	Key func() string
	// FramesReport is set when messages of frames arrive.
	FramesReport bool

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
	fromArrived   = "trust_arrived"
)

// Bind registers the commands with bind, which is App.Bind.
func (p *PageTrust) Bind(bind func(cmd string, h func(context.Context, json.RawMessage) (any, error))) {
	p.bindAnswers(bind)
	for _, cmd := range []string{fromDocument, fromFrame, frameFinished, fromBlank, fromSite, fromSecond, fromLeaving, fromRequests, byRequest, byNavigation, fromArrived} {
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

// ownOrigin is the origin of the application's pages.
func ownOrigin() string {
	if runtime.GOOS == "windows" {
		return "http://gouri.localhost"
	}
	return "gouri://localhost"
}

// own is JavaScript that sends cmd as a page of the application does.
func own(cmd string) string {
	return `window.__TAURI_INTERNALS__.invoke("` + cmd + `").catch(function () {});`
}

// post is JavaScript that sends cmd past the script of the application, which other pages may not have. It knows the
// invoke key, so that only the page decides. If the script is there, it sends cmd too.
func (p *PageTrust) post(cmd string) string {
	return p.message(cmd) + ` if (window.__TAURI_INTERNALS__) { ` + own(cmd) + ` }`
}

func (p *PageTrust) message(cmd string) string {
	key, _ := json.Marshal(p.Key())
	return `(function () {
  var w = window.webkit && window.webkit.messageHandlers;
  var h = w ? w.ipc : window.chrome.webview;
  h.postMessage(JSON.stringify({ cmd: "` + cmd + `", callback: 1, error: 2, payload: {}, options: {}, __TAURI_INVOKE_KEY__: ` + string(key) + ` }));
})();`
}

// refuses waits for the answer to cmd, which must be a refusal.
func (p *PageTrust) refuses(cmd string) (refused bool, err error) {
	if !until(func() bool { return p.refused(cmd) || p.runs(cmd) != 0 }) {
		return false, fmt.Errorf("%s was not sent", cmd)
	}
	return p.runs(cmd) == 0, nil
}

// arrives waits until w shows the application's own page. Asked for the next page before that, the engine may drop
// either of the two.
func (p *PageTrust) arrives(w PageWindow) error {
	before := p.runs(fromArrived)
	if !until(func() bool {
		_ = w.Eval(`if (location.href.startsWith("` + ownOrigin() + `/") && !window.arrived) { window.arrived = true; ` + own(fromArrived) + ` }`)
		return p.runs(fromArrived) != before
	}) {
		return errors.New("the application's own page did not arrive")
	}
	return nil
}

// Check drives w, a window without a page, through the pages.
func (p *PageTrust) Check(w PageWindow) error {
	scheme := "ipc://localhost/"
	if runtime.GOOS == "windows" {
		scheme = "http://ipc.localhost/"
	}
	site := map[string]string{
		"/": p.post(fromSite),
		// Goes on sending while another page is on its way. It waits when 20 calls have no answer: a busy machine
		// that handles fewer than it sends would never get to that page.
		"/stays": `var open = 0;
setInterval(function () {
  if (open >= 20) return;
  if (window.__TAURI_INTERNALS__) {
    open++;
    window.__TAURI_INTERNALS__.invoke("` + fromLeaving + `").catch(function () {}).then(function () { open--; });
  }
  ` + p.message(fromLeaving) + `
}, 5);`,
		// Goes to a page of the application itself and sends at once.
		"/leaves": `location.href = "` + ownOrigin() + `/"; for (var i = 0; i < 50; i++) { ` + p.post(fromLeaving) + ` }`,
		// Requests that name no sender.
		"/requests": `document.addEventListener("DOMContentLoaded", function () {
  ["` + scheme + byRequest + `", "` + ownOrigin() + `/__ipc__/` + byRequest + `?id=1&w=main&a=%7B%7D"].forEach(function (url) {
    new Image().src = url;
    var f = document.createElement("iframe");
    f.src = url;
    document.body.appendChild(f);
    fetch(url, { method: "POST", body: "{}" }).catch(function () {});
  });
  setTimeout(function () { ` + p.post(fromRequests) + ` }, 500);
});`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(rw, "<!doctype html><script>"+site[r.URL.Path]+"</script><body></body>")
	}))
	defer srv.Close()

	// A document the application loads itself, with a blank frame in it. The
	// mark in window tells later scripts that this document is still shown.
	inFrame, _ := json.Marshal(p.post(fromFrame))
	document := `<!doctype html><body><script>
window.ownDocument = true;
` + own(fromDocument) + `
var f = document.createElement("iframe");
document.body.appendChild(f);
try { f.contentWindow.eval(` + string(inFrame) + `); } catch (e) {}
setTimeout(function () { ` + own(frameFinished) + ` }, 300);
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
	if p.runs(fromFrame) != 0 {
		return errors.New("a blank frame counts as the document of the application")
	}

	// The same window shows about:blank, which nobody loaded with LoadHTML.
	if err := w.LoadURL("about:blank"); err != nil {
		return err
	}
	if !until(func() bool {
		_ = w.Eval("if (!window.ownDocument) { " + p.post(fromBlank) + " }")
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
	if ok, err := p.refuses(fromSite); err != nil || !ok {
		return errors.Join(errors.New("a page of another site may call the application, or did not try"), err)
	}

	// Such a page starts a navigation to the application and goes on sending, or
	// the application starts it. The address the webview reports is the
	// application's then, but the page is not.
	if err := w.LoadURL(srv.URL + "/stays"); err != nil {
		return err
	}
	if _, err := p.refuses(fromLeaving); err != nil {
		return err
	}
	if err := w.LoadURL(ownOrigin() + "/"); err != nil {
		return err
	}
	if err := p.arrives(w); err != nil {
		return err
	}
	if err := w.LoadURL(srv.URL + "/leaves"); err != nil {
		return err
	}
	if err := p.arrives(w); err != nil {
		return err
	}
	if p.runs(fromLeaving) != 0 {
		return errors.New("a page of another site may call the application while another page is loading")
	}

	// Images, frames, navigations and requests of another site name no sender.
	if err := w.LoadURL(srv.URL + "/requests"); err != nil {
		return err
	}
	if _, err := p.refuses(fromRequests); err != nil {
		return err
	}
	for _, url := range []string{scheme + byNavigation, ownOrigin() + "/__ipc__/" + byNavigation + "?id=2&w=main&a=%7B%7D"} {
		if err := w.LoadURL(url); err != nil {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}
	if p.runs(byRequest) != 0 || p.runs(byNavigation) != 0 {
		return errors.New("a request without a sender ran a command")
	}

	if err := p.checkAnswers(w); err != nil {
		return err
	}

	// The next document of the application is its own again.
	if err := w.LoadHTML("<!doctype html><script>"+own(fromSecond)+"</script>", ""); err != nil {
		return err
	}
	if !until(func() bool { return p.runs(fromSecond) == 1 }) {
		return errors.New("a second document loaded with LoadHTML cannot call the application")
	}
	return nil
}

// Log returns the end of the log of the application, for the message of a failed test.
func (p *PageTrust) Log() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	lines := strings.Split(p.log.String(), "\n")
	return strings.Join(lines[max(0, len(lines)-20):], "\n")
}

func until(cond func() bool) bool {
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}
