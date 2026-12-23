// Tauri v2 frontend internals on top of the Gouri IPC transport.
//
// Mirrors crates/tauri/scripts/core.js, the metadata/isTauri initialization in
// crates/tauri/src/manager/webview.rs, crates/tauri/src/event/init.js and
// crates/tauri/src/path/init.js, so @tauri-apps/api and plugin guest-js code
// (unaliased or bundled by third-party libraries) finds every field it reads.
// Every runtime injects this after its transport defines __GOURI_INTERNALS__;
// it is idempotent.
(function (global) {
  "use strict";

  // The transport is looked up on every call: an init script injected later
  // (ipc.BridgeScript() on runtimes that do not define __GOURI__) replaces
  // __GOURI_INTERNALS__, and native responses resolve on the current object,
  // so a captured reference would leave every promise pending.
  function transport() {
    return global.__GOURI_INTERNALS__;
  }
  if (!transport() || typeof transport().invoke !== "function") {
    return;
  }
  var existing = global.__TAURI_INTERNALS__;
  if (existing && existing.__gouri__) {
    return;
  }
  var osName = "__GOURI_TAURI_OS_NAME__";

  if (!Object.prototype.hasOwnProperty.call(global, "isTauri")) {
    Object.defineProperty(global, "isTauri", { value: true });
  }

  var internals = existing && typeof existing === "object" ? existing : {};

  function currentLabel() {
    var gouri = transport();
    if (gouri && typeof gouri.currentWindowLabel === "function") {
      return gouri.currentWindowLabel();
    }
    return typeof global.__GOURI_WINDOW_LABEL__ === "string" && global.__GOURI_WINDOW_LABEL__
      ? global.__GOURI_WINDOW_LABEL__
      : "main";
  }

  // ---- callbacks (core.js registerCallback / unregisterCallback / runCallback)
  var callbacks = new Map();

  function uid() {
    var id = 0;
    while (id === 0 || callbacks.has(id)) {
      if (global.crypto && typeof global.crypto.getRandomValues === "function") {
        id = global.crypto.getRandomValues(new Uint32Array(1))[0];
      } else {
        id = Math.floor(Math.random() * 4294967295) + 1;
      }
    }
    return id;
  }

  function unregisterCallback(id) {
    callbacks.delete(id);
  }

  function registerCallback(callback, once) {
    var identifier = uid();
    callbacks.set(identifier, function (data) {
      if (once) {
        unregisterCallback(identifier);
      }
      return callback && callback(data);
    });
    return identifier;
  }

  function runCallback(id, data) {
    var callback = callbacks.get(id);
    if (callback) {
      callback(data);
    } else if (global.console && typeof global.console.warn === "function") {
      global.console.warn(
        "[TAURI] Couldn't find callback id " + id +
          ". This might happen when the app is reloaded while Rust is running an asynchronous operation."
      );
    }
  }

  // ---- events (crates/tauri/src/event/mod.rs event_initialization_script and
  // unlisten_js_script). The backend evaluates a script that adds a listener
  // after plugin:event|listen was allowed, see internal/port/tauri/event.
  var LISTENERS = "__internal_unstable_listeners_object_id__";
  Object.defineProperty(global, "__internal_unstable_listeners_function_id__", {
    value: function (eventData, ids) {
      var listeners = (global[LISTENERS] && global[LISTENERS][eventData.event]) || {};
      for (var i = 0; i < ids.length; i++) {
        var listener = listeners[ids[i]];
        if (listener) {
          eventData.id = ids[i];
          global.__TAURI_INTERNALS__.runCallback(listener.handlerId, eventData);
        }
      }
    },
  });

  // An application that answers commands itself may not know plugin:event|listen.
  // It never delivered events any other way than in the DOM, so listen there.
  // A refused command is not unknown and stays refused.
  var DOM_LISTENER_IDS = 4294967296;
  var domListenerSeq = DOM_LISTENER_IDS;
  var domListeners = new Map();

  function isUnknownCommand(err) {
    return /^ERR_UNKNOWN_COMMAND|^unknown command/.test(String(rawError(err)));
  }

  function listenDom(event, handler) {
    domListenerSeq += 1;
    var eventId = domListenerSeq;
    var domListener = function (domEvent) {
      runCallback(handler, { event: event, id: eventId, payload: domEvent ? domEvent.detail : undefined });
    };
    domListeners.set(eventId, { event: event, handler: handler, domListener: domListener });
    global.addEventListener("gouri://" + event, domListener);
    return eventId;
  }

  function unregisterListener(event, eventId) {
    var entry = domListeners.get(eventId);
    if (entry) {
      if (entry.event === event) {
        domListeners.delete(eventId);
        global.removeEventListener("gouri://" + event, entry.domListener);
        unregisterCallback(entry.handler);
      }
      return;
    }
    var listeners = (global[LISTENERS] || {})[event];
    var listener = listeners && listeners[eventId];
    if (listener) {
      global.__TAURI_INTERNALS__.unregisterCallback(listener.handlerId);
    }
  }

  // ---- invoke: rejects with the raw command error like Tauri (not an Error)
  function rawError(err) {
    if (err instanceof Error) {
      return err.message;
    }
    return err;
  }

  function invoke(cmd, payload, options) {
    if (payload === undefined) {
      payload = {};
    }
    if (cmd === "plugin:event|unlisten" && payload && payload.eventId > DOM_LISTENER_IDS) {
      unregisterListener(payload.event, payload.eventId);
      return Promise.resolve(null);
    }
    var pending;
    try {
      var gouri = transport();
      pending = options !== undefined ? gouri.invoke(cmd, payload, options) : gouri.invoke(cmd, payload);
    } catch (err) {
      return Promise.reject(rawError(err));
    }
    return Promise.resolve(pending).then(undefined, function (err) {
      if (cmd === "plugin:event|listen" && isUnknownCommand(err)) {
        return listenDom(payload.event, payload.handler);
      }
      throw rawError(err);
    });
  }

  function ipc(message) {
    invoke(message.cmd, message.payload, message.options).then(
      function (r) {
        unregisterCallback(message.error);
        runCallback(message.callback, r);
      },
      function (e) {
        unregisterCallback(message.callback);
        runCallback(message.error, e);
      }
    );
  }

  var MEDIA_EXT = /\.(mp4|m4v|mov|webm|mkv|ogv|ogg|oga|opus|mp3|m4a|aac|flac|wav)$/i;

  function convertFileSrc(filePath, protocol) {
    var proto = protocol === undefined || protocol === null || protocol === "" ? "asset" : String(protocol);
    var encoded = encodeURIComponent(String(filePath));
    // WebKitGTK cannot play media from a custom scheme; the Linux runtime
    // defines __GOURI_MEDIA_BASE__ and serves gouri:// and asset:// audio/video
    // on that token-guarded loopback URL under the same scheme handler.
    var mediaBase = global.__GOURI_MEDIA_BASE__;
    if ((proto === "asset" || proto === "gouri") && typeof mediaBase === "string" && MEDIA_EXT.test(String(filePath))) {
      return mediaBase + proto + "/" + encoded;
    }
    return proto + "://localhost/" + encoded;
  }

  internals.invoke = invoke;
  internals.ipc = ipc;
  internals.transformCallback = registerCallback;
  internals.unregisterCallback = unregisterCallback;
  internals.runCallback = runCallback;
  internals.callbacks = callbacks;
  internals.convertFileSrc = convertFileSrc;
  Object.defineProperty(internals, "metadata", {
    configurable: true,
    enumerable: true,
    get: function () {
      var label = currentLabel();
      return {
        currentWindow: { label: label },
        currentWebview: { windowLabel: label, label: label },
      };
    },
  });
  internals.plugins = internals.plugins && typeof internals.plugins === "object" ? internals.plugins : {};
  internals.plugins.path =
    osName === "windows" ? { sep: "\\", delimiter: ";" } : { sep: "/", delimiter: ":" };
  Object.defineProperty(internals, "__gouri__", { value: true });

  if (!existing) {
    global.__TAURI_INTERNALS__ = internals;
  }
  if (!global.__TAURI_EVENT_PLUGIN_INTERNALS__) {
    Object.defineProperty(global, "__TAURI_EVENT_PLUGIN_INTERNALS__", {
      value: { unregisterListener: unregisterListener },
    });
  }

  // ---- drag regions (crates/tauri/src/window/scripts/drag.js). Only elements
  // carrying data-tauri-drag-region (or data-gouri-drag-region) drag the
  // window: bare/"true" for direct clicks on the element, "deep" for its
  // subtree, "false" to opt out; clickable elements block dragging.
  var CLICKABLE_TAGS = { A: 1, BUTTON: 1, INPUT: 1, SELECT: 1, TEXTAREA: 1, LABEL: 1, SUMMARY: 1 };
  var INTERACTIVE_ROLES = {
    button: 1, link: 1, menuitem: 1, tab: 1, checkbox: 1, radio: 1, switch: 1, option: 1,
  };

  function isClickableElement(el) {
    return (
      CLICKABLE_TAGS[el.tagName] === 1 ||
      (el.hasAttribute("contenteditable") && el.getAttribute("contenteditable") !== "false") ||
      (el.hasAttribute("tabindex") && el.getAttribute("tabindex") !== "-1") ||
      INTERACTIVE_ROLES[el.getAttribute("role")] === 1
    );
  }

  function dragRegionAttr(el) {
    var attr = el.getAttribute("data-tauri-drag-region");
    return attr === null ? el.getAttribute("data-gouri-drag-region") : attr;
  }

  function isDragRegion(composedPath) {
    for (var i = 0; i < composedPath.length; i++) {
      var el = composedPath[i];
      if (typeof HTMLElement === "undefined" || !(el instanceof HTMLElement)) {
        continue;
      }
      var attr = dragRegionAttr(el);
      if (isClickableElement(el) && attr === null) {
        return false;
      }
      if (attr === null) {
        continue;
      }
      if (attr === "false") {
        return false;
      }
      if (attr === "deep") {
        return true;
      }
      if (attr === "" || attr === "true") {
        return el === composedPath[0];
      }
    }
    return false;
  }

  var doc = global.document;
  if (doc && typeof doc.addEventListener === "function" && !doc.__GOURI_DRAG_INSTALLED__) {
    doc.__GOURI_DRAG_INSTALLED__ = true;
    var initialX = 0;
    var initialY = 0;
    doc.addEventListener("mousedown", function (e) {
      if (
        e.button === 0 &&
        (e.detail === 1 || e.detail === 2) &&
        typeof e.composedPath === "function" &&
        isDragRegion(e.composedPath())
      ) {
        if (osName === "macos" && e.detail === 2) {
          initialX = e.clientX;
          initialY = e.clientY;
          return;
        }
        e.preventDefault();
        e.stopImmediatePropagation();
        var cmd = e.detail === 2 ? "internal_toggle_maximize" : "start_dragging";
        internals.invoke("plugin:window|" + cmd).then(undefined, function (err) {
          if (global.console && typeof global.console.error === "function") {
            global.console.error(err);
          }
        });
      }
    });
    if (osName === "macos") {
      doc.addEventListener("mouseup", function (e) {
        if (
          e.button === 0 &&
          e.detail === 2 &&
          e.clientX === initialX &&
          e.clientY === initialY &&
          typeof e.composedPath === "function" &&
          isDragRegion(e.composedPath())
        ) {
          internals.invoke("plugin:window|internal_toggle_maximize").then(undefined, function (err) {
            if (global.console && typeof global.console.error === "function") {
              global.console.error(err);
            }
          });
        }
      });
    }
  }
})(typeof window !== "undefined" ? window : globalThis);
