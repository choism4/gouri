//go:build darwin && !ios

package e2etest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
	"github.com/choism4/gouri/pkg/runtime/darwin"
	pureobjc "github.com/ebitengine/purego/objc"
)

func TestMain(m *testing.M) {
	switch os.Getenv("GOURI_DARWIN_E2E_CHILD") {
	case "ipc_stress":
		os.Exit(runE2EIPCStressChild())
	case "protocol_media_security":
		os.Exit(runE2EProtocolMediaSecurityChild())
	case "multiwindow_plugins":
		os.Exit(runE2EMultiWindowPluginsChild())
	case "runtime_primitives":
		os.Exit(runE2ERuntimePrimitivesChild())
	case "webview_security":
		os.Exit(runE2EWebViewSecurityChild())
	default:
		os.Exit(m.Run())
	}
}

func runE2EChildTest(t *testing.T, childMode string, wantMarker string) {
	t.Helper()
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), "GOURI_DARWIN_E2E_CHILD="+childMode)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("E2E child %q failed: %v\noutput:\n%s", childMode, err, string(out))
	}
	if !strings.Contains(string(out), wantMarker) {
		t.Fatalf("E2E child %q missing %q in output:\n%s", childMode, wantMarker, string(out))
	}
	t.Logf("E2E %s output:\n%s", childMode, strings.TrimSpace(string(out)))
}

func TestE2EIPCConcurrencyEdgeCasesBinaryAndMenu(t *testing.T) {
	runE2EChildTest(t, "ipc_stress", `"e2e_ipc_stress_verified"`)
}

func TestE2EProtocolMediaSecurityAndSPA(t *testing.T) {
	runE2EChildTest(t, "protocol_media_security", `"e2e_protocol_media_security_verified"`)
}

func TestE2EMultiWindowEventsAndBuiltinPlugins(t *testing.T) {
	runE2EChildTest(t, "multiwindow_plugins", `"e2e_multiwindow_plugins_verified"`)
}

type nilSlicePayload struct {
	Items []string `json:"items"`
	Count int      `json:"count"`
}

