package ipc

// TransportCodecJS declares the JavaScript helpers a runtime's
// __GOURI_INTERNALS__ transport uses to speak the Gouri IPC wire format:
// raw ArrayBuffer / TypedArray arguments travel as {__gouri_raw_b64__},
// invoke option headers are normalized to a string map, and a
// {__gouri_binary_b64__} result is decoded back to an ArrayBuffer. It is
// spliced into a runtime's internals IIFE so every runtime transport encodes
// the same way bridge.js does.
const TransportCodecJS = `
  function gouriEncodeBytesBase64(bytes) {
    const chunkSize = 0x8000;
    const parts = [];
    for (let i = 0; i < bytes.length; i += chunkSize) {
      parts.push(String.fromCharCode.apply(null, bytes.subarray(i, Math.min(i + chunkSize, bytes.length))));
    }
    return btoa(parts.join(""));
  }
  function gouriDecodeBinary(b64) {
    if (!b64) return new ArrayBuffer(0);
    const bin = atob(b64);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) {
      out[i] = bin.charCodeAt(i);
    }
    return out.buffer;
  }
  function gouriEncodeArgs(args) {
    if (args instanceof ArrayBuffer) {
      return { __gouri_raw_b64__: gouriEncodeBytesBase64(new Uint8Array(args)) };
    }
    if (ArrayBuffer.isView(args)) {
      return { __gouri_raw_b64__: gouriEncodeBytesBase64(new Uint8Array(args.buffer, args.byteOffset, args.byteLength)) };
    }
    return args === undefined ? null : args;
  }
  function gouriNormalizeHeaders(raw) {
    if (!raw) return null;
    const out = {};
    let hasAny = false;
    if (typeof Headers !== "undefined" && raw instanceof Headers) {
      raw.forEach(function(val, key) { out[String(key)] = String(val); hasAny = true; });
    } else if (Array.isArray(raw)) {
      for (let i = 0; i < raw.length; i++) {
        if (Array.isArray(raw[i]) && raw[i].length >= 2) {
          out[String(raw[i][0])] = String(raw[i][1]);
          hasAny = true;
        }
      }
    } else if (typeof raw === "object") {
      for (const k of Object.keys(raw)) {
        if (raw[k] !== undefined && raw[k] !== null) {
          out[String(k)] = String(raw[k]);
          hasAny = true;
        }
      }
    }
    return hasAny ? out : null;
  }
  function gouriDecodeResult(data) {
    if (data && typeof data === "object" && !Array.isArray(data) && typeof data.__gouri_binary_b64__ === "string") {
      return gouriDecodeBinary(data.__gouri_binary_b64__);
    }
    return data === undefined ? null : data;
  }
  // Numbers of calls differ between pages, so that a page cannot be taken for
  // the one before it in the same window.
  const gouriPageID = "gouri_" + Array.from(crypto.getRandomValues(new Uint32Array(2)), function(n) { return n.toString(36); }).join("") + "_";
  // The invoke key is only in this closure. WebView2 also runs init scripts in
  // frames; a frame of another site gets no key.
  const gouriInvokeKey = (function() {
    try {
      if (window.top && window.top !== window) void window.top.location.href;
      return "__GOURI_INVOKE_KEY_VALUE__";
    } catch (_) {
      return "";
    }
  })();
  const GOURI_DIRECT_IPC_MAX_BODY = 4 * 1024 * 1024;
  let gouriDirectRefused = false;
  function gouriIsMainThreadOnlyCmd(cmd) {
    return (
      cmd === "plugin:window|start_dragging" ||
      cmd === "__gouri_internal_start_dragging" ||
      cmd === "plugin:window|toggle_maximize" ||
      cmd === "plugin:window|internal_toggle_maximize" ||
      cmd === "__gouri_internal_toggle_maximize"
    );
  }
  function gouriResolveDirectIPCBase() {
    const internals = typeof window !== "undefined" ? window.__GOURI_INTERNALS__ : null;
    if (internals && internals.directIPC === false) {
      return null;
    }
    if (internals && typeof internals.ipcBase === "string") {
      return internals.ipcBase.length > 0 ? internals.ipcBase.replace(/\/+$/, "") : null;
    }
    const loc = typeof window !== "undefined" ? window.location : null;
    if (!loc) {
      return null;
    }
    if (loc.protocol === "gouri:" && loc.host) {
      return "gouri://" + loc.host + "/__ipc__";
    }
    if ((loc.protocol === "http:" || loc.protocol === "https:") && typeof loc.hostname === "string") {
      const host = loc.hostname.toLowerCase();
      if (host === "gouri.localhost") {
        return loc.origin + "/__ipc__";
      }
      if (host === "localhost" || host === "127.0.0.1" || host === "[::1]" || host === "::1") {
        return "gouri://__ipc__";
      }
    }
    return null;
  }
  function gouriBuildDirectIPCRequest(cmd, args, options, id, windowLabel) {
    if (typeof cmd !== "string" || cmd.length === 0) return null;
    if (gouriIsMainThreadOnlyCmd(cmd)) return null;
    if (args instanceof ArrayBuffer || ArrayBuffer.isView(args)) return null;
    if (options && typeof options === "object" && (options.headers || options.signal)) return null;
    const base = gouriResolveDirectIPCBase();
    if (!base) return null;
    const init = { method: "POST", headers: { "X-Gouri-Invoke-Key": gouriInvokeKey } };
    let url = base + "/" + encodeURIComponent(cmd);
    let sep = "?";
    if (id) {
      url += sep + "id=" + encodeURIComponent(id);
      sep = "&";
    }
    if (windowLabel) {
      url += sep + "w=" + encodeURIComponent(windowLabel);
      sep = "&";
    }
    if (args !== undefined) {
      let jsonArgs;
      try {
        jsonArgs = JSON.stringify(args);
      } catch (_) {
        return null;
      }
      if (jsonArgs !== undefined) {
        if (jsonArgs.length > GOURI_DIRECT_IPC_MAX_BODY) return null;
        init.headers["Content-Type"] = "application/json";
        init.body = jsonArgs;
      }
    }
    return { url: url, init: init };
  }
  function gouriParseIPCResponse(res) {
    const getHdr = res && res.headers && typeof res.headers.get === "function"
      ? function(name) { return res.headers.get(name); }
      : function() { return null; };
    const ipcStatus = getHdr("X-Gouri-IPC-Status");
    if (ipcStatus === "err") {
      return res.text().then(function(msg) {
        throw new Error(msg || "ERR_UNKNOWN: IPC call failed");
      });
    }
    if (!res || !res.ok) {
      throw new Error("ERR_IPC_FETCH: HTTP " + (res ? res.status : 0));
    }
    if (getHdr("X-Gouri-IPC-Envelope") === "1") {
      return res.json().then(function(env) {
        if (!env || !env.ok) {
          throw new Error((env && env.error) || "ERR_UNKNOWN: IPC call failed");
        }
        return gouriDecodeResult(env.data);
      });
    }
    if (getHdr("X-Gouri-IPC-Binary") === "1") {
      return res.arrayBuffer();
    }
    const ct = String(getHdr("Content-Type") || "").toLowerCase();
    if (ct.indexOf("application/json") !== -1) {
      return res.json().then(function(val) {
        return gouriDecodeResult(val);
      });
    }
    return res.arrayBuffer();
  }
  function gouriDirectInvoke(cmd, args, options, id, windowLabel, fallbackFn) {
    const request = gouriDirectRefused ? null : gouriBuildDirectIPCRequest(cmd, args, options, id, windowLabel);
    if (!request) {
      return fallbackFn();
    }
    const fetchFn = typeof window !== "undefined" && typeof window.fetch === "function"
      ? window.fetch.bind(window)
      : (typeof fetch === "function" ? fetch : null);
    if (!fetchFn) {
      return fallbackFn();
    }
    let fetchPromise;
    try {
      fetchPromise = fetchFn(request.url, request.init);
    } catch (_) {
      return fallbackFn();
    }
    return fetchPromise.then(function(res) {
      const getHdr = res && res.headers && typeof res.headers.get === "function"
        ? function(name) { return res.headers.get(name); }
        : function() { return null; };
      const ipcStatus = getHdr("X-Gouri-IPC-Status");
      if (res && (res.status === 403 || res.status === 405)) {
        // The request itself was refused and nothing ran: this webview does
        // not send all of it. Messages do not depend on that.
        gouriDirectRefused = true;
        return { __gouriFallback__: true };
      }
      if (!ipcStatus) {
        return { __gouriFallback__: true };
      }
      return gouriParseIPCResponse(res).then(function(val) {
        const resolved = val === undefined ? null : val;
        if (window.__GOURI_INTERNALS__ && typeof window.__GOURI_INTERNALS__.onResolve === "function") {
          window.__GOURI_INTERNALS__.onResolve({ id: id, ok: true, data: resolved });
        }
        return { __gouriFallback__: false, value: resolved };
      }, function(err) {
        const e = err instanceof Error ? err : new Error(String(err));
        if (window.__GOURI_INTERNALS__ && typeof window.__GOURI_INTERNALS__.onResolve === "function") {
          window.__GOURI_INTERNALS__.onResolve({ id: id, ok: false, error: e.message });
        }
        throw e;
      });
    }, function() {
      return { __gouriFallback__: true };
    }).then(function(outcome) {
      if (outcome && outcome.__gouriFallback__) {
        return fallbackFn();
      }
      return outcome.value;
    });
  }
  function gouriBuildIPCResURL(token) {
    const internals = window.__GOURI_INTERNALS__;
    if (internals && typeof internals.ipcResBase === "string" && internals.ipcResBase.length > 0) {
      return internals.ipcResBase.replace(/\/+$/, "") + "/" + encodeURIComponent(token);
    }
    const loc = typeof window !== "undefined" ? window.location : null;
    if (loc) {
      if (loc.protocol === "gouri:" && loc.host) {
        return "gouri://" + loc.host + "/__ipc_res__/" + encodeURIComponent(token);
      }
      if (
        (loc.protocol === "http:" || loc.protocol === "https:") &&
        typeof loc.hostname === "string" &&
        loc.hostname.toLowerCase() === "gouri.localhost"
      ) {
        return loc.origin + "/__ipc_res__/" + encodeURIComponent(token);
      }
    }
    return "gouri://__ipc_res__/" + encodeURIComponent(token);
  }
  // Fetches a response that is too large for a message. If the page cannot fetch
  // it, post asks for the same response in a message; the token is still good.
  function gouriFetchIPCResponse(pending, id, token, post) {
    if (typeof id !== "string" || !id) return;
    const entry = pending.get(id);
    if (!entry) return;
    const askInMessage = function() {
      try {
        post(JSON.stringify({ id: id, __GOURI_RESPONSE__: token, __GOURI_INVOKE_KEY__: gouriInvokeKey }));
      } catch (err) {
        pending.delete(id);
        entry.reject(err instanceof Error ? err : new Error(String(err)));
      }
    };
    const fetchFn = typeof window !== "undefined" && typeof window.fetch === "function"
      ? window.fetch.bind(window)
      : (typeof fetch === "function" ? fetch : null);
    if (!fetchFn) {
      askInMessage();
      return;
    }
    const url = gouriBuildIPCResURL(token);
    fetchFn(url, { method: "POST", headers: { "X-Gouri-Invoke-Key": gouriInvokeKey } }).then(function(res) {
      if (!res || res.status === 403 || res.status === 405 || !res.headers || !res.headers.get("X-Gouri-IPC-Status")) {
        askInMessage();
        return;
      }
      pending.delete(id);
      return gouriSettleIPCResponse(entry, id, Promise.resolve(res).then(gouriParseIPCResponse));
    }, askInMessage);
  }
  function gouriSettleIPCResponse(entry, id, parsed) {
    return parsed.then(function(val) {
      const resolved = val === undefined ? null : val;
      entry.resolve(resolved);
      if (window.__GOURI_INTERNALS__ && typeof window.__GOURI_INTERNALS__.onResolve === "function") {
        window.__GOURI_INTERNALS__.onResolve({ id: id, ok: true, data: resolved });
      }
    }, function(err) {
      const e = err instanceof Error ? err : new Error(String(err));
      entry.reject(e);
      if (window.__GOURI_INTERNALS__ && typeof window.__GOURI_INTERNALS__.onResolve === "function") {
        window.__GOURI_INTERNALS__.onResolve({ id: id, ok: false, error: e.message });
      }
    });
  }
`
