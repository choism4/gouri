//go:build !gate4

// The harness in e2e/gate4 is also built against the sources of an older release, which lack
// what this file needs.

package guitest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const answersReport = "answers_report"

// answerSizes are the answers a page asks for: one that fits in a message, one
// that is fetched from the response store on the message route, and bytes.
var answerSizes = map[string]int{"answers_small": 2, "answers_large": 40000, "answers_bytes": 3}

// answersPage calls every command twice: with direct requests, and in messages
// whose large answers are fetched.
const answersPage = `<!doctype html><script>
(async function () {
  var requests = [], realFetch = window.fetch;
  window.fetch = function (url) {
    return realFetch.apply(window, arguments).then(function (res) {
      requests.push(new URL(url).pathname.split("/")[1] + " " + res.status);
      return res;
    }, function (e) { requests.push("failed: " + e); throw e; });
  };
  async function ask(cmd) {
    try {
      var v = await window.__TAURI_INTERNALS__.invoke(cmd);
      return v instanceof ArrayBuffer ? "bytes " + v.byteLength : "text " + v.length;
    } catch (e) { return "failed: " + e; }
  }
  var out = [];
  for (var direct of [true, false]) {
    window.__GOURI_INTERNALS__.directIPC = direct;
    for (var cmd of ["answers_small", "answers_large", "answers_bytes"]) {
      requests = [];
      var got = await ask(cmd);
      out.push(cmd + (direct ? " direct" : " message") + ": " + got + " [" + requests.join(", ") + "]");
    }
  }
  window.__TAURI_INTERNALS__.invoke("` + answersReport + `", { out: out });
})();
</script>`

var wantAnswers = []string{
	"answers_small direct: text 2 [__ipc__ 200]",
	"answers_large direct: text 40000 [__ipc__ 200]",
	"answers_bytes direct: bytes 3 [__ipc__ 200]",
	"answers_small message: text 2 []",
	"answers_large message: text 40000 [__ipc_res__ 200]",
	"answers_bytes message: bytes 3 [__ipc_res__ 200]",
}

// Assets serves the page that checkAnswers opens. Pass it to WithAssetProvider
// for the scheme gouri.
func (p *PageTrust) Assets() core.AssetProvider { return answersAssets{} }

type answersAssets struct{}

func (answersAssets) ServeAsset(path string) ([]byte, string, error) {
	if strings.HasSuffix(path, "answers.html") {
		return []byte(answersPage), "text/html; charset=utf-8", nil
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

// checkAnswers opens a page at the address a packaged application uses and
// checks that every kind of answer reaches it by the direct route and that each
// command runs once per call. A development server cannot show a fault here: its
// pages have another origin than the routes, so their requests always name it.
func (p *PageTrust) checkAnswers(w PageWindow) error {
	if err := w.LoadURL(ownOrigin() + "/answers.html"); err != nil {
		return err
	}
	if !until(func() bool { return p.runs(answersReport) != 0 }) {
		return errors.New("the packaged page did not report its answers")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if got, want := strings.Join(p.answers, "\n"), strings.Join(wantAnswers, "\n"); got != want {
		return fmt.Errorf("answers of the packaged page:\n%s\nwant:\n%s", got, want)
	}
	for cmd := range answerSizes {
		if p.ran[cmd] != 2 {
			return fmt.Errorf("%s ran %d times for two calls", cmd, p.ran[cmd])
		}
	}
	return nil
}
