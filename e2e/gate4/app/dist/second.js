// Second-window page for the Gate 4 multi-window scenario.
(function () {
  "use strict";
  var G = window.__GOURI__;
  var T = window.__TAURI_INTERNALS__;
  var label = G.currentWindowLabel();
  function obs(event, data) {
    return G.invoke("gate4_obs", { event: event, data: data || {} }).catch(function () {});
  }
  G.listen("gate4:ping", function (ev) {
    obs("event.ping", { payload: ev.payload });
    G.emitTo("main", "gate4:pong", { from: label, echo: ev.payload })
      .catch(function (err) { obs("error.pong", { message: String(err) }); });
  });
  document.getElementById("btn-close-self").addEventListener("click", function (e) {
    obs("btn.close-self", { trusted: e.isTrusted });
    T.invoke("plugin:window|close", { label: label })
      .catch(function (err) { obs("error.close-self", { message: String(err) }); });
  });
  var lastMove = null;
  window.addEventListener("mousemove", function (e) {
    lastMove = { clientX: e.clientX, clientY: e.clientY, trusted: e.isTrusted, t: Date.now() };
  }, true);
  function reply(id, data) { return G.invoke("gate4_reply", { id: id, data: data }); }
  G.listen("gate4:cmd", function (ev) {
    var p = ev.payload || {};
    var data;
    if (p.op === "rect") {
      var el = document.querySelector(p.args.selector);
      if (el) {
        var r = el.getBoundingClientRect();
        data = { found: true, x: r.left, y: r.top, w: r.width, h: r.height, innerW: window.innerWidth, innerH: window.innerHeight };
      } else {
        data = { found: false };
      }
    } else if (p.op === "lastMove") {
      data = lastMove || { none: true };
    } else if (p.op === "armClose") {
      // Like onCloseRequested: listen, then tell the runtime JS intercepts close.
      G.listen("tauri://close-requested", function (e) {
        obs("close.requested", { payload: e.payload === undefined ? null : e.payload });
      }).then(function () {
        return T.invoke("plugin:window|set_close_listener", { label: label, enabled: true });
      }).then(function () {
        reply(p.id, { armed: true });
      }).catch(function (err) {
        reply(p.id, { armed: false, error: String(err) });
      });
      return;
    } else if (p.op === "destroy") {
      // Reply first: once the window is destroyed its page can no longer answer.
      reply(p.id, { ok: true }).then(function () {
        return T.invoke("plugin:window|destroy", { label: label });
      }).catch(function (err) { obs("error.destroy", { message: String(err) }); });
      return;
    } else if (p.op === "windowFlags") {
      // Window flags through Tauri's is_* commands, read in one round trip.
      var names = ["resizable", "decorated", "always_on_top", "maximizable", "minimizable", "closable"];
      Promise.all(names.map(function (n) {
        return T.invoke("plugin:window|is_" + n, { label: label });
      })).then(function (vals) {
        var out = {};
        names.forEach(function (n, i) { out[n] = vals[i]; });
        reply(p.id, out);
      }).catch(function (err) { reply(p.id, { error: String(err) }); });
      return;
    } else if (p.op === "setWindowFlag") {
      // set_* with upstream's {label, value}.
      T.invoke("plugin:window|set_" + p.args.flag, { label: label, value: p.args.value })
        .then(function () { reply(p.id, { ok: true }); })
        .catch(function (err) { reply(p.id, { ok: false, error: String(err) }); });
      return;
    } else if (p.op === "state") {
      data = { hasFocus: document.hasFocus(), href: location.href };
    } else {
      data = { error: "unknown op " + p.op };
    }
    reply(p.id, data);
  }).then(function () {
    G.emitTo("main", "gate4:broadcast", { from: label, ready: true }).catch(function () {});
    obs("ready", { href: location.href, label: label });
  });
})();