func runE2EIPCStressChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	// 4 MiB + 137 bytes deterministic payload for large binary streaming verification.
	const bigSize = 4*1024*1024 + 137
	bigPayload := make([]byte, bigSize)
	for i := range bigPayload {
		bigPayload[i] = byte((i*73 + 29) & 0xff)
	}
	sum := sha256.Sum256(bigPayload)
	wantSHA256 := hex.EncodeToString(sum[:])

	binaries := ipc.NewBinaryRegistry()
	binaries.RegisterStatic("big4mb", bigPayload, "application/octet-stream")

	router := ipc.NewRouter()
	router.Bind("echoNum", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			N int `json:"n"`
		}
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		return map[string]int{"n": args.N, "double": args.N * 2}, nil
	})
	router.Bind("retNil", func(_ context.Context, _ json.RawMessage) (any, error) {
		return nil, nil
	})
	router.Bind("retRawNull", func(_ context.Context, _ json.RawMessage) (any, error) {
		return json.RawMessage("null"), nil
	})
	router.Bind("retNilSlice", func(_ context.Context, _ json.RawMessage) (any, error) {
		return nilSlicePayload{Items: nil, Count: 0}, nil
	})
	router.Bind("echoRaw", func(_ context.Context, raw json.RawMessage) (any, error) {
		var v any
		if len(bytes.TrimSpace(raw)) == 0 {
			return nil, nil
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return v, nil
	})
	router.Bind("echoText", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		return args.Text, nil
	})

	var app *darwin.App
	router.Bind("triggerChannel", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			CBID     int `json:"cbId"`
			OnceCBID int `json:"onceCbId"`
		}
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		win, ok := app.WindowByLabel("main")
		if !ok {
			return nil, fmt.Errorf("main window not found")
		}
		go func() {
			for i := 1; i <= 3; i++ {
				_ = win.Eval(fmt.Sprintf(`window.__TAURI_INTERNALS__.runCallback(%d, {chunk:%d});`, args.CBID, i))
				time.Sleep(10 * time.Millisecond)
			}
			_ = win.Eval(fmt.Sprintf(`window.__TAURI_INTERNALS__.runCallback(%d, {once:true});`, args.OnceCBID))
		}()
		return true, nil
	})

	var verified bool
	var reportErr string
	router.Bind("reportIPC", func(_ context.Context, raw json.RawMessage) (any, error) {
		var res struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			reportErr = err.Error()
			app.Quit()
			return nil, err
		}
		verified = res.OK
		reportErr = res.Error
		app.Quit()
		return true, nil
	})

	// Build DefaultMenu + nested custom 3-level submenu.
	menu := core.DefaultMenu("GouriStress")
	menu = append(menu, core.MenuItem{
		Label: "Tools",
		Submenu: []core.MenuItem{
			{
				Label: "Export",
				Submenu: []core.MenuItem{
					{ID: "tools.export.hq", Label: "High Quality", Accelerator: "Shift+Cmd+X"},
				},
			},
		},
	})

	wantUnicode := "Hello 🚀 한국어 'single' \"double\" \\backslash\\ line1\u2028line2\u2029end"
	wantUnicodeJSON, _ := json.Marshal(wantUnicode)
	// Escape U+2028/U+2029 for inline script literal safety.
	wantUnicodeLit := strings.ReplaceAll(string(wantUnicodeJSON), "\u2028", `\u2028`)
	wantUnicodeLit = strings.ReplaceAll(wantUnicodeLit, "\u2029", `\u2029`)

	indexHTML := fmt.Sprintf(`<!doctype html>
<html><body>
<script>
(async function() {
  function assert(cond, msg) {
    if (!cond) throw new Error(msg);
  }
  async function sha256Hex(buf) {
    const hash = await crypto.subtle.digest("SHA-256", buf);
    return Array.from(new Uint8Array(hash)).map(b => b.toString(16).padStart(2, "0")).join("");
  }

  try {
    const invoke = window.__GOURI__.invoke;

    // 1. 100 concurrent in-flight invoke() calls
    const batch = [];
    for (let i = 0; i < 100; i++) {
      batch.push(invoke("echoNum", { n: i }).then(res => ({ i, res })));
    }
    const results = await Promise.all(batch);
    for (const item of results) {
      assert(item.res && item.res.n === item.i && item.res.double === item.i * 2,
        "concurrent mismatch at " + item.i + ": " + JSON.stringify(item.res));
    }

    // 2. Explicit null returns (strictly === null, NOT undefined)
    const rNil = await invoke("retNil", null);
    assert(rNil === null, "retNil expected === null, got " + typeof rNil + " (" + String(rNil) + ")");
    const rRawNull = await invoke("retRawNull", null);
    assert(rRawNull === null, "retRawNull expected === null, got " + typeof rRawNull + " (" + String(rRawNull) + ")");

    // 3. nil Go slice -> [] (NOT null)
    const rSlice = await invoke("retNilSlice", null);
    assert(rSlice && Array.isArray(rSlice.items) && rSlice.items.length === 0,
      "retNilSlice expected empty array, got " + JSON.stringify(rSlice));

    // 4. NaN / Infinity / -Infinity / undefined in JS args (both invoke and raw postMessage)
    const rSpecial = await invoke("echoRaw", {
      a: NaN, b: Infinity, c: -Infinity, d: undefined, arr: [1, NaN, Infinity, -Infinity, undefined, 2]
    });
    assert(rSpecial && rSpecial.a === null && rSpecial.b === null && rSpecial.c === null && !("d" in rSpecial),
      "special float serialization mismatch: " + JSON.stringify(rSpecial));
    // Raw object postMessage with NaN must not crash WebKit/NSJSONSerialization:
    window.webkit.messageHandlers.gouri.postMessage({ id: "raw_nan_probe", cmd: "echoRaw", args: { bad: NaN }, __GOURI_INVOKE_KEY__: "__GOURI_INVOKE_KEY_VALUE__" });
    const postNanOk = await invoke("echoNum", { n: 7 });
    assert(postNanOk.double === 14, "post-NaN invoke failed");

    // 5. Unicode / Emoji / quotes / backslashes / U+2028 / U+2029 round-trip
    const wantStr = %s;
    const gotStr = await invoke("echoText", { text: wantStr });
    assert(gotStr === wantStr, "unicode round-trip mismatch: got=" + JSON.stringify(gotStr));

    // Also verify Emit with U+2028/U+2029/emoji
    const emitPromise = new Promise((resolve, reject) => {
      const t = setTimeout(() => reject(new Error("emit unicode timeout")), 3000);
      window.__GOURI__.listen("unicode_ev", (ev) => {
        clearTimeout(t);
        resolve(ev.payload);
      });
    });
    await invoke("emitUnicode", { text: wantStr });
    const evPayload = await emitPromise;
    assert(evPayload && evPayload.text === wantStr, "emit unicode mismatch: " + JSON.stringify(evPayload));

    // 6. 4 MiB+ binary payload with SHA-256 verification (both localhost & gouri://binary/*)
    const buf = await window.__GOURI__.invokeBinary("big4mb");
    assert(buf.byteLength === %d, "big4mb size=" + buf.byteLength + " want %d");
    const gotHex = await sha256Hex(buf);
    assert(gotHex === %q, "big4mb sha256=" + gotHex + " want %s");
    const bufDirect = await fetch("gouri://binary/big4mb").then(r => r.arrayBuffer());
    assert(bufDirect.byteLength === %d, "gouri://binary/big4mb size=" + bufDirect.byteLength);

    // 7. Channel streaming callbacks & transformCallback(fn, true) one-shot cleanup
    const chunks = [];
    let onceCount = 0;
    const cbId = window.__TAURI_INTERNALS__.transformCallback((msg) => {
      chunks.push(msg.chunk);
    }, false);
    const onceCbId = window.__TAURI_INTERNALS__.transformCallback((msg) => {
      if (msg && msg.once) onceCount += 1;
    }, true);
    await invoke("triggerChannel", { cbId: cbId, onceCbId: onceCbId });
    await new Promise((resolve, reject) => {
      const deadline = Date.now() + 3000;
      const tick = () => {
        if (chunks.length === 3 && onceCount === 1) return resolve();
        if (Date.now() > deadline) return reject(new Error("channel timeout chunks=" + JSON.stringify(chunks) + " once=" + onceCount));
        setTimeout(tick, 10);
      };
      tick();
    });
    assert(chunks.join(",") === "1,2,3", "chunks=" + JSON.stringify(chunks));
    assert(!window.__TAURI_INTERNALS__.callbacks.has(onceCbId),
      "one-shot callback was not unregistered");

    await invoke("reportIPC", { ok: true, error: "" });
  } catch (err) {
    try {
      await window.__GOURI__.invoke("reportIPC", { ok: false, error: String(err && err.stack ? err.stack : err) });
    } catch (_) {}
  }
})();
</script>
</body></html>`, wantUnicodeLit, bigSize, bigSize, wantSHA256, wantSHA256, bigSize)
	indexHTML = invokekey.Script(indexHTML)

	assetsFS := fstest.MapFS{
		"index.html": {Data: []byte(indexHTML)},
	}
	protoRouter := protocol.NewRouter(
		protocol.WithAssetProvider(protocol.NewFSAssetProvider(assetsFS)),
		protocol.WithBinaryRegistry(binaries),
	)

	var err error
	app, err = darwin.NewApp(
		darwin.WithLogger(logger),
		darwin.WithInitScript(ipc.BridgeScript()),
		darwin.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			resp := router.HandleRaw(ctx, raw)
			return ipc.FormatResolveJS(resp)
		}),
		darwin.WithMenu(menu),
		darwin.WithSmokeTest(8*time.Second),
	)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		return 1
	}
	router.Bind("emitUnicode", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		return true, app.Emit("unicode_ev", map[string]string{"text": args.Text})
	})

	if err := protocol.AttachDarwin(app, protoRouter); err != nil {
		logger.Error("attach_darwin_failed", "error", err.Error())
		return 1
	}
	if _, err := app.CreateWindow(core.WindowOptions{
		Label:  "main",
		Title:  "E2E IPC Stress",
		Width:  480,
		Height: 360,
		URL:    "gouri://localhost/index.html",
	}); err != nil {
		logger.Error("create_window_failed", "error", err.Error())
		return 1
	}

	// Verify nested submenu registered on NSApp.mainMenu once Run initializes menu.
	var menuOK bool
	var menuCheckErr string
	go func() {
		time.Sleep(150 * time.Millisecond)
		objc.DispatchMainSync(func() {
			nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
			mainMenu := nsApp.Send(objc.Sel("mainMenu"))
			if mainMenu == 0 {
				menuCheckErr = "mainMenu is nil"
				return
			}
			count := objc.SendUintptr(mainMenu, objc.Sel("numberOfItems"))
			if count < 4 {
				menuCheckErr = fmt.Sprintf("mainMenu count = %d, want >= 4", count)
				return
			}
			toolsItem := mainMenu.Send(objc.Sel("itemAtIndex:"), count-1)
			toolsSub := toolsItem.Send(objc.Sel("submenu"))
			exportItem := toolsSub.Send(objc.Sel("itemAtIndex:"), uintptr(0))
			exportSub := exportItem.Send(objc.Sel("submenu"))
			if exportSub == 0 || objc.SendUintptr(exportSub, objc.Sel("numberOfItems")) != 1 {
				menuCheckErr = "nested Tools -> Export submenu missing"
				return
			}
			menuOK = true
		})
	}()

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}
	if !verified {
		logger.Error("e2e_ipc_stress_failed", "error", reportErr)
		return 1
	}
	if !menuOK {
		logger.Error("e2e_menu_check_failed", "error", menuCheckErr)
		return 1
	}
	logger.Info("e2e_ipc_stress_verified")
	return 0
}

