// Gate 4 harness page. Every observation is reported to the Go side through
// the gate4_obs command; the driver asserts on these lines. Events carry
// isTrusted so the driver can prove they came from genuine OS input rather
// than script-dispatched events.
(function () {
  "use strict";
  var G = window.__GOURI__;
  var T = window.__TAURI_INTERNALS__;
  var label = G.currentWindowLabel();

  function obs(event, data) {
    return G.invoke("gate4_obs", { event: event, data: data || {} }).catch(function () {});
  }
  function mods(e) {
    return { shift: e.shiftKey, ctrl: e.ctrlKey, alt: e.altKey, meta: e.metaKey };
  }
  function $(sel) { return document.querySelector(sel); }
  window.addEventListener("error", function (e) { obs("page.error", { message: String(e.message) }); });
  window.addEventListener("unhandledrejection", function (e) { obs("page.error", { message: String(e.reason) }); });

  // ---- HTML5 in-page drag and drop between two lists ----------------------
  var dragOverCount = {};
  document.querySelectorAll(".item").forEach(function (el) {
    el.addEventListener("dragstart", function (e) {
      e.dataTransfer.setData("text/plain", el.id);
      e.dataTransfer.effectAllowed = "move";
      obs("dnd.dragstart", { id: el.id, trusted: e.isTrusted });
    });
    el.addEventListener("dragend", function (e) {
      obs("dnd.dragend", { id: el.id, trusted: e.isTrusted, dropEffect: e.dataTransfer.dropEffect });
    });
  });
  ["list-a", "list-b"].forEach(function (id) {
    var list = document.getElementById(id);
    list.addEventListener("dragenter", function (e) {
      e.preventDefault();
      obs("dnd.dragenter", { list: id, trusted: e.isTrusted });
    });
    list.addEventListener("dragover", function (e) {
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
      dragOverCount[id] = (dragOverCount[id] || 0) + 1;
      if (dragOverCount[id] === 1 || dragOverCount[id] % 10 === 0) {
        obs("dnd.dragover", { list: id, count: dragOverCount[id], trusted: e.isTrusted });
      }
    });
    list.addEventListener("drop", function (e) {
      e.preventDefault();
      var itemId = e.dataTransfer.getData("text/plain");
      var item = document.getElementById(itemId);
      if (item) { list.appendChild(item); }
      obs("dnd.drop", {
        list: id, item: itemId, trusted: e.isTrusted,
        listA: childIds("list-a"), listB: childIds("list-b")
      });
    });
  });
  function childIds(id) {
    return Array.prototype.map.call(document.getElementById(id).children, function (c) { return c.id; });
  }

  // ---- Mouse: click, double-click, context menu ---------------------------
  // Any press that reaches the page, whatever its target. The harness uses it
  // to tell input that never arrived from a click handler that never ran.
  window.__fiLog = [];
  function fiRec(ev, extra) {
    var rec = { ev: ev, pt: performance.now(), t: Date.now(), hasFocus: document.hasFocus() };
    if (extra) { for (var k in extra) { rec[k] = extra[k]; } }
    window.__fiLog.push(rec);
    return rec;
  }
  function fiWMR(tag) {
    try {
      if (window.chrome && window.chrome.webview) {
        window.chrome.webview.postMessage("PROBE371:" + tag + ":" + performance.now().toFixed(2));
      }
    } catch (e) {}
  }
  var fiActive = false;
  document.addEventListener("pointerdown", function (e) {
    var tid = e.target && e.target.id || "";
    if (tid === "file-input") { fiActive = true; fiRec("doc.pointerdown", { target: tid }); }
    obs("page.pointerdown", { button: e.button, trusted: e.isTrusted, target: tid, x: e.clientX, y: e.clientY, hasFocus: document.hasFocus(), pt: performance.now() });
  }, true);
  ["pointerup", "mousedown", "mouseup", "click"].forEach(function (type) {
    document.addEventListener(type, function (e) {
      var tid = e.target && e.target.id || "";
      if (fiActive || tid === "file-input") {
        fiRec("doc." + type, { target: tid });
        
        obs("file.probe." + type, { button: e.button, buttons: e.buttons, detail: e.detail, trusted: e.isTrusted, target: tid, x: e.clientX, y: e.clientY, hasFocus: document.hasFocus(), pt: performance.now() });
        if (type === "click") { fiActive = false; }
      }
    }, true);
  });
  var ct = $("#click-target");
  ["mousedown", "mouseup", "click", "dblclick", "contextmenu", "auxclick"].forEach(function (type) {
    ct.addEventListener(type, function (e) {
      if (type === "contextmenu") { e.preventDefault(); }
      obs("mouse." + type, { button: e.button, buttons: e.buttons, detail: e.detail, trusted: e.isTrusted, mods: mods(e) });
    });
  });

  // ---- Keyboard and text input --------------------------------------------
  ["text", "paste"].forEach(function (id) {
    var el = document.getElementById(id);
    el.addEventListener("keydown", function (e) {
      obs("key.down", { target: id, key: e.key, code: e.code, trusted: e.isTrusted, mods: mods(e), composing: e.isComposing });
    });
    el.addEventListener("keyup", function (e) {
      obs("key.up", { target: id, key: e.key, code: e.code, trusted: e.isTrusted, mods: mods(e) });
    });
    el.addEventListener("input", function (e) {
      obs("text.input", { target: id, value: el.value, inputType: e.inputType, data: e.data, trusted: e.isTrusted, composing: e.isComposing });
    });
    ["compositionstart", "compositionupdate", "compositionend"].forEach(function (type) {
      el.addEventListener(type, function (e) { obs("text." + type, { target: id, data: e.data, trusted: e.isTrusted }); });
    });
    ["copy", "paste", "cut"].forEach(function (type) {
      el.addEventListener(type, function (e) {
        var text = "";
        if (type === "paste" && e.clipboardData) { text = e.clipboardData.getData("text/plain"); }
        obs("clip." + type, { target: id, text: text, trusted: e.isTrusted });
      });
    });
    el.addEventListener("select", function () {
      obs("text.select", { target: id, start: el.selectionStart, end: el.selectionEnd, length: el.value.length });
    });
  });
  document.addEventListener("selectionchange", function () {
    var a = document.activeElement;
    if (a && (a.id === "text" || a.id === "paste")) {
      obs("text.selection", { target: a.id, start: a.selectionStart, end: a.selectionEnd, length: a.value.length });
    }
  });

  // ---- Wheel scroll --------------------------------------------------------
  var sb = $("#scroll-box");
  var wheelCount = 0;
  sb.addEventListener("wheel", function (e) {
    wheelCount++;
    if (wheelCount <= 3) { obs("scroll.wheel", { deltaY: e.deltaY, deltaMode: e.deltaMode, trusted: e.isTrusted }); }
  }, { passive: true });
  var scrollTimer = null;
  sb.addEventListener("scroll", function () {
    clearTimeout(scrollTimer);
    scrollTimer = setTimeout(function () { obs("scroll.settled", { scrollTop: sb.scrollTop }); }, 150);
  });

  // ---- Window lifecycle -----------------------------------------------------
  var resizeTimer = null;
  window.addEventListener("resize", function () {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(function () {
      obs("window.resize", { innerWidth: window.innerWidth, innerHeight: window.innerHeight });
    }, 150);
  });
  window.addEventListener("focus", function () { obs("window.focus", {}); });
  window.addEventListener("blur", function () { obs("window.blur", {}); });
  document.addEventListener("visibilitychange", function () {
    obs("window.visibility", { state: document.visibilityState });
  });
  document.addEventListener("fullscreenchange", function () {
    obs("window.domfullscreen", { on: !!document.fullscreenElement });
  });

  function win(cmd, extra) {
    var args = { label: label };
    if (extra) { for (var k in extra) { args[k] = extra[k]; } }
    return T.invoke("plugin:window|" + cmd, args);
  }
  $("#btn-minimize").addEventListener("click", function (e) {
    obs("btn.minimize", { trusted: e.isTrusted });
    win("minimize").catch(function (err) { obs("error.minimize", { message: String(err) }); });
  });
  $("#btn-fullscreen").addEventListener("click", function (e) {
    obs("btn.fullscreen", { trusted: e.isTrusted });
    win("is_fullscreen").then(function (on) {
      return win("set_fullscreen", { value: !on, fullscreen: !on });
    }).catch(function (err) { obs("error.fullscreen", { message: String(err) }); });
  });

  // ---- Multi-window -------------------------------------------------------
  $("#btn-open-second").addEventListener("click", function (e) {
    obs("btn.open-second", { trusted: e.isTrusted });
    G.invoke("plugin:window|create", {
      label: "second", title: "Gate4 Second", url: "second.html", width: 420, height: 300
    }).then(function (r) { obs("second.created", { result: r }); })
      .catch(function (err) { obs("error.open-second", { message: String(err) }); });
  });
  $("#btn-emit-second").addEventListener("click", function (e) {
    obs("btn.emit-second", { trusted: e.isTrusted });
    G.emitTo("second", "gate4:ping", { from: label, n: 1 })
      .catch(function (err) { obs("error.emit-second", { message: String(err) }); });
  });
  G.listen("gate4:pong", function (ev) { obs("event.pong", { payload: ev.payload }); });
  G.listen("gate4:broadcast", function (ev) { obs("event.broadcast", { payload: ev.payload }); });
  G.listen("tauri://destroyed", function (ev) { obs("event.destroyed", { payload: ev.payload }); });

  // ---- Native menu accelerator ----------------------------------------------
  G.listen("gate4:menu", function (ev) { obs("menu.activated", { payload: ev.payload }); });

  // ---- Script dialogs -------------------------------------------------------
  function timed(name, fn) {
    var t0 = Date.now();
    obs("dialog." + name + ".open", {});
    var result = fn();
    obs("dialog." + name + ".closed", { result: result === undefined ? "undefined" : result, ms: Date.now() - t0 });
  }
  $("#btn-alert").addEventListener("click", function () { timed("alert", function () { return window.alert("gate4 alert"); }); });
  $("#btn-confirm").addEventListener("click", function () { timed("confirm", function () { return window.confirm("gate4 confirm"); }); });
  $("#btn-prompt").addEventListener("click", function () { timed("prompt", function () { return window.prompt("gate4 prompt", ""); }); });

  // ---- File input -------------------------------------------------------------
  var fi = $("#file-input");
  fi.addEventListener("click", function (e) { fiRec("fi.click", { trusted: e.isTrusted }); for (var i=0; i<24; i++) obs("file.burst", {i:i}); obs("file.click", { trusted: e.isTrusted, hasFocus: document.hasFocus(), pt: performance.now() }); });
  fi.addEventListener("cancel", function () { fiRec("fi.cancel", { files: fi.files.length }); fiWMR("fi.cancel"); obs("file.cancel", { files: fi.files.length, hasFocus: document.hasFocus(), pt: performance.now() }); });
  fi.addEventListener("change", function () {
    fiRec("fi.change", { files: fi.files.length });
    obs("file.change", { files: Array.prototype.map.call(fi.files, function (f) { return f.name; }), pt: performance.now() });
  });

  // ---- target=_blank link -------------------------------------------------------
  $("#link-blank").addEventListener("click", function (e) {
    obs("link.click", { trusted: e.isTrusted, href: e.currentTarget.href });
  });
  window.addEventListener("pagehide", function () { obs("page.hide", { href: location.href }); });

  // ---- Blob download ------------------------------------------------------------
  $("#btn-download").addEventListener("click", function (e) {
    var blob = new Blob(["gate4-download-payload"], { type: "application/octet-stream" });
    var a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = "gate4-blob.bin";
    document.body.appendChild(a);
    a.click();
    a.remove();
    obs("download.clicked", { trusted: e.isTrusted });
  });

  // ---- Custom scheme Range-served <video> -----------------------------------------
  var player = $("#player");
  $("#btn-play").addEventListener("click", function (e) {
    obs("player.load", { trusted: e.isTrusted });
    player.src = "asset/sample.wav";
    player.load();
  });
  player.addEventListener("loadedmetadata", function () {
    obs("player.loadedmetadata", { duration: player.duration });
    player.currentTime = player.duration * 0.75;
  });
  player.addEventListener("seeked", function () {
    obs("player.seeked", { currentTime: player.currentTime, duration: player.duration });
  });
  player.addEventListener("error", function () {
    var err = player.error;
    obs("player.error", { code: err ? err.code : -1, message: err ? String(err.message || "") : "" });
  });

  // ---- OS file drop (runtime drag-drop events) ------------------------------------
  ["drag-enter", "drag-over", "drag-drop", "drag-leave"].forEach(function (name) {
    var n = 0;
    G.listen("tauri://" + name, function (ev) {
      n++;
      if (name !== "drag-over" || n === 1) { obs("os." + name, { payload: ev.payload }); }
    });
  });
  var dz = $("#drop-zone");
  ["dragenter", "drop"].forEach(function (type) {
    dz.addEventListener(type, function (e) {
      e.preventDefault();
      var files = e.dataTransfer ? Array.prototype.map.call(e.dataTransfer.files || [], function (f) { return f.name; }) : [];
      var types = e.dataTransfer ? Array.prototype.slice.call(e.dataTransfer.types || []) : [];
      obs("dropzone." + type, { files: files, types: types, trusted: e.isTrusted });
    });
  });
  dz.addEventListener("dragover", function (e) { e.preventDefault(); });

  // ---- Pointer calibration: the driver moves the real pointer to a known
  // screen point and reads back where the page saw it.
  var lastMove = null;
  window.addEventListener("mousemove", function (e) {
    lastMove = { clientX: e.clientX, clientY: e.clientY, trusted: e.isTrusted, t: Date.now() };
  }, true);

  // ---- Driver command channel ---------------------------------------------------------
  function reply(id, data) { return G.invoke("gate4_reply", { id: id, data: data }); }
  // Window drag region: what Tauri's data-tauri-drag-region does on mousedown.
  $("#drag-handle").addEventListener("mousedown", function (e) {
    if (e.button !== 0) { return; }
    obs("drag-handle.mousedown", { trusted: e.isTrusted });
    T.invoke("plugin:window|start_dragging", { label: label })
      .then(function () { obs("drag-handle.started", {}); })
      .catch(function (err) { obs("drag-handle.error", { message: String(err) }); });
  });

  // Cross-origin frame probe. A data: URL frame (opaque origin) calls the app command
  // gate4_obs over both roads of the runtime, without its script: a message to the native
  // handler and a request to the ipc: scheme. It must be refused, as Tauri refuses origins
  // that no capability allows. It gets the invoke key of the page, so that the key alone is
  // not what stops it. The page's own frame first makes the same call through the runtime,
  // so that a command which cannot run at all does not make the check pass.
  function probe(eventName, key, address) {
    var h = window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.ipc;
    var w = window.chrome && window.chrome.webview;
    var args = { event: eventName, data: {} };
    var msg = JSON.stringify({ cmd: "gate4_obs", callback: 1, error: 2, payload: args, options: {}, __TAURI_INVOKE_KEY__: key });
    var posted = false, err = "";
    try {
      if (h) { h.postMessage(msg); posted = true; } else if (w) { w.postMessage(msg); posted = true; }
    } catch (e) { err = String(e); }
    fetch(address, {
      method: "POST", body: JSON.stringify(args),
      headers: { "Content-Type": "application/json", "Tauri-Callback": "1", "Tauri-Error": "2", "Tauri-Invoke-Key": key }
    }).catch(function () {});
    return { hasHandler: !!(h || w), posted: posted, error: err };
  }
  // The key is in a closure of the runtime. A script in the page itself can see it on its way into a request.
  var probeKey = (function () {
    var set = Headers.prototype.set;
    return new Promise(function (resolve) {
      Headers.prototype.set = function (name, value) {
        if (/^Tauri-Invoke-Key$/i.test(name)) { Headers.prototype.set = set; resolve(value); }
        return set.call(this, name, value);
      };
      T.invoke("plugin:window|title", { label: label }).catch(function () {});
    });
  })();
  window.addEventListener("message", function (e) {
    if (e.data && e.data.gate4Iframe) {
      obs("iframe.loaded", { hasHandler: !!e.data.hasHandler, posted: !!e.data.posted, error: e.data.error || "" });
    }
  });

  var handlers = {
    probeControl: function () {
      return T.invoke("gate4_obs", { event: "iframe.control", data: {} }).then(function () { return { ok: true }; });
    },
    loadIframe: function () { return probeKey.then(function (key) {
      var src = "<!doctype html><script>var r = (" + probe.toString() + ")(\"iframe.reached\", " + JSON.stringify(key) + ", " + JSON.stringify(T.convertFileSrc("gate4_obs", "ipc")) + ");" +
        "parent.postMessage({gate4Iframe: true, hasHandler: r.hasHandler, posted: r.posted, error: r.error}, \"*\");<\/script>";
      var f = document.createElement("iframe");
      f.id = "probe-frame";
      f.style.cssText = "position:absolute;left:770px;top:10px;width:100px;height:60px;border:1px solid #888";
      f.src = "data:text/html," + encodeURIComponent(src);
      document.body.appendChild(f);
      return { ok: true };
    }); },
    rect: function (a) {
      var el = document.querySelector(a.selector);
      if (!el) { return { found: false }; }
      var r = el.getBoundingClientRect();
      return { found: true, x: r.left, y: r.top, w: r.width, h: r.height, innerW: window.innerWidth, innerH: window.innerHeight, dpr: window.devicePixelRatio };
    },
    focus: function (a) {
      var el = document.querySelector(a.selector);
      if (!el) { return { ok: false }; }
      el.focus();
      return { ok: document.activeElement === el, hasFocus: document.hasFocus() };
    },
    state: function () {
      var t = $("#text"), p = $("#paste");
      return {
        listA: childIds("list-a"), listB: childIds("list-b"),
        text: t.value, paste: p.value, scrollTop: sb.scrollTop,
        innerWidth: window.innerWidth, innerHeight: window.innerHeight,
        hasFocus: document.hasFocus(), visibility: document.visibilityState,
        href: location.href, active: document.activeElement ? document.activeElement.id : ""
      };
    },
    playerSrc: function (a) {
      if (a.viaBlob) {
        fetch(a.src).then(function (r) { return r.blob(); }).then(function (b) {
          obs("player.blob", { size: b.size, type: b.type });
          player.src = URL.createObjectURL(b);
          player.load();
        }).catch(function (err) { obs("player.error", { code: -2, message: String(err) }); });
      } else {
        player.src = a.src;
        player.load();
      }
      return { ok: true };
    },
    lastMove: function () { return lastMove || { none: true }; },
    // Window getters through the same commands @tauri-apps/api sends.
    windowTitle: function () {
      return T.invoke("plugin:window|title", { label: label }).then(function (t) { return { title: t }; });
    },
    setTitleViaApi: function (a) {
      return T.invoke("plugin:window|set_title", { label: label, value: a.title }).then(function () { return { ok: true }; });
    },
    // window.__TAURI__ (app.withGlobalTauri): its shape and two calls through it.
    globalTauri: function () {
      var g = window.__TAURI__;
      if (!g) { return { present: false }; }
      var plugins = ["fs", "dialog", "shell", "opener", "os", "process", "clipboardManager", "notification", "globalShortcut", "updater", "log"];
      return g.window.getCurrentWindow().title().then(function (title) {
        return g.core.invoke("gate4_obs", { event: "global-tauri.invoke", data: { ok: true } }).then(function () {
          return {
            present: true,
            keys: Object.keys(g).sort(),
            plugins: plugins.filter(function (p) { return !!g[p]; }),
            label: g.window.getCurrentWindow().label,
            title: title,
            isTauri: g.core.isTauri()
          };
        });
      });
    },
    // Window flags through Tauri's is_* commands, read in one round trip.
    windowFlags: function () {
      var names = ["resizable", "decorated", "always_on_top", "maximizable", "minimizable", "closable", "enabled"];
      return Promise.all(names.map(function (n) {
        return G.invoke("plugin:window|is_" + n, { label: label });
      })).then(function (vals) {
        var out = {};
        names.forEach(function (n, i) { out[n] = vals[i]; });
        return out;
      });
    },
    // Any boolean set_* window command with upstream's {label, value}.
    setWindowFlag: function (a) {
      return G.invoke("plugin:window|set_" + a.flag, { label: label, value: a.value }).then(function () { return { ok: true }; });
    },
    cursorPosition: function () {
      return T.invoke("plugin:window|cursor_position").then(function (p) { return p; });
    },
    fiLog: function () { return window.__fiLog || []; },
    clearText: function () { $("#text").value = ""; $("#paste").value = ""; return { ok: true }; }
  };
  G.listen("gate4:cmd", function (ev) {
    var p = ev.payload || {};
    var fn = handlers[p.op];
    var data;
    try {
      data = fn ? fn(p.args || {}) : { error: "unknown op " + p.op };
    } catch (err) {
      data = { error: String(err) };
    }
    if (data && typeof data.then === "function") {
      data.then(function (v) { reply(p.id, v); }, function (err) { reply(p.id, { error: String(err) }); });
      return;
    }
    reply(p.id, data);
  }).then(function () {
    obs("ready", { href: location.href, label: label, dpr: window.devicePixelRatio, innerWidth: window.innerWidth, innerHeight: window.innerHeight });
  });
})();
