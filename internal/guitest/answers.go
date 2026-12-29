//go:build !gate4

// The harness in e2e/gate4 is also built against the sources of an older release, which lack
// what this file needs.

package guitest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const answersReport = "answers_report"

// answerSizes are the answers a page asks for: one that fits in a message, one
// that is fetched from the response store on the message route, and bytes.
var answerSizes = map[string]int{"answers_small": 2, "answers_large": 40000, "answers_bytes": 3}

// answersPage calls every command. A page whose content policy blocks requests to the application gets the same answers
// in messages, where bytes are an array of numbers, as in Tauri.
const answersPage = `<!doctype html>%s<script>
(async function () {
  async function ask(cmd) {
    try {
      var v = await window.__TAURI_INTERNALS__.invoke(cmd);
      return v instanceof ArrayBuffer ? "bytes " + v.byteLength : Array.isArray(v) ? "numbers " + v.length : "text " + v.length;
    } catch (e) { return "failed: " + e; }
  }
  var out = [];
  for (var cmd of ["answers_small", "answers_large", "answers_bytes"]) {
    out.push(cmd + ": " + await ask(cmd));
  }
  window.__TAURI_INTERNALS__.invoke("` + answersReport + `", { out: out });
})();
</script>`

var wantAnswers = []string{"answers_small: text 2", "answers_large: text 40000", "answers_bytes: bytes 3"}

// Assets serves the page that checkAnswers opens. Pass it to WithAssetProvider
// for the scheme gouri.
func (p *PageTrust) Assets() core.AssetProvider { return answersAssets{} }

type answersAssets struct{}

func (answersAssets) ServeAsset(path string) ([]byte, string, error) {
	switch {
	case strings.HasSuffix(path, "answers.html"):
		return fmt.Appendf(nil, answersPage, ""), "text/html; charset=utf-8", nil
	case strings.HasSuffix(path, "blocked.html"):
		return fmt.Appendf(nil, answersPage, `<meta http-equiv="Content-Security-Policy" content="connect-src 'none'">`), "text/html; charset=utf-8", nil
	}
	return []byte("<!doctype html>"), "text/html; charset=utf-8", nil
}

func (p *PageTrust) bindAnswers(bind func(cmd string, h func(context.Context, json.RawMessage) (any, error))) {
	count := func(cmd string) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.ran == nil {
			p.ran = map[string]int{}
		}
		p.ran[cmd]++
	}
	for cmd, size := range answerSizes {
		bind(cmd, func(context.Context, json.RawMessage) (any, error) {
			count(cmd)
			if cmd == "answers_bytes" {
				return ipc.NewRawBinary(make([]byte, size), ""), nil
			}
			return strings.Repeat("x", size), nil
		})
	}
	bind(answersReport, func(_ context.Context, args json.RawMessage) (any, error) {
		var report struct {
			Out []string `json:"out"`
		}
		err := json.Unmarshal(args, &report)
		p.mu.Lock()
		p.answers = report.Out
		p.mu.Unlock()
		count(answersReport)
		return nil, err
	})
}

// checkAnswers opens pages at the address of a packaged application and checks that every kind of answer reaches them
// and that each command runs once per call.
func (p *PageTrust) checkAnswers(w PageWindow) error {
	for i, page := range []string{"/answers.html", "/blocked.html"} {
		want := strings.Join(wantAnswers, "\n")
		if i == 1 {
			want = strings.Replace(want, "bytes 3", "numbers 3", 1)
		}
		if err := w.LoadURL(ownOrigin() + page); err != nil {
			return err
		}
		if !until(func() bool { return p.runs(answersReport) == i+1 }) {
			return fmt.Errorf("%s did not report its answers (expected %d calls each, saw small=%d large=%d bytes=%d report=%d)",
				page, i+1, p.runs("answers_small"), p.runs("answers_large"), p.runs("answers_bytes"), p.runs(answersReport))
		}
		p.mu.Lock()
		got := strings.Join(p.answers, "\n")
		p.mu.Unlock()
		if got != want {
			return fmt.Errorf("answers of %s:\n%s\nwant:\n%s", page, got, want)
		}
		for cmd := range answerSizes {
			if n := p.runs(cmd); n != i+1 {
				return fmt.Errorf("%s ran %d times for %d calls", cmd, n, i+1)
			}
		}
	}
	return nil
}
