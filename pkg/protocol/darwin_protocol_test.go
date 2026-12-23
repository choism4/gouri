//go:build darwin && !ios

package protocol_test

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/protocol"
	"github.com/choism4/gouri/pkg/runtime/darwin"
)

func TestMain(m *testing.M) {
	switch os.Getenv("GOURI_PROTOCOL_DARWIN_CHILD") {
	case "e2e":
		os.Exit(runDarwinProtocolE2EChild())
	default:
		os.Exit(m.Run())
	}
}

func runDarwinProtocolE2EChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	// Build deterministic 1 MiB binary payload and compute FNV-1a 32-bit checksum.
	const payloadLen = 1024 * 1024
	payload := make([]byte, payloadLen)
	for i := range payload {
		payload[i] = byte((i*131 + 17) & 0xff)
	}
	h := fnv.New32a()
	_, _ = h.Write(payload)
	wantChecksum := h.Sum32()

	binaries := ipc.NewBinaryRegistry()
	binaries.RegisterStatic("payload", payload, "application/octet-stream")

	assetsFS := fstest.MapFS{
		"index.html": {
			Data: []byte(`<!doctype html>
<html>
<head>
  <meta charset="utf-8">
  <title>Gouri Protocol E2E</title>
  <link rel="stylesheet" href="gouri://localhost/style.css">
</head>
<body>
  <script src="gouri://localhost/app.js"></script>
</body>
</html>`),
		},
		"style.css": {
			Data: []byte(`body { background-color: rgb(12, 34, 56); }`),
		},
		"app.js": {
			Data: []byte(fmt.Sprintf(`(async function() {
  function fnv1a32(bytes) {
    let hash = 0x811c9dc5;
    for (let i = 0; i < bytes.length; i++) {
      hash ^= bytes[i];
      hash = Math.imul(hash, 0x01000193) >>> 0;
    }
    return hash >>> 0;
  }

  try {
    const bg = getComputedStyle(document.body).backgroundColor;
    const buf1 = await fetch("gouri://localhost/binary/payload").then(r => {
      if (!r.ok) throw new Error("localhost binary status " + r.status);
      return r.arrayBuffer();
    });
    const buf2 = await fetch("gouri://binary/payload").then(r => {
      if (!r.ok) throw new Error("host binary status " + r.status);
      return r.arrayBuffer();
    });
    const sum1 = fnv1a32(new Uint8Array(buf1));
    const sum2 = fnv1a32(new Uint8Array(buf2));
    await window.__GOURI_INTERNALS__.invoke("reportResult", {
      ok: bg === "rgb(12, 34, 56)" &&
          buf1.byteLength === %d &&
          buf2.byteLength === %d &&
          sum1 === %d &&
          sum2 === %d,
      bg: bg,
      len1: buf1.byteLength,
      len2: buf2.byteLength,
      sum1: sum1,
      sum2: sum2
    });
  } catch (err) {
    await window.__GOURI_INTERNALS__.invoke("reportResult", {
      ok: false,
      error: String(err)
    });
  }
})();`, payloadLen, payloadLen, wantChecksum, wantChecksum)),
		},
	}

	router := protocol.NewRouter(
		protocol.WithAssetProvider(protocol.NewFSAssetProvider(assetsFS)),
		protocol.WithBinaryRegistry(binaries),
	)

	app, err := darwin.NewApp(
		darwin.WithLogger(logger),
		darwin.WithSmokeTest(30*time.Second), // watchdog only; the page quits as soon as it reports
	)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		return 1
	}

	if err := protocol.AttachDarwin(app, router); err != nil {
		logger.Error("attach_darwin_failed", "error", err.Error())
		return 1
	}

	verified := false
	app.Bind("reportResult", func(_ context.Context, raw json.RawMessage) (any, error) {
		var res struct {
			OK    bool   `json:"ok"`
			BG    string `json:"bg"`
			Len1  int    `json:"len1"`
			Len2  int    `json:"len2"`
			Sum1  uint32 `json:"sum1"`
			Sum2  uint32 `json:"sum2"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			logger.Error("decode_report_failed", "error", err.Error())
			app.Quit()
			return nil, err
		}
		if res.OK {
			verified = true
			logger.Info("protocol_e2e_verified",
				"bg", res.BG,
				"len1", res.Len1,
				"len2", res.Len2,
				"sum1", res.Sum1,
				"sum2", res.Sum2,
			)
		} else {
			logger.Error("protocol_e2e_mismatch",
				"bg", res.BG,
				"len1", res.Len1,
				"len2", res.Len2,
				"sum1", res.Sum1,
				"sum2", res.Sum2,
				"wantSum", wantChecksum,
				"error", res.Error,
			)
		}
		app.Quit()
		return map[string]any{"done": true}, nil
	})

	if _, err := app.CreateWindow(core.WindowOptions{
		Label:  "protocol_e2e",
		Title:  "Gouri Protocol E2E",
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
		logger.Error("protocol_e2e_not_verified")
		return 1
	}
	return 0
}

func TestDarwinWebViewProtocolAndBinaryFetch(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}

	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_PROTOCOL_DARWIN_CHILD=e2e")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("darwin protocol E2E child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"protocol_e2e_verified"`) {
		t.Fatalf("expected protocol_e2e_verified in output, got:\n%s", string(out))
	}
	t.Logf("Darwin WebView protocol E2E output:\n%s", strings.TrimSpace(string(out)))
}

func TestAttachDarwinValidation(t *testing.T) {
	if err := protocol.AttachDarwin(nil, protocol.NewRouter()); err == nil {
		t.Fatal("expected error for nil app")
	}
	if opt := protocol.WithDarwinRouter(nil); opt != nil {
		t.Fatal("expected nil option for nil router")
	}
}
