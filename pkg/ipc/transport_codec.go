package ipc

// TransportCodecJS declares the JavaScript helpers a runtime's
// __GOURI_INTERNALS__ transport uses to speak the Gouri IPC wire format:
// raw ArrayBuffer / TypedArray arguments travel as {__gouri_raw_b64__},
// invoke option headers are normalized to a string map, and a
// {__gouri_binary_b64__} result is decoded back to an ArrayBuffer. It is
// spliced into a runtime's internals IIFE so every runtime transport encodes
// the same way bridge.js does.
const TransportCodecJS = IPCReplacerJS + `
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
`

// IPCReplacerJS declares gouriIpcReplacer, the JSON.stringify replacer every
// Gouri transport applies to an invoke message. It is Tauri's
// process-ipc-message-fn replacer: a Map becomes a plain object, a
// Uint8Array or ArrayBuffer nested anywhere in the arguments becomes an
// array of byte values, and an object carrying __TAURI_TO_IPC_KEY__ (the
// SERIALIZE_TO_IPC_FN of @tauri-apps/api/core) is replaced by what that
// method returns. bridge.js carries the same function.
const IPCReplacerJS = `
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
`
