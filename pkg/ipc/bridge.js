(function (global) {
  "use strict";

  var seq = 0;
  var pending = new Map();

  function buildBinaryURL(base, name, params) {
    var cleanBase = String(base || "gouri://localhost/binary").replace(/\/+$/, "");
    var cleanName = String(name || "").replace(/^\/+/, "");
    var url = cleanBase + "/" + cleanName;

    if (params && typeof params === "object") {
      var search = new URLSearchParams();
      var keys = Object.keys(params);
      for (var i = 0; i < keys.length; i++) {
        var key = keys[i];
        var val = params[key];
        if (val !== undefined && val !== null) {
          search.append(key, String(val));
        }
      }
      var qs = search.toString();
      if (qs) {
        url += "?" + qs;
      }
    }
    return url;
  }

  function encodeBytesBase64(bytes) {
    var chunkSize = 0x8000;
    var parts = [];
    for (var i = 0; i < bytes.length; i += chunkSize) {
      var sub = bytes.subarray(i, Math.min(i + chunkSize, bytes.length));
      parts.push(String.fromCharCode.apply(null, sub));
    }
    return btoa(parts.join(""));
  }

  function decodeBase64ToArrayBuffer(b64) {
    if (!b64) {
      return new ArrayBuffer(0);
    }
    var bin = atob(b64);
    var len = bin.length;
    var out = new Uint8Array(len);
    for (var i = 0; i < len; i++) {
      out[i] = bin.charCodeAt(i);
    }
    return out.buffer;
  }

  function normalizeHeaders(raw) {
    if (!raw) {
      return null;
    }
    var out = {};
    var hasAny = false;
    if (typeof Headers !== "undefined" && raw instanceof Headers) {
      raw.forEach(function (val, key) {
        out[String(key)] = String(val);
        hasAny = true;
      });
    } else if (Array.isArray(raw)) {
      for (var i = 0; i < raw.length; i++) {
        var entry = raw[i];
        if (Array.isArray(entry) && entry.length >= 2) {
          out[String(entry[0])] = String(entry[1]);
          hasAny = true;
        }
      }
    } else if (typeof raw === "object") {
      var keys = Object.keys(raw);
      for (var j = 0; j < keys.length; j++) {
        var k = keys[j];
        if (raw[k] !== undefined && raw[k] !== null) {
          out[String(k)] = String(raw[k]);
          hasAny = true;
        }
      }
    }
    return hasAny ? out : null;
  }

  // The invoke key is only in this closure. WebView2 also runs init scripts in
  // frames; a frame of another site gets no key.
  var invokeKey = (function () {
    try {
      if (global.top && global.top !== global) {
        void global.top.location.href;
      }
      return "__GOURI_INVOKE_KEY_VALUE__";
    } catch (_) {
      return "";
    }
  })();
  var DIRECT_IPC_MAX_BODY = 4 * 1024 * 1024;
  var directRefused = false;

  function isMainThreadOnlyCmd(cmd) {
    return (
      cmd === "plugin:window|start_dragging" ||
      cmd === "__gouri_internal_start_dragging" ||
      cmd === "plugin:window|toggle_maximize" ||
      cmd === "plugin:window|internal_toggle_maximize" ||
      cmd === "__gouri_internal_toggle_maximize"
    );
  }

  function resolveDirectIPCBase() {
    var cur = global.__GOURI_INTERNALS__;
    if (cur && cur.directIPC === false) {
      return null;
    }
    if (cur && typeof cur.ipcBase === "string") {
      return cur.ipcBase.length > 0 ? cur.ipcBase.replace(/\/+$/, "") : null;
    }
    var loc = global.location;
    if (!loc) {
      return null;
    }
    if ((loc.protocol === "gouri:" || loc.protocol === "tauri:") && loc.host) {
      return loc.protocol + "//" + loc.host + "/__ipc__";
    }
    if (
      (loc.protocol === "http:" || loc.protocol === "https:") &&
      typeof loc.hostname === "string"
    ) {
      var host = loc.hostname.toLowerCase();
      if (host === "gouri.localhost" || host === "tauri.localhost") {
        return loc.origin + "/__ipc__";
      }
      if (
        host === "localhost" ||
        host === "127.0.0.1" ||
        host === "[::1]" ||
        host === "::1"
      ) {
        return "gouri://__ipc__";
      }
    }
    return null;
  }

  function buildDirectIPCRequest(cmd, args, options, id, windowLabel) {
    if (typeof cmd !== "string" || cmd.length === 0) {
      return null;
    }
    if (isMainThreadOnlyCmd(cmd)) {
      return null;
    }
    if (args instanceof ArrayBuffer || ArrayBuffer.isView(args)) {
      return null;
    }
    if (options && typeof options === "object" && (options.headers || options.signal)) {
      return null;
    }
    var base = resolveDirectIPCBase();
    if (!base) {
      return null;
    }
    var init = { method: "POST", headers: { "X-Gouri-Invoke-Key": invokeKey } };
    var url = base + "/" + encodeURIComponent(cmd);
    var sep = "?";
    if (id) {
      url += sep + "id=" + encodeURIComponent(id);
      sep = "&";
    }
    if (windowLabel) {
      url += sep + "w=" + encodeURIComponent(windowLabel);
      sep = "&";
    }
    if (args !== undefined) {
      var jsonArgs;
      try {
        jsonArgs = JSON.stringify(args);
      } catch (_) {
        return null;
      }
      if (jsonArgs !== undefined) {
        if (jsonArgs.length > DIRECT_IPC_MAX_BODY) {
          return null;
        }
        init.headers["Content-Type"] = "application/json";
        init.body = jsonArgs;
      }
    }
    return { url: url, init: init };
  }

  function parseIPCResponse(res) {
    var getHdr = res && res.headers && typeof res.headers.get === "function"
      ? function (name) { return res.headers.get(name); }
      : function () { return null; };
    if (getHdr("X-Gouri-IPC-Status") === "err") {
      return res.text().then(function (msg) {
        throw new Error(msg || "ERR_UNKNOWN: IPC call failed");
      });
    }
    if (!res || !res.ok) {
      throw new Error("ERR_IPC_FETCH: HTTP " + (res ? res.status : 0));
    }
    if (getHdr("X-Gouri-IPC-Envelope") === "1") {
      return res.json().then(function (env) {
        if (!env || !env.ok) {
          throw new Error((env && env.error) || "ERR_UNKNOWN: IPC call failed");
        }
        return decodeResult(env.data);
      });
    }
    if (getHdr("X-Gouri-IPC-Binary") === "1") {
      return res.arrayBuffer();
    }
    var ct = String(getHdr("Content-Type") || "").toLowerCase();
    if (ct.indexOf("application/json") !== -1) {
      return res.json().then(function (val) {
        return decodeResult(val);
      });
    }
    return res.arrayBuffer();
  }

  function invokeDirectFetch(cmd, args, options, id, windowLabel, fallbackFn) {
    var request = directRefused ? null : buildDirectIPCRequest(cmd, args, options, id, windowLabel);
    if (!request) {
      return fallbackFn();
    }
    var fetchFn = typeof global.fetch === "function"
      ? global.fetch.bind(global)
      : (typeof fetch === "function" ? fetch : null);
    if (!fetchFn) {
      return fallbackFn();
    }
    var fetchPromise;
    try {
      fetchPromise = fetchFn(request.url, request.init);
    } catch (_) {
      return fallbackFn();
    }
    return fetchPromise.then(function (res) {
      var getHdr = res && res.headers && typeof res.headers.get === "function"
        ? function (name) { return res.headers.get(name); }
        : function () { return null; };
      if (res && (res.status === 403 || res.status === 405)) {
        // The request itself was refused and nothing ran: this webview does
        // not send all of it. Messages do not depend on that.
        directRefused = true;
        return { __gouriFallback__: true };
      }
      if (!getHdr("X-Gouri-IPC-Status")) {
        return { __gouriFallback__: true };
      }
      return parseIPCResponse(res).then(function (val) {
        var resolved = val === undefined ? null : val;
        var cur = global.__GOURI_INTERNALS__;
        if (cur && typeof cur.onResolve === "function") {
          cur.onResolve({ id: id, ok: true, data: resolved });
        }
        return { __gouriFallback__: false, value: resolved };
      }, function (err) {
        var e = err instanceof Error ? err : new Error(String(err));
        var cur = global.__GOURI_INTERNALS__;
        if (cur && typeof cur.onResolve === "function") {
          cur.onResolve({ id: id, ok: false, error: e.message });
        }
        throw e;
      });
    }, function () {
      return { __gouriFallback__: true };
    }).then(function (outcome) {
      if (outcome && outcome.__gouriFallback__) {
        return fallbackFn();
      }
      return outcome.value;
    });
  }

  function buildIPCResURL(token) {
    var cur = global.__GOURI_INTERNALS__;
    if (cur && typeof cur.ipcResBase === "string" && cur.ipcResBase.length > 0) {
      return cur.ipcResBase.replace(/\/+$/, "") + "/" + encodeURIComponent(token);
    }
    var loc = global.location;
    if (loc) {
      if ((loc.protocol === "gouri:" || loc.protocol === "tauri:") && loc.host) {
        return loc.protocol + "//" + loc.host + "/__ipc_res__/" + encodeURIComponent(token);
      }
      if (
        (loc.protocol === "http:" || loc.protocol === "https:") &&
        typeof loc.hostname === "string" &&
        (loc.hostname.toLowerCase() === "gouri.localhost" || loc.hostname.toLowerCase() === "tauri.localhost")
      ) {
        return loc.origin + "/__ipc_res__/" + encodeURIComponent(token);
      }
    }
    return "gouri://__ipc_res__/" + encodeURIComponent(token);
  }

  function settleIPCResponse(entry, id, parsed) {
    return parsed.then(function (val) {
      var resolved = val === undefined ? null : val;
      entry.resolve(resolved);
      var cur = global.__GOURI_INTERNALS__;
      if (cur && typeof cur.onResolve === "function") {
        cur.onResolve({ id: id, ok: true, data: resolved });
      }
    }, function (err) {
      var e = err instanceof Error ? err : new Error(String(err));
      entry.reject(e);
      var cur = global.__GOURI_INTERNALS__;
      if (cur && typeof cur.onResolve === "function") {
        cur.onResolve({ id: id, ok: false, error: e.message });
      }
    });
  }

  function decodeResult(data) {
    if (
      data &&
      typeof data === "object" &&
      !Array.isArray(data) &&
      typeof data.__gouri_binary_b64__ === "string"
    ) {
      return decodeBase64ToArrayBuffer(data.__gouri_binary_b64__);
    }
    return data === undefined ? null : data;
  }

  var internals = {
    binaryBase: "gouri://localhost/binary",
    decodeBinary: decodeBase64ToArrayBuffer,

    currentWindowLabel: function currentWindowLabel() {
      return typeof global.__GOURI_WINDOW_LABEL__ === "string" && global.__GOURI_WINDOW_LABEL__
        ? global.__GOURI_WINDOW_LABEL__
        : "main";
    },

    get windowLabel() {
      return internals.currentWindowLabel();
    },

    invoke: function invoke(cmd, args, options) {
      if (typeof cmd !== "string" || cmd.length === 0) {
        return Promise.reject(
          new Error("ERR_INVALID_ARGS: command must be a non-empty string")
        );
      }

      var id = "req_" + (++seq);
      var windowLabel = internals.currentWindowLabel();
      var postFallback = function () {
        var webkit = global.webkit;
        var postMessage =
          webkit &&
          webkit.messageHandlers &&
          webkit.messageHandlers.gouri &&
          webkit.messageHandlers.gouri.postMessage;

        if (typeof postMessage !== "function") {
          return Promise.reject(
            new Error("ERR_IPC_UNAVAILABLE: window.webkit.messageHandlers.gouri is not available")
          );
        }

        return new Promise(function (resolve, reject) {
          pending.set(id, { resolve: resolve, reject: reject });
          try {
            var message = {
              id: id,
              cmd: cmd,
              windowLabel: windowLabel,
              __GOURI_INVOKE_KEY__: invokeKey,
            };
            if (args instanceof ArrayBuffer) {
              message.args = { __gouri_raw_b64__: encodeBytesBase64(new Uint8Array(args)) };
            } else if (ArrayBuffer.isView(args)) {
              message.args = {
                __gouri_raw_b64__: encodeBytesBase64(
                  new Uint8Array(args.buffer, args.byteOffset, args.byteLength)
                ),
              };
            } else if (args !== undefined) {
              message.args = args;
            }
            if (options && typeof options === "object" && options.headers) {
              var hdrs = normalizeHeaders(options.headers);
              if (hdrs) {
                message.headers = hdrs;
              }
            }
            webkit.messageHandlers.gouri.postMessage(JSON.stringify(message));
          } catch (err) {
            pending.delete(id);
            reject(err instanceof Error ? err : new Error(String(err)));
          }
        });
      };

      return invokeDirectFetch(cmd, args, options, id, windowLabel, postFallback);
    },

    resolve: function resolve(resp) {
      if (!resp || typeof resp.id !== "string") {
        return;
      }
      var entry = pending.get(resp.id);
      if (!entry) {
        return;
      }
      pending.delete(resp.id);
      if (resp.ok) {
        entry.resolve(decodeResult(resp.data));
      } else {
        entry.reject(new Error(resp.error || "ERR_UNKNOWN: IPC call failed"));
      }
    },

    fetchResponse: function fetchResponse(id, token) {
      if (typeof id !== "string" || !id) {
        return;
      }
      var entry = pending.get(id);
      if (!entry) {
        return;
      }
      // If the page cannot fetch the response, ask for it in a message; the
      // token is still good.
      var askInMessage = function () {
        try {
          global.webkit.messageHandlers.gouri.postMessage(JSON.stringify({
            id: id,
            __GOURI_RESPONSE__: token,
            __GOURI_INVOKE_KEY__: invokeKey,
          }));
        } catch (err) {
          pending.delete(id);
          entry.reject(err instanceof Error ? err : new Error(String(err)));
        }
      };
      var fetchFn = typeof global.fetch === "function"
        ? global.fetch.bind(global)
        : (typeof fetch === "function" ? fetch : null);
      if (!fetchFn) {
        askInMessage();
        return;
      }
      var url = buildIPCResURL(token);
      fetchFn(url, { method: "POST", headers: { "X-Gouri-Invoke-Key": invokeKey } }).then(function (res) {
        if (!res || res.status === 403 || res.status === 405 || !res.headers || !res.headers.get("X-Gouri-IPC-Status")) {
          askInMessage();
          return;
        }
        pending.delete(id);
        return settleIPCResponse(entry, id, Promise.resolve(res).then(parseIPCResponse));
      }, askInMessage);
    },

    listen: function listen(event, handler) {
      if (typeof event !== "string" || event.length === 0) {
        return Promise.reject(
          new Error("ERR_INVALID_ARGS: event name must be a non-empty string")
        );
      }
      if (typeof handler !== "function") {
        return Promise.reject(
          new Error("ERR_INVALID_ARGS: event handler must be a function")
        );
      }

      var channel = "gouri://" + event;
      var active = true;
      var domListener = function (domEvent) {
        handler({
          event: event,
          payload: domEvent ? domEvent.detail : undefined,
        });
      };

      global.addEventListener(channel, domListener);
      return Promise.resolve(function unlisten() {
        if (!active) {
          return;
        }
        active = false;
        global.removeEventListener(channel, domListener);
      });
    },

    emit: function emit(event, payload) {
      if (typeof event !== "string" || event.length === 0) {
        return Promise.reject(
          new Error("ERR_INVALID_ARGS: event name must be a non-empty string")
        );
      }

      return global.__GOURI_INTERNALS__.invoke("plugin:event|emit", {
        event: event,
        payload: payload === undefined ? null : payload,
      });
    },

    emitTo: function emitTo(target, event, payload) {
      if (typeof event !== "string" || event.length === 0) {
        return Promise.reject(
          new Error("ERR_INVALID_ARGS: event name must be a non-empty string")
        );
      }

      var targetLabel = "";
      if (typeof target === "string") {
        targetLabel = target.trim();
      } else if (target && typeof target === "object" && typeof target.label === "string") {
        targetLabel = target.label.trim();
      }

      return global.__GOURI_INTERNALS__.invoke("plugin:event|emit_to", {
        target: targetLabel,
        label: targetLabel,
        event: event,
        payload: payload === undefined ? null : payload,
      });
    },

    fetchBinary: function fetchBinary(name, params) {
      if (typeof name !== "string" || name.length === 0) {
        return Promise.reject(
          new Error("ERR_INVALID_ARGS: binary resource name must be a non-empty string")
        );
      }
      if (typeof global.fetch !== "function") {
        return Promise.reject(
          new Error("ERR_IPC_UNAVAILABLE: global fetch API is not available")
        );
      }

      var url = buildBinaryURL(internals.binaryBase, name, params);
      return global.fetch(url).then(function (res) {
        if (!res.ok) {
          throw new Error("ERR_BINARY_FETCH: HTTP " + res.status + " for " + name);
        }
        return res.arrayBuffer();
      });
    },

    invokeBinary: function invokeBinary(name, params) {
      return internals.fetchBinary(name, params);
    },
  };

  // A runtime that injected its own transport keeps it: native code resolves
  // responses on that object (its pending map), and the shared
  // __TAURI_INTERNALS__ script was installed on top of it. Replacing it would
  // strand every in-flight promise, so only the SDK members it lacks are
  // added. Without a runtime transport (a plain WKWebView host), bridge.js
  // provides the transport itself.
  var transport = global.__GOURI_INTERNALS__;
  if (transport && typeof transport.invoke === "function") {
    var sdkMembers = ["currentWindowLabel", "windowLabel", "binaryBase", "decodeBinary", "fetchResponse", "listen", "emit", "emitTo", "fetchBinary", "invokeBinary"];
    for (var m = 0; m < sdkMembers.length; m++) {
      if (!(sdkMembers[m] in transport)) {
        Object.defineProperty(transport, sdkMembers[m], Object.getOwnPropertyDescriptor(internals, sdkMembers[m]));
      }
    }
  } else {
    transport = internals;
    global.__GOURI_INTERNALS__ = internals;
  }
  if (typeof global.__gouri_ipc_fetch !== "function") {
    global.__gouri_ipc_fetch = function __gouri_ipc_fetch(id, token) {
      var t = global.__GOURI_INTERNALS__;
      if (t && typeof t.fetchResponse === "function") {
        return t.fetchResponse(id, token);
      }
    };
  }
  // The facade resolves the transport on every call (like tauri_internals.js)
  // so it can never hold a stale object.
  function currentTransport() {
    var t = global.__GOURI_INTERNALS__;
    if (!t || typeof t.invoke !== "function") {
      throw new Error("ERR_IPC_UNAVAILABLE: window.__GOURI_INTERNALS__ is not initialized");
    }
    return t;
  }
  function viaTransport(name) {
    return function () {
      var t;
      try {
        t = currentTransport();
      } catch (err) {
        return Promise.reject(err);
      }
      if (typeof t[name] !== "function") {
        return Promise.reject(new Error("ERR_IPC_UNAVAILABLE: __GOURI_INTERNALS__." + name + " is not available"));
      }
      return t[name].apply(t, arguments);
    };
  }
  if (!global.__GOURI__) {
    var invokeViaTransport = viaTransport("invoke");
    global.__GOURI__ = {
      invoke: function invoke(cmd, args, options) {
        if (typeof cmd !== "string" || cmd.length === 0) {
          return Promise.reject(new Error("ERR_INVALID_ARGS: command must be a non-empty string"));
        }
        return invokeViaTransport(cmd, args, options);
      },
      listen: viaTransport("listen"),
      emit: viaTransport("emit"),
      emitTo: viaTransport("emitTo"),
      currentWindowLabel: function currentWindowLabel() {
        return currentTransport().currentWindowLabel();
      },
      fetchBinary: viaTransport("fetchBinary"),
      invokeBinary: viaTransport("invokeBinary"),
    };
  }

})(typeof window !== "undefined" ? window : globalThis);
