// The parity page. It runs unchanged on Tauri and on Gouri and touches only
// window.__TAURI__ and the DOM, so a difference between two traces is a
// difference between the runtimes.
//
// Everything it observes goes to the driver through trace_obs with a page-local
// sequence number: invokes may overtake each other, the sequence is the order
// in which the page saw things. A reload starts a new document with its own
// sequence.
(function () {
  "use strict";
  var T = window.__TAURI__;
  var W = T.window;
  var self = W.getCurrentWindow();
  var label = self.label;
  var seq = 0;

  function $(sel) { return document.querySelector(sel); }

  var doc = Date.now().toString(36) + "-" + Math.random().toString(36).slice(2);

  // plain turns a value into JSON without losing what JSON cannot say: a member
  // with a leading "$" names the kind of value, and real members of that form
  // get another "$".
  function Mark(json) { this.json = json; }
  function plain(v) {
    try { return encode(v, 0); } catch (e) { return { $unencodable: message(e) }; }
  }
  function encode(v, depth) {
    if (v instanceof Mark) return v.json;
    if (depth > 40) throw new Error("nested too deeply");
    if (v === null || typeof v === "string" || typeof v === "boolean") return v;
    if (typeof v === "number") return isFinite(v) ? v : { $number: String(v) };
    if (typeof v !== "object") return { $kind: typeof v, text: v === undefined ? "" : String(v) };
    if (typeof v.toJSON === "function") return encode(v.toJSON(), depth + 1);
    if (v instanceof Uint8Array) return "bytes " + Array.from(v).join(" ");
    if (Array.isArray(v)) return v.map(function (e) { return encode(e, depth + 1); });
    var out = {};
    Object.keys(v).forEach(function (k) { out[k.charAt(0) === "$" ? "$" + k : k] = encode(v[k], depth + 1); });
    return out;
  }
  function message(e) { return String(e && e.message ? e.message : e); }
  function rejected(e) { return new Mark({ $rejected: message(e) }); }

  // Functions of plugins take and give bytes, which JSON does not have.
  // revive makes what JSON has not: bytes, and a function that notes what it is called with.
  function revive(v) {
    if (v && v.$bytes) return new Uint8Array(v.$bytes);
    return v && v.$note ? function (x) { obs(v.$note, x); } : v;
  }
  function outcome(run) {
    return Promise.resolve().then(run).then(
      function (v) { return { ok: true, value: plain(v === undefined ? null : v) }; },
      function (e) { return { ok: false, error: message(e) }; }
    );
  }
  var store, socket, messages;

  function obs(event, data) {
    seq += 1;
    T.core.invoke("trace_obs", { doc: doc, seq: seq, event: event, data: plain(data || {}) }).catch(function () {});
  }

  window.addEventListener("error", function (e) { obs("dom:error", { message: String(e.message) }); });
  window.addEventListener("unhandledrejection", function (e) { obs("dom:unhandledrejection", { message: String(e.reason) }); });

  // ---- runtime events -------------------------------------------------------
  // `for` names the window an event is about, as subscribed by this page.
  var vetoClose = false;
  var ownEvents = [
    "tauri://resize", "tauri://move", "tauri://focus", "tauri://blur",
    "tauri://scale-change", "tauri://theme-changed", "tauri://drag-enter",
    "tauri://drag-over", "tauri://drag-drop", "tauri://drag-leave"
  ];
  var createdEvents = ["tauri://window-created", "tauri://webview-created"];

  function subscribe() {
    var own = { target: { kind: "WebviewWindow", label: label } };
    var subs = ownEvents.map(function (name) {
      return T.event.listen(name, function (e) {
        obs(name, { payload: e.payload });
        if (name === "tauri://scale-change") followLayout();
      }, own);
    });
    createdEvents.forEach(function (name) {
      subs.push(T.event.listen(name, function (e) { obs(name, { payload: e.payload }); }));
    });
    return Promise.all(subs);
  }

  // ---- DOM events -----------------------------------------------------------
  function dom(target, name, pick) {
    target.addEventListener(name, function (e) {
      var data = pick ? pick(e) : {};
      data.trusted = e.isTrusted;
      obs("dom:" + name, data);
    }, true);
  }
  function where(e) { return { on: e.target && e.target.id ? e.target.id : String(e.target && e.target.nodeName) }; }
  function keys(e) {
    var d = { key: e.key, code: e.code, shift: e.shiftKey, ctrl: e.ctrlKey, alt: e.altKey, meta: e.metaKey };
    if (ime) { d.keyCode = e.keyCode; d.composing = e.isComposing; }
    return d;
  }
  function mouse(e) { var d = where(e); d.button = e.button; d.detail = e.detail; return d; }
  function files(e) {
    var d = where(e);
    d.types = e.dataTransfer ? Array.prototype.slice.call(e.dataTransfer.types) : [];
    d.files = e.dataTransfer ? e.dataTransfer.files.length : 0;
    return d;
  }

  window.addEventListener("resize", function (e) {
    obs("dom:resize", { w: window.innerWidth, h: window.innerHeight, trusted: e.isTrusted });
    followLayout();
  });
  window.addEventListener("focus", function (e) { obs("dom:window-focus", { trusted: e.isTrusted }); });
  window.addEventListener("blur", function (e) { obs("dom:window-blur", { trusted: e.isTrusted }); });
  window.addEventListener("pagehide", function (e) { obs("dom:pagehide", { persisted: e.persisted }); });
  document.addEventListener("visibilitychange", function () { obs("dom:visibilitychange", { state: document.visibilityState }); });
  ["fullscreenchange", "webkitfullscreenchange", "fullscreenerror"].forEach(function (name) {
    document.addEventListener(name, function () { obs("dom:" + name, { element: fullscreenId() }); });
  });
  ["mousedown", "mouseup", "click", "dblclick", "contextmenu"].forEach(function (n) { dom(document, n, mouse); });
  ["keydown", "keyup"].forEach(function (n) { dom(document, n, keys); });
  ["copy", "cut", "paste"].forEach(function (n) { dom(document, n, where); });
  dom(document, "input", function (e) { var d = where(e); d.inputType = e.inputType; d.value = e.target.value; return imeInput(e, d); });
  ["dragenter", "dragleave", "drop"].forEach(function (n) { dom(document, n, files); });
  // An unhandled drop navigates to the file; the page opts out like a real app.
  ["dragover", "drop"].forEach(function (n) {
    document.addEventListener(n, function (e) { e.preventDefault(); });
  });

  // ---- text through an input method -----------------------------------------
  // Only a scenario about it asks for this, so the others record what they always did.
  var ime = false;
  function caret(el) { return { start: el.selectionStart, end: el.selectionEnd }; }
  function imeInput(e, d) {
    if (ime) { d.data = e.data; d.composing = e.isComposing; d.caret = caret(e.target); }
    return d;
  }
  function watchIME() {
    if (ime) return true;
    ime = true;
    ["compositionstart", "compositionupdate", "compositionend"].forEach(function (n) {
      dom(document, n, function (e) { var d = where(e); d.data = e.data; d.value = e.target.value; return d; });
    });
    dom(document, "beforeinput", function (e) {
      var d = where(e); d.inputType = e.inputType; d.value = e.target.value; return imeInput(e, d);
    });
    return true;
  }

  // ---- native views of the app that lie with the page -------------------------
  // Each one covers an element, or a strip the webview leaves free. The page is
  // what knows the layout, so it tells the app again when that changes.
  var nativeViews = [], placing = false, placeAgain = false;
  var slots = {
    stretch: "left:10px;top:420px;right:20px;bottom:20px;background:#fdd",
    corner: "right:20px;top:10px;width:270px;height:150px;background:#dfd"
  };
  function placeNative(v) {
    var room = !v.shrink ? Promise.resolve() : Promise.all([self.innerSize(), self.scaleFactor()]).then(function (r) {
      return T.webview.getCurrentWebview().setSize(new T.dpi.LogicalSize(r[0].width / r[1] - v.leave, r[0].height / r[1]));
    });
    return room.then(function () {
      var r = v.slot ? v.slot.getBoundingClientRect() : { x: 0, y: 0, width: 0, height: 0 };
      return T.core.invoke("native_view", {
        name: v.name, mode: v.mode, x: r.x, y: r.y, w: r.width, h: r.height, inner: window.innerHeight, leave: v.leave
      });
    });
  }
  // How often a layout changes on the way varies, so only a failure is reported;
  // where the views end up is read from the system.
  function followLayout() {
    if (!nativeViews.length) return;
    if (placing) { placeAgain = true; return; }
    placing = true;
    placeAgain = false;
    nativeViews.reduce(function (p, v) { return p.then(function () { return placeNative(v); }); }, Promise.resolve())
      .then(null, function (e) { obs("api:nativeView", { ok: false, error: message(e) }); })
      .then(function () { placing = false; if (placeAgain) followLayout(); });
  }

  // ---- buttons a real click presses -----------------------------------------
  function call(name, fn) {
    return Promise.resolve().then(fn).then(
      function (v) { obs("api:" + name, { ok: true, value: v }); },
      function (e) { obs("api:" + name, { ok: false, error: message(e) }); });
  }
  function openWindow(opts) {
    var o = Object.assign({ url: "index.html", title: "Parity " + opts.label, width: 640, height: 480 }, opts);
    var name = o.label;
    delete o.label;
    return new Promise(function (resolve, reject) {
      var w = new T.webviewWindow.WebviewWindow(name, o);
      w.once("tauri://created", function () { resolve(name); });
      w.once("tauri://error", function (e) { reject(e.payload); });
    });
  }
  ["click", "cancel", "change"].forEach(function (kind) {
    var picker = $("#picker");
    picker.addEventListener(kind, function (e) {
      obs("picker." + kind, { files: picker.files.length, trusted: e.isTrusted });
    });
  });
  function onClick(id, fn) { $("#" + id).addEventListener("click", fn); }
  onClick("btn-maximize", function () { call("toggleMaximize", function () { return self.toggleMaximize(); }); });
  onClick("btn-minimize", function () { call("minimize", function () { return self.minimize(); }); });
  onClick("btn-os-fullscreen", function () {
    call("setFullscreen", function () { return self.isFullscreen().then(function (on) { return self.setFullscreen(!on); }); });
  });
  onClick("btn-html-fullscreen", function () {
    call("requestFullscreen", function () {
      var el = $("#fs-target");
      if (el.requestFullscreen) return el.requestFullscreen();
      if (el.webkitRequestFullscreen) return el.webkitRequestFullscreen();
      throw new Error("no element fullscreen API");
    });
  });
  onClick("btn-second", function () { call("openSecond", function () { return openWindow({ label: "second", center: true }); }); });
  onClick("btn-hide", function () { call("hide", function () { return self.hide(); }); });
  onClick("btn-close", function () { call("close", function () { return self.close(); }); });

  // ---- state ----------------------------------------------------------------
  function fullscreenId() {
    var el = document.fullscreenElement || document.webkitFullscreenElement;
    return el ? el.id : null;
  }
  // Each getter is recorded on its own: one that rejects is an observation.
  function getters(win) {
    var names = ["innerSize", "outerSize", "innerPosition", "outerPosition", "scaleFactor", "title", "theme",
      "isFullscreen", "isMinimized", "isMaximized", "isFocused", "isDecorated", "isResizable", "isMaximizable",
      "isMinimizable", "isClosable", "isVisible", "isEnabled", "isAlwaysOnTop"];
    var out = {};
    return names.reduce(function (p, n) {
      return p.then(function () {
        if (typeof win[n] !== "function") { out[n] = new Mark({ $kind: "no such method", text: "" }); return; }
        return win[n]().then(function (v) { out[n] = v; }, function (e) { out[n] = rejected(e); });
      });
    }, Promise.resolve()).then(function () { return out; });
  }
  function attempt(fn) { return Promise.resolve().then(fn).then(null, rejected); }
  function monitor(m) { return m && { size: m.size, position: m.position, scaleFactor: m.scaleFactor, workArea: m.workArea }; }

  var ops = {
    rect: function (a) {
      var r = $(a.selector).getBoundingClientRect();
      return { x: r.x, y: r.y, w: r.width, h: r.height, innerW: window.innerWidth, innerH: window.innerHeight, dpr: window.devicePixelRatio };
    },
    // Only what the DOM knows, so it is safe while a native loop is running.
    dom: function () {
      var a = document.activeElement;
      var out = {
        innerW: window.innerWidth, innerH: window.innerHeight, outerW: window.outerWidth, outerH: window.outerHeight,
        dpr: window.devicePixelRatio, screenW: screen.width, screenH: screen.height,
        hasFocus: document.hasFocus(), visibility: document.visibilityState, fullscreen: fullscreenId(),
        active: a ? (a.id || a.nodeName) : null, title: document.title, path: location.pathname,
        origin: location.origin, secure: window.isSecureContext, language: navigator.language,
        dark: matchMedia("(prefers-color-scheme: dark)").matches,
        scrollbarW: window.innerWidth - document.documentElement.clientWidth,
        text: $("#text").value, userAgent: navigator.userAgent
      };
      if (ime) out.caret = caret($("#text"));
      return out;
    },
    api: function () {
      var out = {};
      return getters(self)
        .then(function (g) { out.window = g; return attempt(function () { return W.getAllWindows(); }); })
        .then(function (all) {
          out.windows = Array.isArray(all) ? all.map(function (w) { return w.label; }).sort() : all;
          return attempt(function () { return W.currentMonitor().then(monitor); });
        })
        .then(function (m) { out.currentMonitor = m; return attempt(function () { return W.availableMonitors(); }); })
        .then(function (m) { out.monitorCount = Array.isArray(m) ? m.length : m; return attempt(function () { return W.cursorPosition(); }); })
        // The driver waits for this many observations and does not compare them.
        .then(function (c) { out.cursor = c; out.observed = { doc: doc, seq: seq }; return out; });
    },
    focus: function (a) { $(a.selector).focus(); return true; },
    select: function (a) { $(a.selector).select(); return true; },
    clear: function (a) { $(a.selector).value = ""; return true; },
    watchIME: watchIME,
    nativeView: function (a) {
      var v = { name: a.name, mode: a.mode, leave: a.leave || 0, shrink: Boolean(a.shrink), slot: null };
      if (a.slot) {
        v.slot = document.createElement("div");
        v.slot.id = "slot-" + a.name;
        v.slot.className = "box";
        v.slot.style.cssText = slots[a.slot];
        document.body.appendChild(v.slot);
      }
      if (a.mode === "below") { // what lies under the page shows only through it
        document.documentElement.style.background = document.body.style.background = v.slot.style.background = "transparent";
      }
      return placeNative(v).then(function (r) { nativeViews.push(v); return r; });
    },
    fullscreenEnabled: function () { return { standard: document.fullscreenEnabled, webkit: document.webkitFullscreenEnabled }; },
    open: function (a) { return openWindow(a); },
    // Calls a window method, on this window or on args.window.
    win: function (a) {
      var target = a.window && a.window !== label
        ? W.Window.getByLabel(a.window)
        : Promise.resolve(self);
      return target.then(function (w) {
        if (!w) throw new Error("no window " + a.window);
        var args = (a.args || []).map(function (v) {
          if (v && v.logicalSize) return new T.dpi.LogicalSize(v.logicalSize[0], v.logicalSize[1]);
          if (v && v.logicalPosition) return new T.dpi.LogicalPosition(v.logicalPosition[0], v.logicalPosition[1]);
          return v;
        });
        return w[a.method].apply(w, args);
      });
    },
    getters: function (a) {
      return W.Window.getByLabel(a.window).then(function (w) { return w ? getters(w) : null; });
    },
    // Tauri's own veto: onCloseRequested with preventDefault.
    guardClose: function (a) {
      vetoClose = a.veto;
      if (ops.guarded) return true;
      ops.guarded = true;
      return self.onCloseRequested(function (e) {
        obs("tauri://close-requested", { veto: vetoClose });
        if (vetoClose) e.preventDefault();
      }).then(function () { return true; });
    },
    watchClose: function (a) {
      return T.event.listen("tauri://destroyed", function (e) { obs("tauri://destroyed", { for: a.window, payload: e.payload }); },
        { target: { kind: "WebviewWindow", label: a.window } }).then(function () { return true; });
    },
    dragHandle: function () {
      var handle = document.createElement("div");
      handle.id = "drag-handle";
      handle.className = "box";
      handle.style.cssText = "left:390px;top:470px;width:370px;height:60px;line-height:58px;background:#ddf";
      handle.textContent = "drag to move the window";
      handle.addEventListener("mousedown", function (e) {
        if (e.button !== 0) return;
        T.core.invoke("plugin:window|start_dragging", { label: label }).then(
          function () { obs("drag-handle.started", {}); },
          function (e) { obs("drag-handle.error", { message: message(e) }); });
      });
      document.body.appendChild(handle);
      var rect = handle.getBoundingClientRect();
      if (document.elementFromPoint(rect.left + rect.width / 2, rect.top + rect.height / 2) !== handle) {
        throw new Error("drag handle is not reachable");
      }
      obs("drag-handle.ready", { width: rect.width, height: rect.height });
      return true;
    },
    pageMenu: async function () {
      var item = await T.menu.MenuItem.new({
        id: "open", text: "Open", accelerator: "CmdOrCtrl+Shift+K",
        action: function (id) { obs("menu", { id: id }); }
      });
      var file = await T.menu.Submenu.new({ id: "file", text: "File", items: [item] });
      var bar = await T.menu.Menu.new({ id: "bar", items: [file] });
      await bar.setAsWindowMenu(self);
      // Modifier keydowns alone would not show whether the page got K.
      document.addEventListener("keydown", function (e) {
        if (e.isTrusted && e.ctrlKey && e.shiftKey && (e.key === "k" || e.key === "K")) {
          obs("menu-key", { key: e.key });
        }
      });
      return true;
    },
    tray: function (a) {
      return fetch("tray.png").then(function (r) { return r.arrayBuffer(); }).then(function (buf) {
        return T.menu.Menu.new({
          items: [
            { id: "first", text: "First item", action: function (id) { obs("menu", { id: id }); } },
            { id: "second", text: "Second item", action: function (id) { obs("menu", { id: id }); } }
          ]
        }).then(function (menu) {
          return T.tray.TrayIcon.new({
            id: "parity-tray", icon: new Uint8Array(buf), tooltip: "Parity tray", menu: menu,
            showMenuOnLeftClick: a.menuOnLeft,
            action: function (e) {
              obs("tray:" + e.type, { button: e.button, state: e.buttonState, hasRect: Boolean(e.rect), hasPosition: Boolean(e.position) });
            }
          });
        });
      }).then(function (t) { return { id: t.id }; });
    },
    storageWrite: function (a) {
      var token = String(a.token || "");
      var key = "parity_storage";
      var cookieName = "parity_cookie";
      localStorage.setItem(key, token);
      document.cookie = cookieName + "=" + encodeURIComponent(token) + "; max-age=3600; path=/";
      return idbWrite("parity_db", "kv", "parity_key", token).then(function () {
        return readStorageState(key, cookieName, "parity_db", "kv", "parity_key");
      });
    },
    storageRead: function () {
      return readStorageState("parity_storage", "parity_cookie", "parity_db", "kv", "parity_key");
    },
    invokeRaw: function (a) {
      return T.core.invoke(a.cmd, a.args || {}).then(
        function (v) { return { ok: true, value: plain(v) }; },
        function (e) { return { ok: false, error: message(e) }; }
      );
    },
    clipboardImage: function () {
      return T.clipboardManager.readImage().then(function (img) {
        return Promise.all([img.size(), img.rgba()]).then(function (v) {
          return img.close().then(function () {
            return { ok: true, value: { width: v[0].width, height: v[0].height, rgba: Array.from(v[1]).join(" ") } };
          });
        });
      }).catch(function (e) { return { ok: false, error: message(e) }; });
    },
    // plugin calls a function of a plugin, "fs.exists" with args. The answer says what it gave or the error.
    plugin: function (a) {
      return outcome(function () {
        return a.name.split(".").reduce(function (o, k) { return o[k]; }, T).apply(null, (a.args || []).map(revive));
      });
    },
    // fileHandle does to one open file all that a handle can do.
    fileHandle: function (a) {
      return outcome(async function () {
        var f = await T.fs.open(a.path, { read: true, write: true, create: true }), out = [];
        out.push(await f.write(new TextEncoder().encode("0123456789")));
        out.push(await f.seek(-4, 2), await f.seek(1, 1), await f.seek(2, 0));
        var part = new Uint8Array(3);
        out.push(await f.read(part), part, (await f.stat()).size);
        await f.truncate(4);
        out.push((await f.stat()).size, await f.read(part), await f.seek(0, 0), await f.read(part), part);
        await f.close();
        try { await f.read(part); } catch (e) { out.push(message(e).replace(/\d+/g, "N")); }
        return out;
      });
    },
    fileLines: function (a) {
      return outcome(async function () {
        var out = [];
        for await (var line of await T.fs.readTextFileLines(a.path)) out.push(line);
        return out;
      });
    },
    // watch waits until the change of a file is reported, not how: macOS itself puts changes together as it likes.
    watch: function (a) {
      return outcome(async function () {
        var seen, change = new Promise(function (ok) { seen = ok; });
        var stop = await T.fs[a.name](a.dir, function (e) {
          if (e.paths.some(function (p) { return p.endsWith(a.file); })) seen(Object.keys(e).sort());
        }, { recursive: true, delayMs: 200 });
        await T.fs.writeTextFile(a.dir + "/" + a.file, "new");
        var late = new Promise(function (ok) { setTimeout(function () { ok("nothing"); }, 8000); });
        var keys = await Promise.race([change, late]);
        stop();
        return keys;
      });
    },
    openStore: function (a) {
      return outcome(async function () {
        store = await T.store.load(a.path, a.options);
        await store.onChange(function (key, value) { obs("plugin:store", { key: key, value: value }); });
        return store.length();
      });
    },
    store: function (a) { return outcome(function () { return store[a.name].apply(store, a.args || []); }); },
    // sql calls a function of the database a.db: load, execute, select or close.
    sql: function (a) {
      return outcome(function () { return a.name === "load" ? T.sql.load(a.db) : T.sql.get(a.db)[a.name].apply(T.sql.get(a.db), a.args || []); });
    },
    nativePlugins: function (a) { return outcome(function () { return T.core.invoke("native_plugins", { step: a.step }); }); },
    // transfer is upload or download. How a download is cut into parts depends on the network.
    transfer: function (a) {
      return outcome(async function () {
        var parts = [], last = {}, done = 0;
        var answer = await T.upload[a.name](a.url, a.path, function (e) { parts.push(e.progress); done += e.progress; last = e; },
          new Map(Object.entries(a.headers || {})), a.last === null ? undefined : a.last);
        for (var i = 0; i < 100 && (done < a.size || last.total > done); i++) await new Promise(function (ok) { setTimeout(ok, 50); });
        return { answer: answer, parts: a.name === "upload" ? parts : done, keys: Object.keys(last).sort(), total: last.total, progressTotal: last.progressTotal };
      });
    },
    // policy says what the policy of the page lets through: a script in its HTML, one that is added later, its <style>,
    // and the attribute style, which style-src with a nonce does not allow in spite of 'unsafe-inline'.
    policy: function () {
      var script = document.createElement("script"), p = document.createElement("p");
      script.textContent = 'window.addedScript = "ran";';
      p.innerHTML = '<b style="color: rgb(1, 2, 3)">x</b>';
      document.body.append(script, p);
      var out = { inline: window.inlineScript || "did not run", added: window.addedScript || "did not run",
        style: getComputedStyle(document.getElementById("drag-region")).position, attribute: getComputedStyle(p.firstChild).color };
      script.remove();
      p.remove();
      return out;
    },
    // fetched is the fetch of plugin-http. It can end the request, or the answer after its first part.
    // An error in the options has a place in the JSON of the plugin, which gouri leaves out.
    fetched: function (a) {
      return outcome(async function () {
        var o = Object.assign({}, a.options || {}), end = new AbortController();
        if (a.bytes) o.body = new Uint8Array(a.bytes);
        if (a.abort) { o.signal = end.signal; setTimeout(function () { end.abort(); }, 500); }
        var r = await T.http.fetch(a.url, o).catch(function (e) { throw message(e).replace(/ at line 1 column \d+$/, ""); }), body = "";
        if (a.first) {
          var reader = r.body.getReader();
          body = new TextDecoder().decode((await reader.read()).value);
          await reader.cancel();
        } else {
          body = r.body === null ? null : await r.text();
        }
        return { status: r.status, text: r.statusText, url: r.url, body: body,
          headers: Array.from(r.headers.entries()).filter(function (h) { return h[0] !== "date"; }) };
      });
    },
    socketOpen: function (a) {
      return outcome(async function () {
        socket = null;
        socket = await T.websocket.connect(a.url, a.options || undefined);
        messages = [];
        socket.addListener(function (m) { messages.push(m); });
        return typeof socket.id;
      });
    },
    // socketSend waits for as many messages as the other side sends back.
    socketSend: function (a) {
      return outcome(async function () {
        try { await socket.send(a.message); } catch (e) { throw message(e).replace(/\d+/g, "N"); }
        for (var i = 0; i < 100 && messages.length < a.answers; i++) await new Promise(function (ok) { setTimeout(ok, 50); });
        return messages.splice(0).map(plain);
      });
    },
    log: function () {
      return outcome(async function () {
        await T.log.attachLogger(function (r) { obs("plugin:log", { level: r.level, message: r.message.replace(/^\[[\d-]+\]\[[\d:]+\]/, "[time]") }); });
        await T.log.error("an error");
        await T.log.warn("a warning", { file: "app.js", line: 7, keyValues: { a: "b" } });
        await T.log.info("two\nlines");
        await T.log.debug("한국어");
        await T.log.trace("");
      });
    },
    shortcuts: function (a) {
      return outcome(function () {
        return T.globalShortcut.register(a.keys, function (e) { obs("plugin:shortcut", e); });
      });
    },
    dialogAsync: function (a) {
      T.core.invoke(a.cmd, a.args || {}).then(
        function (v) { obs("dialog:result", { tag: a.tag, ok: true, value: plain(v) }); },
        function (e) { obs("dialog:result", { tag: a.tag, ok: false, error: message(e) }); }
      );
      return true;
    },
    assetFetch: function (a) {
      var url = "";
      try {
        url = T.core.convertFileSrc(a.path);
      } catch (e) {
        return { convertError: message(e) };
      }
      var opts = {};
      if (a.range) {
        opts.headers = { Range: a.range };
      }
      var colon = url.indexOf("://");
      var scheme = colon > 0 ? url.slice(0, colon) : "";
      return fetch(url, opts).then(function (resp) {
        return resp.arrayBuffer().then(function (buf) {
          var bytes = new Uint8Array(buf);
          var head = [];
          for (var i = 0; i < Math.min(bytes.length, 16); i += 1) {
            var h = bytes[i].toString(16);
            head.push(h.length < 2 ? "0" + h : h);
          }
          return {
            scheme: scheme,
            hasConvertedURL: url.length > 0,
            status: resp.status,
            ok: resp.ok,
            contentType: resp.headers.get("content-type"),
            contentRange: resp.headers.get("content-range"),
            acceptRanges: resp.headers.get("accept-ranges"),
            contentLength: resp.headers.get("content-length"),
            bodyLen: bytes.length,
            headHex: head.join("")
          };
        });
      }, function (e) {
        return { scheme: scheme, hasConvertedURL: url.length > 0, error: message(e) };
      });
    },
    shellSpawnKill: function (a) {
      var events = [];
      var ch;
      try {
        ch = new T.core.Channel();
        ch.onmessage = function (ev) {
          events.push(plain(ev));
        };
      } catch (e) {
        return { spawnOk: false, spawnError: "Channel: " + message(e) };
      }
      return T.core.invoke("plugin:shell|spawn", {
        program: a.program,
        args: a.args || [],
        onEvent: ch,
        options: a.options || {}
      }).then(function (pid) {
        return new Promise(function (resolve) {
          setTimeout(function () {
            T.core.invoke("plugin:shell|kill", { pid: pid }).then(
              function () { resolve({ spawnOk: true, gotPid: typeof pid === "number", events: events, killOk: true }); },
              function (ke) { resolve({ spawnOk: true, gotPid: typeof pid === "number", events: events, killOk: false, killError: message(ke) }); }
            );
          }, 900);
        });
      }, function (se) {
        return { spawnOk: false, spawnError: message(se), events: events };
      });
    },
    updaterCheck: function (a) {
      return T.core.invoke("plugin:updater|check", a.args || {}).then(function (v) {
        if (v === null || v === undefined) {
          return { ok: true, result: null };
        }
        var keys = Object.keys(v).sort();
        var out = {
          ok: true,
          keys: keys,
          hasRid: v.rid !== undefined && v.rid !== null,
          currentVersion: v.currentVersion,
          version: v.version,
          date: v.date === undefined ? null : v.date,
          body: v.body === undefined ? null : v.body,
          available: v.available === undefined ? null : v.available
        };
        if (a.downloadOnSuccess && v.rid !== undefined && v.rid !== null) {
          var ch;
          try {
            ch = new T.core.Channel();
            ch.onmessage = function () {};
          } catch (e) {
            out.downloadOk = false;
            out.downloadError = "Channel: " + message(e);
            return out;
          }
          return T.core.invoke("plugin:updater|download", { rid: v.rid, onEvent: ch }).then(
            function () { out.downloadOk = true; return out; },
            function (de) { out.downloadOk = false; out.downloadError = message(de); return out; }
          );
        }
        return out;
      }, function (e) {
        return { ok: false, error: message(e) };
      });
    },
    trayFromFile: function (a) {
      return T.tray.TrayIcon.new({
        id: "parity-tray-file",
        icon: a.path,
        tooltip: a.tooltip || "Parity tray file"
      }).then(
        function (t) { return { ok: true, id: t.id }; },
        function (e) { return { ok: false, error: message(e) }; }
      );
    }
  };

  function readCookie(name) {
    var parts = String(document.cookie || "").split(";");
    for (var i = 0; i < parts.length; i += 1) {
      var item = parts[i].trim();
      var eq = item.indexOf("=");
      if (eq > 0 && item.slice(0, eq) === name) {
        return decodeURIComponent(item.slice(eq + 1));
      }
    }
    return null;
  }

  function idbWrite(dbName, storeName, key, value) {
    return new Promise(function (resolve, reject) {
      if (!window.indexedDB) { resolve(false); return; }
      var req = indexedDB.open(dbName, 1);
      req.onupgradeneeded = function () {
        var db = req.result;
        if (!db.objectStoreNames.contains(storeName)) {
          db.createObjectStore(storeName);
        }
      };
      req.onerror = function () { reject(req.error || new Error("indexedDB open failed")); };
      req.onsuccess = function () {
        var db = req.result;
        var tx = db.transaction(storeName, "readwrite");
        tx.objectStore(storeName).put(value, key);
        tx.oncomplete = function () { db.close(); resolve(true); };
        tx.onerror = function () { var err = tx.error; db.close(); reject(err || new Error("indexedDB write failed")); };
      };
    });
  }

  function idbRead(dbName, storeName, key) {
    return new Promise(function (resolve) {
      if (!window.indexedDB) { resolve(null); return; }
      var existed = true;
      var req = indexedDB.open(dbName, 1);
      req.onupgradeneeded = function (ev) {
        existed = false;
        if (ev.target && ev.target.transaction) {
          ev.target.transaction.abort();
        }
      };
      req.onerror = function () { resolve(null); };
      req.onsuccess = function () {
        var db = req.result;
        if (!existed || !db.objectStoreNames.contains(storeName)) {
          db.close();
          resolve(null);
          return;
        }
        var tx = db.transaction(storeName, "readonly");
        var getReq = tx.objectStore(storeName).get(key);
        getReq.onsuccess = function () {
          var val = getReq.result === undefined ? null : getReq.result;
          db.close();
          resolve(val);
        };
        getReq.onerror = function () { db.close(); resolve(null); };
      };
    });
  }

  function readStorageState(lsKey, cookieName, dbName, storeName, idbKey) {
    var ls = null;
    try { ls = localStorage.getItem(lsKey); } catch (e) { ls = rejected(e); }
    var ck = null;
    try { ck = readCookie(cookieName); } catch (e) { ck = rejected(e); }
    return idbRead(dbName, storeName, idbKey).then(function (idb) {
      return {
        origin: location.origin,
        localStorage: ls,
        cookie: ck,
        indexedDB: idb
      };
    });
  }

  subscribe().then(function () {
    return T.event.listen("parity:cmd", function (e) {
      var c = e.payload;
      Promise.resolve().then(function () {
        if (!ops[c.op]) throw new Error("unknown op " + c.op);
        return ops[c.op](c.args || {});
      }).then(
        function (v) { return { ok: true, data: plain(v) }; },
        function (err) { return { ok: false, data: message(err) }; }
      ).then(function (r) { return T.core.invoke("trace_reply", { id: c.id, ok: r.ok, data: r.data }); });
    }, { target: { kind: "WebviewWindow", label: label } });
  }).then(function () {
    obs("ready", { label: label });
  }, function (err) {
    obs("subscribe-failed", { error: message(err) });
  });
})();
