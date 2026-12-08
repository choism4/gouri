package linux

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// assetSchemeUnder serves Tauri's asset protocol for files under dir, the way
// protocol.AssetHandler does (which this package cannot import): the URL
// path minus its leading slash is the percent-decoded absolute path, and
// anything outside the scope is 403.
func assetSchemeUnder(dir string) SchemeHandlerFunc {
	return func(task SchemeTask) {
		u, err := url.Parse(task.URL())
		if err != nil {
			_ = task.Respond(400, nil, nil)
			return
		}
		p, err := url.PathUnescape(strings.TrimPrefix(u.EscapedPath(), "/"))
		if err != nil || !strings.HasPrefix(p, dir+"/") || strings.Contains(p, "..") {
			_ = task.Respond(403, map[string]string{"Content-Type": "text/plain"}, nil)
			return
		}
		data, err := os.ReadFile(p)
		if err != nil {
			_ = task.Respond(404, map[string]string{"Content-Type": "text/plain"}, nil)
			return
		}
		_ = task.Respond(200, map[string]string{"Content-Type": "audio/wav", "Content-Length": strconv.Itoa(len(data))}, data)
	}
}

// writeTestWAV writes one second of a 440 Hz tone as 8 kHz 16-bit mono PCM.
func writeTestWAV(path string) error {
	const rate, seconds = 8000, 1
	samples := make([]byte, rate*seconds*2)
	for i := 0; i < rate*seconds; i++ {
		// Square wave: cheap and decodable by every WAV parser.
		v := int16(8000)
		if (i/9)%2 == 1 {
			v = -8000
		}
		binary.LittleEndian.PutUint16(samples[i*2:], uint16(v))
	}
	hdr := make([]byte, 44)
	copy(hdr[0:], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:], uint32(36+len(samples)))
	copy(hdr[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(hdr[16:], 16)
	binary.LittleEndian.PutUint16(hdr[20:], 1) // PCM
	binary.LittleEndian.PutUint16(hdr[22:], 1) // mono
	binary.LittleEndian.PutUint32(hdr[24:], rate)
	binary.LittleEndian.PutUint32(hdr[28:], rate*2)
	binary.LittleEndian.PutUint16(hdr[32:], 2)
	binary.LittleEndian.PutUint16(hdr[34:], 16)
	copy(hdr[36:], "data")
	binary.LittleEndian.PutUint32(hdr[40:], uint32(len(samples)))
	return os.WriteFile(path, append(hdr, samples...), 0o644)
}

type mediaProbe struct {
	OK       bool    `json:"ok"`
	Duration float64 `json:"duration"`
}

// RunMediaLoopbackChild is a child-process scenario for the external
// TestMain. A page served from gouri:// loads <audio> elements from
// convertFileSrc(<file>) (Tauri's asset:// protocol, served in scope), from an asset:// src, from a gouri:// src
// under a local root, and from gouri:// markup, and reports whether each
// loaded. WebKitGTK cannot play any of these custom-scheme URLs by itself;
// the loopback is what makes them work.
func RunMediaLoopbackChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	dir, err := os.MkdirTemp("", "media-loopback-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer os.RemoveAll(dir)
	wav := filepath.Join(dir, "tone.wav")
	if err := writeTestWAV(wav); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	wavJSON, _ := json.Marshal(wav)
	page := `<!doctype html>
<audio id="markup" preload="auto" src="gouri://localhost` + wav + `"></audio>
<script>
function probe(a, url) {
  return new Promise(function (resolve) {
    var done = false;
    function finish(r) { if (!done) { done = true; resolve(r); } }
    if (a.readyState >= 1) { finish({ ok: true, duration: a.duration }); }
    a.addEventListener("loadedmetadata", function () { finish({ ok: true, duration: a.duration }); });
    a.addEventListener("error", function () { finish({ ok: false, code: a.error ? a.error.code : -1 }); });
    setTimeout(function () { finish({ ok: false, code: "timeout" }); }, 10000);
    if (url !== null) { a.preload = "auto"; a.src = url; a.load(); }
  });
}
try {
  var path = ` + string(wavJSON) + `;
  var url = window.__TAURI_INTERNALS__.convertFileSrc(path);
  Promise.all([
    probe(new Audio(), url),
    probe(new Audio(), "gouri://localhost" + path),
    probe(document.getElementById("markup"), null),
    probe(new Audio(), "asset://localhost/" + encodeURIComponent(path)),
    probe(new Audio(), "asset://localhost/" + encodeURIComponent("/etc/hostname.wav")),
  ]).then(function (r) {
    window.__TAURI_INTERNALS__.invoke("report", {
      url: url, convert: r[0], scheme: r[1], markup: r[2], asset: r[3], outOfScope: r[4],
      markupSrc: document.getElementById("markup").src
    });
  });
} catch (e) {
  window.__TAURI_INTERNALS__.invoke("report", { error: String(e) });
}
</script>`

	var report atomic.Value
	app, err := NewApp(
		WithSchemeHandler("asset", assetSchemeUnder(dir)),
		WithSmokeTest(30*time.Second),
		WithInitScript(ipc.BridgeScript()),
		WithAssetProvider("gouri", testAssets{"index.html": page}),
		WithLocalFileRoot(dir),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	app.Bind("report", func(_ context.Context, raw json.RawMessage) (any, error) {
		report.Store(string(raw))
		go func() {
			time.Sleep(200 * time.Millisecond)
			app.Quit()
		}()
		return nil, nil
	})
	if _, err := app.CreateWindow(core.WindowOptions{Label: "media", Width: 240, Height: 160, URL: "gouri://localhost/index.html"}); err != nil {
		fmt.Fprintln(os.Stderr, "create window:", err)
		return 2
	}
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	raw, _ := report.Load().(string)
	fmt.Println("MEDIA_REPORT", raw)
	var r struct {
		URL       string     `json:"url"`
		MarkupSrc string     `json:"markupSrc"`
		Convert   mediaProbe `json:"convert"`
		Scheme    mediaProbe `json:"scheme"`
		Markup    mediaProbe `json:"markup"`
		Asset     mediaProbe `json:"asset"`
		OutScope  mediaProbe `json:"outOfScope"`
	}
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		fmt.Fprintln(os.Stderr, "report:", err)
		return 1
	}
	if !strings.HasPrefix(r.URL, "http://127.0.0.1:") || !strings.Contains(r.URL, "/asset/") {
		fmt.Println("FAIL convertFileSrc did not return the asset loopback URL:", r.URL)
		return 1
	}
	if r.OutScope.OK {
		fmt.Println("FAIL an asset:// file outside the scope loaded through the loopback")
		return 1
	}
	for name, p := range map[string]mediaProbe{"convertFileSrc": r.Convert, "gouri:// src property": r.Scheme, "gouri:// src in markup": r.Markup, "asset:// src property": r.Asset} {
		if !p.OK || p.Duration < 0.9 || p.Duration > 1.1 {
			fmt.Println("FAIL audio did not load via", name)
			return 1
		}
	}
	if !strings.HasPrefix(r.MarkupSrc, "http://127.0.0.1:") {
		fmt.Println("FAIL markup src was not pointed at the loopback:", r.MarkupSrc)
		return 1
	}
	fmt.Println("MEDIA_LOOPBACK_OK")
	return 0
}
