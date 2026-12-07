(function () {
  "use strict";

  function fnv1a32(bytes) {
    var hash = 0x811c9dc5;
    for (var i = 0; i < bytes.length; i++) {
      hash ^= bytes[i];
      hash = Math.imul(hash, 0x01000193) >>> 0;
    }
    return hash >>> 0;
  }

  function setStatus(id, text, state) {
    var el = document.getElementById(id);
    if (!el) return;
    el.textContent = text;
    el.classList.remove("pass", "fail");
    if (state) {
      el.classList.add(state);
    }
  }

  async function runSmoke() {
    var pong = "";
    var binaryBytes = 0;
    var binaryChecksum = 0;
    var binaryMs = 0;
    var pluginExists = false;
    var errorMsg = "";
    var rangeResult = null;

    try {
      var cfg = await window.__GOURI__.invoke("smokeProbeConfig");

      pong = await window.__TAURI_INTERNALS__.invoke("ping", { msg: "hello" });
      var ipcOK = pong === "pong: hello";
      setStatus("status-ipc", ipcOK ? pong : "MISMATCH: " + pong, ipcOK ? "pass" : "fail");

      var t0 = performance.now();
      var buf = await window.__GOURI__.fetchBinary("frame");
      binaryMs = Math.round((performance.now() - t0) * 100) / 100;
      binaryBytes = buf.byteLength;
      var fullBytes = new Uint8Array(buf);
      binaryChecksum = fnv1a32(fullBytes);

      var binaryOK =
        binaryBytes === cfg.expectedBytes &&
        binaryChecksum === cfg.expectedChecksum;
      if (cfg.rangeStart !== undefined) {
        var response = await fetch("gouri://localhost/binary/frame", {
          headers: { Range: "bytes=" + cfg.rangeStart + "-" + cfg.rangeEnd }
        });
        var partial = new Uint8Array(await response.arrayBuffer());
        var expected = fullBytes.subarray(cfg.rangeStart, cfg.rangeEnd + 1);
        rangeResult = {
          status: response.status,
          contentRange: response.headers.get("Content-Range") || "",
          bytes: partial.byteLength,
          matches: partial.byteLength === expected.byteLength && partial.every(function (byte, i) {
            return byte === expected[i];
          })
        };
        binaryOK = binaryOK && rangeResult.status === 206 && rangeResult.matches &&
          rangeResult.contentRange === "bytes " + cfg.rangeStart + "-" + cfg.rangeEnd + "/" + cfg.expectedBytes;
      }
      setStatus(
        "status-binary",
        binaryBytes + " B | fnv1a=" + binaryChecksum + " | " + binaryMs + " ms",
        binaryOK ? "pass" : "fail"
      );

      pluginExists = Boolean(
        await window.__GOURI__.invoke("plugin:fs|exists", { path: cfg.probePath })
      );
      setStatus(
        "status-plugin",
        "exists=" + String(pluginExists),
        pluginExists ? "pass" : "fail"
      );

      var ok = ipcOK && binaryOK && pluginExists;
      setStatus("status-overall", ok ? "PASS" : "FAIL", ok ? "pass" : "fail");

      await window.__GOURI__.invoke("reportSmokeResult", {
        ok: ok,
        pong: String(pong),
        binaryBytes: binaryBytes,
        binaryChecksum: binaryChecksum,
        binaryMs: binaryMs,
        pluginExists: pluginExists,
        range: rangeResult,
        domTitle: document.title,
        error: errorMsg
      });
    } catch (err) {
      errorMsg = String(err);
      setStatus("status-overall", "FAIL", "fail");
      try {
        await window.__GOURI__.invoke("reportSmokeResult", {
          ok: false,
          pong: String(pong),
          binaryBytes: binaryBytes,
          binaryChecksum: binaryChecksum,
          binaryMs: binaryMs,
          pluginExists: pluginExists,
          range: rangeResult,
          domTitle: document.title,
          error: errorMsg
        });
      } catch (_) {
        // Best-effort failure report; Go watchdog handles timeout.
      }
    }
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", runSmoke);
  } else {
    runSmoke();
  }
})();