func makeTinyPNG(w, h int) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 64, B: 32, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// makeSineWAV generates a valid 1-second 8000 Hz 16-bit mono PCM WAV file.
func makeSineWAV(sampleRate, durationSamples int) []byte {
	dataSize := durationSamples * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16) // PCM fmt chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)  // PCM format
	binary.LittleEndian.PutUint16(buf[22:24], 1)  // mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)  // block align
	binary.LittleEndian.PutUint16(buf[34:36], 16) // bits per sample
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i := 0; i < durationSamples; i++ {
		sample := int16(12000 * math.Sin(2*math.Pi*440*float64(i)/float64(sampleRate)))
		binary.LittleEndian.PutUint16(buf[44+i*2:44+i*2+2], uint16(sample))
	}
	return buf
}

func runE2EProtocolMediaSecurityChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	tmpDir, err := os.MkdirTemp("", "gouri-e2e-media-*")
	if err != nil {
		logger.Error("mkdir_temp_failed", "error", err.Error())
		return 1
	}
	defer os.RemoveAll(tmpDir)

	pngDir := filepath.Join(tmpDir, "sub dir")
	if err := os.MkdirAll(pngDir, 0o755); err != nil {
		logger.Error("mkdir_png_failed", "error", err.Error())
		return 1
	}
	pngBytes, err := makeTinyPNG(4, 4)
	if err != nil {
		logger.Error("make_png_failed", "error", err.Error())
		return 1
	}
	pngPath := filepath.Join(pngDir, "테스트 이미지 café.png")
	if err := os.WriteFile(pngPath, pngBytes, 0o644); err != nil {
		logger.Error("write_png_failed", "error", err.Error())
		return 1
	}

	wavBytes := makeSineWAV(8000, 8000) // 1.0s audio
	wavPath := filepath.Join(tmpDir, "tone sample.wav")
	if err := os.WriteFile(wavPath, wavBytes, 0o644); err != nil {
		logger.Error("write_wav_failed", "error", err.Error())
		return 1
	}

	escapeLink := filepath.Join(tmpDir, "escape.txt")
	_ = os.Symlink("/etc/hosts", escapeLink)

	indexHTML := fmt.Sprintf(`<!doctype html>
<html><body>
<img id="img" />
<audio id="aud" preload="auto"></audio>
<script>
(async function() {
  function assert(cond, msg) {
    if (!cond) throw new Error(msg);
  }
  try {
    const pngURL = window.__TAURI_INTERNALS__.convertFileSrc(%q);
    const wavURL = window.__TAURI_INTERNALS__.convertFileSrc(%q);
    const escapeURL = window.__TAURI_INTERNALS__.convertFileSrc(%q);

    // 1. Load <img> with spaces + UTF-8 Korean/accented filename
    const img = document.getElementById("img");
    await new Promise((resolve, reject) => {
      img.onload = resolve;
      img.onerror = () => reject(new Error("img load error: " + pngURL));
      img.src = pngURL;
    });
    assert(img.complete === true && img.naturalWidth === 4 && img.naturalHeight === 4,
      "img dimensions mismatch: complete=" + img.complete + " w=" + img.naturalWidth + " h=" + img.naturalHeight);

    // 2. Load <audio> and verify play() advances currentTime > 0 without autoplay gesture block
    const aud = document.getElementById("aud");
    await new Promise((resolve, reject) => {
      const t = setTimeout(() => reject(new Error("audio load timeout readyState=" + aud.readyState)), 4000);
      aud.oncanplay = () => { clearTimeout(t); resolve(); };
      aud.onerror = () => { clearTimeout(t); reject(new Error("audio error code=" + (aud.error && aud.error.code))); };
      aud.src = wavURL;
    });
    assert(aud.readyState >= 2 && aud.error === null, "audio readyState=" + aud.readyState);
    aud.volume = 0.01;
    await aud.play();
    await new Promise((resolve, reject) => {
      const deadline = Date.now() + 3000;
      const check = () => {
        if (aud.currentTime > 0) return resolve();
        if (Date.now() > deadline) return reject(new Error("audio currentTime did not advance: " + aud.currentTime));
        setTimeout(check, 25);
      };
      check();
    });
    aud.pause();

    // 3. HEAD + Accept-Ranges + CORS + 206 Range + 416 Range Not Satisfiable
    const headRes = await fetch(wavURL, { method: "HEAD" });
    assert(headRes.status === 200, "HEAD status=" + headRes.status);
    assert(headRes.headers.get("Accept-Ranges") === "bytes", "missing Accept-Ranges");
    // The page (gouri://) and asset:// are cross-origin: reaching this point
    // proves the handler granted CORS to the app origin.
    const headBuf = await headRes.arrayBuffer();
    assert(headBuf.byteLength === 0, "HEAD body should be empty, got " + headBuf.byteLength);

    const r206 = await fetch(wavURL, { headers: { Range: "bytes=0-43" } });
    assert(r206.status === 206, "Range 206 status=" + r206.status);
    assert((r206.headers.get("Content-Range") || "").startsWith("bytes 0-43/"),
      "unexpected Content-Range: " + r206.headers.get("Content-Range"));
    const b206 = await r206.arrayBuffer();
    assert(b206.byteLength === 44, "206 len=" + b206.byteLength);

    const r416 = await fetch(wavURL, { headers: { Range: "bytes=9999999-10000000" } });
    assert(r416.status === 416, "invalid range expected 416, got " + r416.status);

    // 4. Path traversal & symlink escape security: must reject outside the asset scope
    for (const badURL of [
      "asset://localhost/%%2Fetc%%2Fhosts",
      "asset://localhost/" + encodeURIComponent(%q),
      "gouri://localhost/%%2e%%2e%%2fetc%%2fpasswd",
      "gouri://localhost/../../System/Library/CoreServices/SystemVersion.plist",
      "gouri://localhost/asset/etc/passwd",
      "gouri://localhost/asset/%%2e%%2e%%2f%%2e%%2e%%2fetc%%2fpasswd",
      escapeURL
    ]) {
      const badRes = await fetch(badURL);
      if (badRes.status === 200 && badURL.startsWith("gouri:")) {
        // SPA fallback is fine; leaking a host file is not.
        const fallbackTxt = await badRes.text();
        assert(fallbackTxt.includes("<audio id=\"aud\""), "traversal URL " + badURL + " leaked a host file");
        continue;
      }
      assert(badRes.status === 400 || badRes.status === 403 || badRes.status === 404,
        "traversal URL " + badURL + " unexpectedly returned " + badRes.status);
    }
    const normRes = await fetch("gouri://localhost/../../etc/passwd");
    if (normRes.status === 200) {
      const normText = await normRes.text();
      assert(normText.includes("<audio id=\"aud\""), "normalized traversal must never leak host file");
    }

    // 5. Nested static asset & SPA fallback
    const modRes = await fetch("gouri://localhost/assets/sub/module.js");
    assert(modRes.status === 200, "nested asset status=" + modRes.status);
    const modTxt = await modRes.text();
    assert(modTxt.includes("GOURI_SUB_MODULE_OK"), "nested asset body=" + modTxt);

    const spaRes = await fetch("gouri://localhost/nested/route/without/ext");
    assert(spaRes.status === 200, "SPA fallback status=" + spaRes.status);
    const spaTxt = await spaRes.text();
    assert(spaTxt.includes("<audio id=\"aud\""), "SPA fallback did not return index.html");

    await window.__GOURI__.invoke("reportMedia", { ok: true, error: "" });
  } catch (err) {
    try {
      await window.__GOURI__.invoke("reportMedia", { ok: false, error: (err && err.message ? err.message + " @ " : "") + String(err && err.stack ? err.stack : err) });
    } catch (_) {}
  }
})();
</script>
</body></html>`, pngPath, wavPath, escapeLink, tmpDir+"/../"+filepath.Base(tmpDir)+"/tone sample.wav")

	assetsFS := fstest.MapFS{
		"index.html":           {Data: []byte(indexHTML)},
		"assets/sub/module.js": {Data: []byte(`export const marker = "GOURI_SUB_MODULE_OK";`)},
	}

	protoRouter := protocol.NewRouter(
		protocol.WithAssetProvider(protocol.NewFSAssetProvider(assetsFS, protocol.WithSPAFallback(true))),
	)
	assetHandler := protocol.NewAssetHandler(plugin.NewFSScope(core.FsScopeConfig{Allow: []string{filepath.ToSlash(tmpDir) + "/**"}}, nil))
	if travResp := protoRouter.HandleURL(context.Background(), "gouri://localhost/../../etc/passwd"); travResp.StatusCode != 400 && travResp.StatusCode != 403 {
		logger.Error("direct_traversal_not_rejected", "status", travResp.StatusCode)
		return 1
	}

	ipcRouter := ipc.NewRouter()
	var app *darwin.App
	var verified bool
	var reportErr string
	ipcRouter.Bind("reportMedia", func(_ context.Context, raw json.RawMessage) (any, error) {
		var res struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &res)
		verified = res.OK
		reportErr = res.Error
		app.Quit()
		return true, nil
	})

	var newErr error
	app, newErr = darwin.NewApp(
		darwin.WithLogger(logger),
		darwin.WithInitScript(ipc.BridgeScript()),
		darwin.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			resp := ipcRouter.HandleRaw(ctx, raw)
			return ipc.FormatResolveJS(resp)
		}),
		darwin.WithSmokeTest(8*time.Second),
	)
	if newErr != nil {
		logger.Error("new_app_failed", "error", newErr.Error())
		return 1
	}
	if err := protocol.AttachDarwin(app, protoRouter); err != nil {
		logger.Error("attach_darwin_failed", "error", err.Error())
		return 1
	}
	app.RegisterSchemeHandler("asset", darwin.SchemeHandlerFunc(func(task darwin.SchemeTask) {
		go func() {
			resp := assetHandler.Handle(context.Background(), task.Method(), task.URL(), task.Headers(), task.Body())
			_ = task.Respond(resp.StatusCode, resp.Headers, resp.Data)
		}()
	}))
	if _, err := app.CreateWindow(core.WindowOptions{
		Label:  "main",
		Title:  "E2E Protocol & Media",
		Width:  480,
		Height: 360,
		URL:    "gouri://localhost/index.html",
	}); err != nil {
		logger.Error("create_window_failed", "error", err.Error())
		return 1
	}

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}
	if !verified {
		logger.Error("e2e_protocol_media_security_failed", "error", reportErr)
		return 1
	}
	logger.Info("e2e_protocol_media_security_verified")
	return 0
}

