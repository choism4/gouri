(function () {
  "use strict";
  function setStatus(id, text, state) {
    var el = document.getElementById(id);
    if (!el) return;
    el.textContent = text;
    el.classList.remove("pass", "fail");
    if (state) el.classList.add(state);
  }
  async function run() {
    try {
      var pong = await window.__TAURI__.core.invoke("ping", { msg: "hello" });
      var ok = pong === "pong: hello";
      setStatus("status-ipc", ok ? pong : "MISMATCH: " + pong, ok ? "pass" : "fail");
      setStatus("status-overall", ok ? "PASS" : "FAIL", ok ? "pass" : "fail");
    } catch (err) {
      setStatus("status-ipc", String(err), "fail");
      setStatus("status-overall", "FAIL", "fail");
    }
  }
  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", run);
  } else {
    run();
  }
})();
