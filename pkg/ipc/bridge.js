(function (global) {
  "use strict";

  var seq = 0;
  var cbSeq = 0;
  var pending = new Map();

  function transformCallback(callback, once) {
    do {
      cbSeq += 1;
    } while (Object.prototype.hasOwnProperty.call(global, "__gouri_cb_" + cbSeq));
    var id = cbSeq;
    var prop = "__gouri_cb_" + id;
    Object.defineProperty(global, prop, {
      value: function (response) {
        if (once) {
          delete global[prop];
        }
        if (typeof callback === "function") {
          return callback(response);
        }
        return undefined;
      },
      writable: true,
      configurable: true,
      enumerable: false,
    });
    return id;
  }

  function convertFileSrc(filePath, protocol) {
    var proto = protocol || "gouri";
    var normalized = String(filePath == null ? "" : filePath)
      .replace(/\\/g, "/")
      .replace(/^\/+/, "");
    var parts = normalized.split("/");
    var encoded = [];
    for (var i = 0; i < parts.length; i++) {
      if (parts[i].length > 0) {
        encoded.push(encodeURIComponent(parts[i]));
      }
    }
    return proto + "://localhost/" + encoded.join("/");
  }

  function ensureTauriInternals(internalsObj) {
    if (global.__TAURI_INTERNALS__) {
      return;
    }
    var resolveLabel =
      internalsObj && typeof internalsObj.currentWindowLabel === "function"
        ? function () {
            return internalsObj.currentWindowLabel();
          }
        : function () {
            return typeof global.__GOURI_WINDOW_LABEL__ === "string" && global.__GOURI_WINDOW_LABEL__
              ? global.__GOURI_WINDOW_LABEL__
              : "main";
          };

    global.__TAURI_INTERNALS__ = {
      invoke: function invoke(cmd, args, options) {
        return internalsObj.invoke(cmd, args, options);
      },
      transformCallback: transformCallback,
      convertFileSrc: convertFileSrc,
      metadata: {
        get currentWindow() {
          return { label: resolveLabel() };
        },
        get currentWebview() {
          return { label: resolveLabel() };
        },
      },
    };
  }

  if (global.__GOURI_INTERNALS__ && global.__GOURI__) {
    ensureTauriInternals(global.__GOURI_INTERNALS__);
    return;
  }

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
          webkit.messageHandlers.gouri.postMessage(JSON.stringify(message));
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

      var channel = "gouri://" + event;
      var CustomEventCtor = global.CustomEvent || CustomEvent;
      global.dispatchEvent(new CustomEventCtor(channel, { detail: payload }));
      return Promise.resolve();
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

      if (targetLabel && targetLabel === internals.currentWindowLabel()) {
        return internals.emit(event, payload);
      }

      return internals.invoke("plugin:window|emit_to", {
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

  global.__GOURI_INTERNALS__ = internals;
  global.__GOURI__ = {
    invoke: internals.invoke,
    listen: internals.listen,
    emit: internals.emit,
    emitTo: internals.emitTo,
    currentWindowLabel: internals.currentWindowLabel,
    fetchBinary: internals.fetchBinary,
    invokeBinary: internals.invokeBinary,
  };
  ensureTauriInternals(internals);

  var NON_DRAG_SELECTOR =
    'a, button, input, textarea, select, option, label, [role="button"], [role="link"], [role="textbox"], [contenteditable="true"], [data-tauri-drag-region="false"], [data-gouri-drag-region="false"]';

  function resolveDragElement(target) {
    if (!target) {
      return null;
    }
    if (target.nodeType === 3) {
      target = target.parentElement;
    }
    if (!target || typeof target.closest !== "function") {
      return null;
    }
    return target;
  }

  function isWindowDragRegionEvent(e) {
    if (!e || e.button !== 0) {
      return false;
    }
    if (e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) {
      return false;
    }
    var el = resolveDragElement(e.target);
    if (!el) {
      return false;
    }
    if (el.closest(NON_DRAG_SELECTOR)) {
      return false;
    }
    var dragEl = el.closest("[data-tauri-drag-region], [data-gouri-drag-region]");
    if (dragEl) {
      var tauriAttr =
        typeof dragEl.getAttribute === "function"
          ? dragEl.getAttribute("data-tauri-drag-region")
          : null;
      var gouriAttr =
        typeof dragEl.getAttribute === "function"
          ? dragEl.getAttribute("data-gouri-drag-region")
          : null;
      if (tauriAttr !== "false" && gouriAttr !== "false") {
        return true;
      }
    }
    return typeof e.clientY === "number" && e.clientY >= 0 && e.clientY <= 36;
  }

  function installWindowDragHandlers() {
    var doc = global.document;
    if (!doc || typeof doc.addEventListener !== "function") {
      return;
    }
    if (doc.__GOURI_DRAG_INSTALLED__) {
      return;
    }
    doc.__GOURI_DRAG_INSTALLED__ = true;

    doc.addEventListener(
      "mousedown",
      function (e) {
        if (typeof e.buttons === "number" && e.buttons !== 1) {
          return;
        }
        if (typeof e.detail === "number" && e.detail > 1) {
          return;
        }
        if (!isWindowDragRegionEvent(e)) {
          return;
        }
        if (typeof e.preventDefault === "function") {
          e.preventDefault();
        }
        internals.invoke("plugin:window|start_dragging", {}).catch(function () {});
      },
      false
    );

    doc.addEventListener(
      "dblclick",
      function (e) {
        if (!isWindowDragRegionEvent(e)) {
          return;
        }
        if (typeof e.preventDefault === "function") {
          e.preventDefault();
        }
        internals.invoke("plugin:window|toggle_maximize", {}).catch(function () {});
      },
      false
    );
  }

  installWindowDragHandlers();
})(typeof window !== "undefined" ? window : globalThis);