type testShellBackend struct {
	mu    sync.Mutex
	calls []string
}

func (s *testShellBackend) Open(_ context.Context, path, openWith string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, path+"|"+openWith)
	return nil
}

type testDialogBackend struct{}

func (d *testDialogBackend) Open(_ context.Context, opts plugin.OpenDialogOptions) ([]string, bool, error) {
	if opts.Multiple {
		return []string{"/tmp/a.txt", "/tmp/b.txt"}, true, nil
	}
	return []string{"/tmp/single.txt"}, true, nil
}
func (d *testDialogBackend) Save(_ context.Context, _ plugin.SaveDialogOptions) (string, bool, error) {
	return "/tmp/saved.txt", true, nil
}
func (d *testDialogBackend) Ask(_ context.Context, _ plugin.AskDialogOptions) (bool, error) {
	return true, nil
}
func (d *testDialogBackend) Message(_ context.Context, _ plugin.MessageDialogOptions) error {
	return nil
}

type testProcessBackend struct {
	exitCode      int
	exitCount     int
	relaunchCount int
}

func (p *testProcessBackend) Exit(_ context.Context, code int) error {
	p.exitCount++
	p.exitCode = code
	return nil
}
func (p *testProcessBackend) Relaunch(_ context.Context) error {
	p.relaunchCount++
	return nil
}

