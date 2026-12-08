let nextCallbackId = 1;

/**
 * `@tauri-apps/api/core` `SERIALIZE_TO_IPC_FN`: an object passed (at any
 * depth) in invoke arguments that has a method under this key is sent as
 * that method's return value. The Gouri IPC bridges apply the same JSON
 * replacer as Tauri, which also sends Uint8Array and ArrayBuffer values as
 * byte arrays and Map values as plain objects.
 */
export const SERIALIZE_TO_IPC_FN = '__TAURI_TO_IPC_KEY__';

/**
 * Returns the active window-like global object.
 * Supports browser `window` and mocked `globalThis.window` in tests.
 */
export function getWindow() {
  if (typeof window !== 'undefined' && window !== null) {
    return window;
  }
  return globalThis;
}

/**
 * Returns Gouri's runtime bridge (`window.__GOURI_INTERNALS__`), or throws a
 * deterministic error when running outside the Gouri webview runtime.
 */
export function getGouriInternals() {
  const win = getWindow();
  const internals = win?.__GOURI_INTERNALS__;
  if (!internals || typeof internals.invoke !== 'function') {
    throw new Error(
      'Gouri runtime bridge unavailable: window.__GOURI_INTERNALS__.invoke is not initialized'
    );
  }
  return internals;
}

/**
 * Invokes a backend Gouri command over the IPC bridge.
 * Matches `@tauri-apps/api/core` `invoke(cmd, args, options)`.
 *
 * @template T
 * @param {string} cmd
 * @param {Record<string, unknown>} [args]
 * @param {Record<string, unknown>} [_options]
 * @returns {Promise<T>}
 */
export async function invoke(cmd, args = {}, options) {
  if (typeof cmd !== 'string' || cmd.length === 0) {
    throw new TypeError('invoke: cmd must be a non-empty string');
  }
  const internals = getGouriInternals();
  const payload =
    args instanceof ArrayBuffer || ArrayBuffer.isView(args) ? args : (args ?? {});
  try {
    return await (options !== undefined
      ? internals.invoke(cmd, payload, options)
      : internals.invoke(cmd, payload));
  } catch (err) {
    // Like @tauri-apps/api, reject with the command's raw error value (a
    // string for Gouri commands), not an Error wrapper.
    throw err instanceof Error ? err.message : err;
  }
}

/**
 * Registers a callback on `window` under a deterministic handle name
 * (`__gouri_cb_<n>`) and returns its numeric callback ID.
 *
 * @template T
 * @param {(response: T) => void} [callback]
 * @param {boolean} [once=false]
 * @returns {number}
 */
