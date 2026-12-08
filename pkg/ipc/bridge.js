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

  // gouriIpcReplacer matches ipc.IPCReplacerJS (Tauri's
  // process-ipc-message-fn replacer).
  function gouriIpcReplacer(_key, val) {
    if (typeof Map !== "undefined" && val instanceof Map) {
      return Object.fromEntries(val.entries());
    }
    if (val instanceof Uint8Array) {
      return Array.from(val);
    }
    if (val instanceof ArrayBuffer) {
      return Array.from(new Uint8Array(val));
    }
    if (typeof val === "object" && val !== null && "__TAURI_TO_IPC_KEY__" in val) {
      return val["__TAURI_TO_IPC_KEY__"]();
    }
    return val;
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

      var id = "req_" + (++seq);
      return new Promise(function (resolve, reject) {
        pending.set(id, { resolve: resolve, reject: reject });
        try {
          var message = {
            id: id,
            cmd: cmd,
            windowLabel: internals.currentWindowLabel(),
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
          webkit.messageHandlers.gouri.postMessage(JSON.stringify(message, gouriIpcReplacer));
        } catch (err) {
          pending.delete(id);
          reject(err instanceof Error ? err : new Error(String(err)));
        }
      });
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
        if (
          resp.data &&
          typeof resp.data === "object" &&
          !Array.isArray(resp.data) &&
          typeof resp.data.__gouri_binary_b64__ === "string"
        ) {
          entry.resolve(decodeBase64ToArrayBuffer(resp.data.__gouri_binary_b64__));
        } else {
          entry.resolve(resp.data === undefined ? null : resp.data);
        }
      } else {
        entry.reject(new Error(resp.error || "ERR_UNKNOWN: IPC call failed"));
      }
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
    var sdkMembers = ["binaryBase", "decodeBinary", "listen", "emit", "emitTo", "fetchBinary", "invokeBinary"];
    for (var m = 0; m < sdkMembers.length; m++) {
      if (!(sdkMembers[m] in transport)) {
        transport[sdkMembers[m]] = internals[sdkMembers[m]];
      }
    }
  } else {
    transport = internals;
    global.__GOURI_INTERNALS__ = internals;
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