type testClipboardBackend struct {
	mu   sync.Mutex
	text string
}

func (c *testClipboardBackend) WriteText(_ context.Context, text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text = text
	return nil
}
func (c *testClipboardBackend) ReadText(_ context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text, nil
}

func runE2EMultiWindowPluginsChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	fsRoot, err := os.MkdirTemp("", "gouri-e2e-fs-*")
	if err != nil {
		logger.Error("mkdir_fs_root_failed", "error", err.Error())
		return 1
	}
	defer os.RemoveAll(fsRoot)

	outsideFile := filepath.Join(filepath.Dir(fsRoot), "gouri-outside-secret.txt")
	_ = os.WriteFile(outsideFile, []byte("forbidden"), 0o644)
	defer os.Remove(outsideFile)

	// Load real @gouri-apps/tauri-compat webview & updater JS behavior check inline too.
	indexHTML := fmt.Sprintf(`<!doctype html>
<html><body>
<script>
(function() {
  const label = window.__GOURI_WINDOW_LABEL__;
  window.__EVENTS__ = [];
  window.__GOURI__.listen("targeted_msg", (ev) => window.__EVENTS__.push("targeted:" + ev.payload.v));
  window.__GOURI__.listen("broadcast_msg", (ev) => window.__EVENTS__.push("broadcast:" + ev.payload.v));

  if (label !== "main") {
    window.__GOURI__.invoke("winReady", { label: label, tauriPresent: "__TAURI_INTERNALS__" in window });
    return;
  }

  (async function() {
    function assert(cond, msg) {
      if (!cond) throw new Error(msg);
    }
    async function expectReject(p, substr, desc) {
      try {
        await p;
        throw new Error(desc + " unexpectedly succeeded");
      } catch (e) {
        const msg = String(e && e.message ? e.message : e);
        if (substr && !msg.includes(substr)) {
          throw new Error(desc + " error " + JSON.stringify(msg) + " missing " + substr);
        }
      }
    }

    try {
      const invoke = window.__GOURI__.invoke;
      const fsRoot = %q;
      const outsidePath = %q;

      // Wait until secondary window is registered
      await invoke("winReady", { label: label, tauriPresent: "__TAURI_INTERNALS__" in window });

      // 1. plugin:app|*
      assert(await invoke("plugin:app|name") === "GouriE2EApp", "app name mismatch");
      assert(await invoke("plugin:app|version") === "1.2.3", "app version mismatch");

      // 2. plugin:path|*
      for (const cmd of [
        "plugin:path|home_dir",
        "plugin:path|temp_dir",
        "plugin:path|video_dir",
        "plugin:path|app_data_dir",
        "plugin:path|app_config_dir",
        "plugin:path|app_cache_dir",
        "plugin:path|app_local_data_dir",
        "plugin:path|desktop_dir",
        "plugin:path|document_dir",
        "plugin:path|download_dir"
      ]) {
        const p = await invoke(cmd, {});
        assert(typeof p === "string" && p.length > 0, cmd + " returned " + p);
      }
      const resPath = await invoke("plugin:path|resolve_resource", { path: "sub/data.bin" });
      assert(typeof resPath === "string" && resPath.endsWith("sub/data.bin"), "resolve_resource=" + resPath);

      // 3. plugin:fs|* (mkdir, write, exists, read, readDir, remove + outside-scope rejection)
      const subDir = fsRoot + "/nested/dir";
      await invoke("plugin:fs|mkdir", { path: subDir, recursive: true });
      const filePath = subDir + "/hello.txt";
      await invoke("plugin:fs|writeTextFile", { path: filePath, contents: "gouri-fs-ok" });
      assert(await invoke("plugin:fs|exists", { path: filePath }) === true, "exists expected true");
      assert(await invoke("plugin:fs|readTextFile", { path: filePath }) === "gouri-fs-ok", "readTextFile mismatch");
      const entries = await invoke("plugin:fs|readDir", { path: subDir });
      assert(Array.isArray(entries) && entries.length === 1 && entries[0].name === "hello.txt" && entries[0].isFile === true,
        "readDir=" + JSON.stringify(entries));
      await invoke("plugin:fs|remove", { path: filePath });
      assert(await invoke("plugin:fs|exists", { path: filePath }) === false, "exists expected false after remove");
      await invoke("plugin:fs|remove", { path: fsRoot + "/nested", recursive: true });
      await expectReject(invoke("plugin:fs|readTextFile", { path: outsidePath }), "ERR_PERMISSION_DENIED", "fs outside read");
      await expectReject(invoke("plugin:fs|writeTextFile", { path: outsidePath, contents: "x" }), "ERR_PERMISSION_DENIED", "fs outside write");
      await expectReject(invoke("plugin:fs|remove", { path: fsRoot, recursive: true }), "ERR_PERMISSION_DENIED", "fs remove root");

      // 4. plugin:clipboard|*
      await invoke("plugin:clipboard|writeText", { text: "clip-hello-🚀" });
      assert(await invoke("plugin:clipboard|readText", {}) === "clip-hello-🚀", "clipboard mismatch");

      // 5. plugin:shell|* (verify injection flags & bad schemes rejected)
      await invoke("plugin:shell|open", { path: "https://example.com" });
      await expectReject(invoke("plugin:shell|open", { path: "-e", openWith: "TextEdit" }), "ERR_INVALID_ARGS", "shell leading dash path");
      await expectReject(invoke("plugin:shell|open", { path: "https://example.com", openWith: "--args" }), "ERR_INVALID_ARGS", "shell leading dash openWith");
      await expectReject(invoke("plugin:shell|open", { path: "javascript:alert(1)" }), "ERR_INVALID_ARGS", "shell js scheme");

      // 6. plugin:dialog|*
      assert(await invoke("plugin:dialog|open", { multiple: false }) === "/tmp/single.txt", "dialog open");
      assert(await invoke("plugin:dialog|save", {}) === "/tmp/saved.txt", "dialog save");
      assert(await invoke("plugin:dialog|ask", { message: "Proceed?" }) === true, "dialog ask");
      assert(await invoke("plugin:dialog|confirm", { message: "Confirm?" }) === true, "dialog confirm");
      assert(await invoke("plugin:dialog|message", { message: "Info" }) === null, "dialog message");

      // 7. plugin:process|*
      assert(await invoke("plugin:process|exit", { code: 42 }) === null, "process exit");
      assert(await invoke("plugin:process|relaunch", {}) === null, "process relaunch");

      // 8. plugin:window|* + multi-window lifecycle
      assert(await invoke("plugin:window|exists", { label: "main" }) === true, "main should exist");
      assert(await invoke("plugin:window|exists", { label: "secondary" }) === true, "secondary should exist");
      const list = await invoke("plugin:window|list", {});
      assert(Array.isArray(list) && list.includes("main") && list.includes("secondary"), "window list=" + JSON.stringify(list));
      assert(await invoke("plugin:window|is_visible", { label: "secondary" }) === false, "secondary initially hidden");
      await invoke("plugin:window|show", { label: "secondary" });
      assert(await invoke("plugin:window|is_visible", { label: "secondary" }) === true, "secondary after show");
      await invoke("plugin:window|hide", { label: "secondary" });
      assert(await invoke("plugin:window|is_visible", { label: "secondary" }) === false, "secondary after hide");
      await invoke("plugin:window|set_title", { label: "secondary", title: "Secondary Updated" });
      await invoke("plugin:window|set_size", { label: "secondary", width: 420, height: 320 });
      await invoke("plugin:window|set_position", { label: "secondary", x: 100, y: 100 });
      await invoke("plugin:window|toggle_maximize", { label: "secondary" });
      await invoke("plugin:window|start_dragging", { label: "secondary" });
      await invoke("plugin:window|set_focus", { label: "main" });

      // Dynamic create + close via plugin:window|create/close
      const created = await invoke("plugin:window|create", { label: "tertiary", title: "Tertiary", visible: false, width: 300, height: 200 });
      assert(created && created.label === "tertiary", "create tertiary=" + JSON.stringify(created));
      assert(await invoke("plugin:window|exists", { label: "tertiary" }) === true, "tertiary exists");
      await invoke("plugin:window|close", { label: "tertiary" });
      assert(await invoke("plugin:window|exists", { label: "tertiary" }) === false, "tertiary closed");

      // 9. plugin:webview|* & plugin:updater|* graceful compat check
      await expectReject(invoke("plugin:webview|clear_all_browsing_data", { label: "main" }), "ERR_UNKNOWN_COMMAND", "webview unreg");
      await expectReject(invoke("plugin:updater|check", {}), "ERR_UNKNOWN_COMMAND", "updater unreg");

      // 10. Ask Go to run EmitTo(secondary) + Emit(broadcast) and verify both windows' event logs
      await invoke("runEventChecks", {});
    } catch (err) {
      await window.__GOURI__.invoke("reportMulti", { ok: false, error: String(err && err.stack ? err.stack : err) });
    }
  })();
})();
</script>
</body></html>`, fsRoot, outsideFile)

	assetsFS := fstest.MapFS{
		"index.html": {Data: []byte(indexHTML)},
	}
	hidden := false
	visible := true
	cfg := core.Config{
		ProductName: "GouriE2EApp",
		Version:     "1.2.3",
		Identifier:  "io.github.choism4.gouri.e2e",
		Assets:      assetsFS,
		App: core.AppConfig{
			Windows: []core.WindowOptions{
				{Label: "main", Title: "Main", Width: 480, Height: 360, Visible: &visible, URL: "gouri://localhost/index.html"},
				{Label: "secondary", Title: "Secondary", Width: 400, Height: 300, Visible: &hidden, URL: "gouri://localhost/index.html"},
			},
		},
	}

	router := ipc.NewRouter()
	protoRouter, err := protocol.NewFromConfig(cfg, false, nil)
	if err != nil {
		logger.Error("protocol_router_failed", "error", err.Error())
		return 1
	}

	shellBackend := &testShellBackend{}
	procBackend := &testProcessBackend{}
	clipBackend := &testClipboardBackend{}

	app, err := darwin.NewApp(
		darwin.WithLogger(logger),
		darwin.WithIPCPolicy(ipc.AllowAll()),
		darwin.WithInitScript(ipc.BridgeScript()),
		darwin.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			resp := router.HandleRaw(ctx, raw)
			return ipc.FormatResolveJS(resp)
		}),
		darwin.WithSmokeTest(8*time.Second),
	)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		return 1
	}
	if err := protocol.AttachDarwin(app, protoRouter); err != nil {
		logger.Error("attach_darwin_failed", "error", err.Error())
		return 1
	}
	if err := app.Configure(cfg); err != nil {
		logger.Error("configure_failed", "error", err.Error())
		return 1
	}
	if err := plugin.RegisterAllOnRouter(
		router,
		plugin.WithAppConfig(cfg),
		plugin.WithWindowController(app),
		plugin.WithAllowedDirs(fsRoot),
		plugin.WithClipboardBackend(clipBackend),
		plugin.WithShellBackend(shellBackend),
		plugin.WithDialogBackend(&testDialogBackend{}),
		plugin.WithProcessBackend(procBackend),
	); err != nil {
		logger.Error("register_plugins_failed", "error", err.Error())
		return 1
	}

	readyMu := sync.Mutex{}
	readyLabels := make(map[string]string)
	bothReady := make(chan struct{})
	var bothOnce sync.Once

	router.Bind("winReady", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Label        string `json:"label"`
			TauriPresent bool   `json:"tauriPresent"`
		}
		_ = json.Unmarshal(raw, &args)
		ctxLabel := ipc.WindowLabelFromContext(ctx)
		readyMu.Lock()
		if args.TauriPresent {
			readyLabels[args.Label] = ctxLabel
		}
		if len(readyLabels) >= 2 {
			bothOnce.Do(func() { close(bothReady) })
		}
		readyMu.Unlock()
		return true, nil
	})

	var verified bool
	var reportErr string
	router.Bind("reportMulti", func(_ context.Context, raw json.RawMessage) (any, error) {
		var res struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &res)
		verified = res.OK
		reportErr = res.Error
		app.Quit()
		return true, nil
	})

	eventsCh := make(chan struct {
		Label  string   `json:"label"`
		Events []string `json:"events"`
	}, 4)
	router.Bind("reportEvents", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var res struct {
			Label  string   `json:"label"`
			Events []string `json:"events"`
		}
		_ = json.Unmarshal(raw, &res)
		if ipc.WindowLabelFromContext(ctx) != res.Label {
			reportErr = fmt.Sprintf("ctx label %q != payload label %q", ipc.WindowLabelFromContext(ctx), res.Label)
		}
		eventsCh <- res
		return true, nil
	})

	router.Bind("runEventChecks", func(_ context.Context, _ json.RawMessage) (any, error) {
		go func() {
			select {
			case <-bothReady:
			case <-time.After(4 * time.Second):
				reportErr = "timed out waiting for secondary window"
				app.Quit()
				return
			}

			// Verify non-zero WindowNSView for both windows
			if app.WindowNSView("main") == 0 || app.WindowNSView("secondary") == 0 {
				reportErr = "WindowNSView returned 0"
				app.Quit()
				return
			}

			// Targeted EmitTo("secondary") + Broadcast Emit()
			_ = app.EmitTo("secondary", "targeted_msg", map[string]string{"v": "sec-only"})
			_ = app.Emit("broadcast_msg", map[string]string{"v": "all-wins"})
			time.Sleep(80 * time.Millisecond)

			for _, lbl := range []string{"main", "secondary"} {
				w, ok := app.WindowByLabel(lbl)
				if !ok {
					reportErr = "missing window " + lbl
					app.Quit()
					return
				}
				_ = w.Eval(`window.__GOURI__.invoke("reportEvents", { label: window.__GOURI_WINDOW_LABEL__, events: window.__EVENTS__ });`)
			}

			got := make(map[string][]string)
			for i := 0; i < 2; i++ {
				select {
				case ev := <-eventsCh:
					got[ev.Label] = ev.Events
				case <-time.After(3 * time.Second):
					reportErr = "timed out waiting for reportEvents"
					app.Quit()
					return
				}
			}

			mainEvs := strings.Join(got["main"], ",")
			secEvs := strings.Join(got["secondary"], ",")
			if mainEvs != "broadcast:all-wins" {
				reportErr = fmt.Sprintf("main events=%q, want broadcast:all-wins", mainEvs)
				app.Quit()
				return
			}
			if secEvs != "targeted:sec-only,broadcast:all-wins" {
				reportErr = fmt.Sprintf("secondary events=%q, want targeted:sec-only,broadcast:all-wins", secEvs)
				app.Quit()
				return
			}
			if readyLabels["main"] != "main" || readyLabels["secondary"] != "secondary" {
				reportErr = fmt.Sprintf("readyLabels=%v", readyLabels)
				app.Quit()
				return
			}
			if procBackend.exitCount != 1 || procBackend.exitCode != 42 || procBackend.relaunchCount != 1 {
				reportErr = fmt.Sprintf("procBackend=%+v", procBackend)
				app.Quit()
				return
			}
			if len(shellBackend.calls) != 1 || shellBackend.calls[0] != "https://example.com|" {
				reportErr = fmt.Sprintf("shellBackend.calls=%v", shellBackend.calls)
				app.Quit()
				return
			}

			verified = true
			app.Quit()
		}()
		return true, nil
	})

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}
	if !verified {
		logger.Error("e2e_multiwindow_plugins_failed", "error", reportErr)
		return 1
	}
	logger.Info("e2e_multiwindow_plugins_verified")
	return 0
}