export function transformCallback(callback, once = false) {
  const win = getWindow();
  if (win?.__TAURI_INTERNALS__ && typeof win.__TAURI_INTERNALS__.transformCallback === 'function') {
    return win.__TAURI_INTERNALS__.transformCallback(callback, once);
  }

  let id;
  let prop;
  do {
    id = nextCallbackId++;
    prop = `__gouri_cb_${id}`;
  } while (Object.prototype.hasOwnProperty.call(win, prop));

  Object.defineProperty(win, prop, {
    value: (response) => {
      if (once) {
        delete win[prop];
      }
      if (typeof callback === 'function') {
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

/**
 * Removes a callback registered with {@link transformCallback}.
 *
 * @param {number} id
 */
function unregisterCallback(id) {
  const win = getWindow();
  if (win?.__TAURI_INTERNALS__ && typeof win.__TAURI_INTERNALS__.unregisterCallback === 'function') {
    win.__TAURI_INTERNALS__.unregisterCallback(id);
    return;
  }
  delete win[`__gouri_cb_${id}`];
}

/**
 * `@tauri-apps/api/core` `Resource`: a handle to a backend resource that
 * lives in the calling webview's resource table (an `Image`, for example).
 * `close()` drops it from the table with `plugin:resources|close`.
 */
export class Resource {
  #rid;

  /** @returns {number} */
  get rid() {
    return this.#rid;
  }

  /** @param {number} rid */
  constructor(rid) {
    this.#rid = rid;
  }

  /**
   * Destroys and cleans up this resource from memory.
   * **You should not call any method on this object anymore and should drop
   * any reference to it.**
   *
   * @returns {Promise<void>}
   */
  async close() {
    return invoke('plugin:resources|close', {
      rid: this.rid,
    });
  }
}

if (typeof Symbol.asyncDispose === 'symbol') {
  Object.defineProperty(Resource.prototype, Symbol.asyncDispose, {
    value: async function asyncDispose() {
      await this.close();
    },
    writable: true,
    configurable: true,
  });
}

/**
 * `@tauri-apps/api/core` `Channel<T>`: the backend sends `{ message, index }`
 * messages and a final `{ end: true, index }`; messages are delivered in index
 * order and the callback is unregistered after the end message.
 *
 * @template T
 */
export class Channel {
  #onmessage;
  #nextMessageIndex = 0;
  #pendingMessages = [];
  #messageEndIndex = undefined;

  /**
   * @param {(response: T) => void} [onmessage]
   */
  constructor(onmessage) {
    this.#onmessage = typeof onmessage === 'function' ? onmessage : () => {};
    /** @type {number} */
    this.id = transformCallback((rawMessage) => {
      const index = rawMessage.index;
      if ('end' in rawMessage) {
        if (index == this.#nextMessageIndex) {
          this.#cleanupCallback();
        } else {
          this.#messageEndIndex = index;
        }
        return;
      }
      const message = rawMessage.message;
      if (index == this.#nextMessageIndex) {
        this.#deliver(message);
        this.#nextMessageIndex += 1;
        while (this.#nextMessageIndex in this.#pendingMessages) {
          const pending = this.#pendingMessages[this.#nextMessageIndex];
          this.#deliver(pending);
          delete this.#pendingMessages[this.#nextMessageIndex];
          this.#nextMessageIndex += 1;
        }
        if (this.#nextMessageIndex === this.#messageEndIndex) {
          this.#cleanupCallback();
        }
      } else {
        this.#pendingMessages[index] = message;
      }
    }, false);
  }

  #deliver(message) {
    try {
      this.#onmessage(message);
    } catch (error) {
      // A throwing handler must not stall the channel; report it as uncaught.
      queueMicrotask(() => {
        throw error;
      });
    }
  }

  #cleanupCallback() {
    unregisterCallback(this.id);
  }

  /** @param {(response: T) => void} handler */
  set onmessage(handler) {
    this.#onmessage = handler;
  }

  /** @returns {(response: T) => void} */
  get onmessage() {
    return this.#onmessage;
  }

  /**
   * Serializes the channel in the Tauri v2 IPC wire format.
   * @returns {string}
   */
  toJSON() {
    return `__CHANNEL__:${this.id}`;
  }
}

/**
 * Converts a local file path to an asset protocol URL, exactly like
 * `@tauri-apps/api/core` `convertFileSrc`: `<protocol>://localhost/<encodeURIComponent(path)>`.
 * The default `asset` protocol only serves files when
 * `app.security.assetProtocol.enable` is true and the path is in its scope.
 *
 * @param {string} filePath
 * @param {string} [protocol='asset']
 * @returns {string}
 */
export function convertFileSrc(filePath, protocol = 'asset') {
  const win = getWindow();
  if (win?.__TAURI_INTERNALS__ && typeof win.__TAURI_INTERNALS__.convertFileSrc === 'function') {
    return win.__TAURI_INTERNALS__.convertFileSrc(filePath, protocol);
  }
  return `${protocol}://localhost/${encodeURIComponent(filePath)}`;
}

/**
 * Returns `true` when running inside the Gouri (or Tauri) webview runtime.
 *
 * @returns {boolean}
 */
export function isTauri() {
  const win = getWindow();
  return Boolean(win && (win.__GOURI_INTERNALS__ || win.__TAURI_INTERNALS__));
}
