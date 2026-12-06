function getInternals() {
  const root = typeof window !== "undefined" ? window : globalThis;
  const internals = root && root.__GOURI_INTERNALS__;
  if (!internals) {
    throw new Error(
      "ERR_IPC_UNAVAILABLE: window.__GOURI_INTERNALS__ is not initialized"
    );
  }
  return internals;
}

/**
 * Invoke a bound Go IPC command and resolve with its typed JSON response.
 * @template T
 * @param {string} cmd
 * @param {unknown} [args]
 * @returns {Promise<T>}
 */
export function invoke(cmd, args) {
  try {
    return getInternals().invoke(cmd, args);
  } catch (err) {
    return Promise.reject(err);
  }
}

/**
 * Listen for events emitted from Go or frontend via `gouri://<event>`.
 * @template T
 * @param {string} event
 * @param {(event: { event: string, payload: T }) => void} handler
 * @returns {Promise<() => void>}
 */
export function listen(event, handler) {
  try {
    return getInternals().listen(event, handler);
  } catch (err) {
    return Promise.reject(err);
  }
}

/**
 * Emit a `gouri://<event>` CustomEvent with an optional payload.
 * @template T
 * @param {string} event
 * @param {T} [payload]
 * @returns {Promise<void>}
 */
export function emit(event, payload) {
  try {
    return getInternals().emit(event, payload);
  } catch (err) {
    return Promise.reject(err);
  }
}

/**
 * Fetch raw binary bytes from Go's BinaryRegistry over `gouri://.../binary/<name>`
 * without JSON or base64 serialization.
 * @param {string} name
 * @param {Record<string, string | number | boolean | null | undefined>} [params]
 * @returns {Promise<ArrayBuffer>}
 */
export function fetchBinary(name, params) {
  try {
    return getInternals().fetchBinary(name, params);
  } catch (err) {
    return Promise.reject(err);
  }
}

/**
 * High-throughput binary command fast-path returning raw ArrayBuffer directly.
 * @param {string} name
 * @param {Record<string, string | number | boolean | null | undefined>} [params]
 * @returns {Promise<ArrayBuffer>}
 */
export function invokeBinary(name, params) {
  try {
    const internals = getInternals();
    if (typeof internals.invokeBinary === "function") {
      return internals.invokeBinary(name, params);
    }
    return internals.fetchBinary(name, params);
  } catch (err) {
    return Promise.reject(err);
  }
}
