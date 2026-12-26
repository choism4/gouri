import { Channel, invoke } from './core.js';
import { listen } from './event.js';

import { BaseDirectory } from './path.js';

// Upstream plugin-fs re-exports BaseDirectory from @tauri-apps/api/path.
export { BaseDirectory };

export const SeekMode = Object.freeze({
  Start: 0,
  Current: 1,
  End: 2,
});

function bytesToBase64(data) {
  const bytes =
    data instanceof Uint8Array
      ? data
      : data instanceof ArrayBuffer
        ? new Uint8Array(data)
        : ArrayBuffer.isView(data)
          ? new Uint8Array(data.buffer, data.byteOffset, data.byteLength)
          : new Uint8Array(data ?? []);
  const chunkSize = 0x8000;
  const parts = [];
  for (let i = 0; i < bytes.length; i += chunkSize) {
    parts.push(String.fromCharCode.apply(null, bytes.subarray(i, Math.min(i + chunkSize, bytes.length))));
  }
  return btoa(parts.join(''));
}

function base64ToUint8Array(b64) {
  if (!b64) return new Uint8Array(0);
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) {
    out[i] = bin.charCodeAt(i);
  }
  return out;
}

function normalizeFileInfo(raw) {
  if (!raw || typeof raw !== 'object') return raw;
  const toDate = (v) => (v === null || v === undefined ? null : new Date(v));
  return {
    ...raw,
    mtime: toDate(raw.mtime),
    atime: toDate(raw.atime),
    birthtime: toDate(raw.birthtime),
  };
}

function binaryResult(res) {
  if (res instanceof ArrayBuffer) return new Uint8Array(res);
  if (res instanceof Uint8Array) return res;
  if (ArrayBuffer.isView(res)) return new Uint8Array(res.buffer, res.byteOffset, res.byteLength);
  if (res && typeof res === 'object' && typeof res.__gouri_binary_b64__ === 'string') {
    return base64ToUint8Array(res.__gouri_binary_b64__);
  }
  if (Array.isArray(res)) return new Uint8Array(res);
  return new Uint8Array(0);
}

/**
 * Reads a file as raw binary bytes via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<Uint8Array>}
 */
export async function readFile(path, options) {
  return binaryResult(await invoke('plugin:fs|read_file', { path, ...(options ?? {}) }));
}

// Upstream accepts a file: URL wherever it takes a path.
function pathArg(path) {
  if (typeof URL !== 'undefined' && path instanceof URL) {
    if (path.protocol !== 'file:') throw new TypeError('Must be a file URL.');
    return path.toString();
  }
  return path;
}

/**
 * Writes raw binary bytes to a file via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Uint8Array | ArrayBuffer | number[]} data
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function writeFile(path, data, options) {
  return invoke('plugin:fs|write_file', {
    path,
    dataBase64: bytesToBase64(data),
    ...(options ?? {}),
  });
}

/**
 * Renames or moves a file or directory via Gouri's filesystem plugin.
 *
 * @param {string} oldPath
 * @param {string} newPath
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function rename(oldPath, newPath, options) {
  return invoke('plugin:fs|rename', { oldPath, newPath, ...(options ?? {}) });
}

/**
 * Returns file metadata (following symlinks) via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 */
export async function stat(path, options) {
  return normalizeFileInfo(await invoke('plugin:fs|stat', { path, ...(options ?? {}) }));
}

/**
 * Returns file metadata (without following symlinks) via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 */
export async function lstat(path, options) {
  return normalizeFileInfo(await invoke('plugin:fs|lstat', { path, ...(options ?? {}) }));
}

export class FileHandle {
  constructor(rid) {
    this.rid = rid;
  }

  async read(buffer) {
    const res = await invoke('plugin:fs|read', { rid: this.rid, len: buffer.byteLength });
    if (!res || res.eof) return null;
    const bytes = base64ToUint8Array(res.bytesBase64);
    buffer.set(bytes);
    return bytes.byteLength;
  }

  async write(data) {
    return invoke('plugin:fs|write', { rid: this.rid, dataBase64: bytesToBase64(data) });
  }

  async seek(offset, whence) {
    return invoke('plugin:fs|seek', { rid: this.rid, offset, whence });
  }

  async stat() {
    return normalizeFileInfo(await invoke('plugin:fs|fstat', { rid: this.rid }));
  }

  async truncate(len) {
    await invoke('plugin:fs|ftruncate', { rid: this.rid, len });
  }

  async close() {
    await invoke('plugin:fs|close', { rid: this.rid });
  }
}

export async function create(path, options) {
  const rid = await invoke('plugin:fs|create', { path: pathArg(path), ...(options ?? {}) });
  return new FileHandle(rid);
}

export async function truncate(path, len, options) {
  await invoke('plugin:fs|truncate', { path: pathArg(path), len, ...(options ?? {}) });
}

export async function size(path, options) {
  return invoke('plugin:fs|size', { path: pathArg(path), ...(options ?? {}) });
}

// Lines are read lazily: the first next() opens a reader on the backend and
// each next() fetches one line as its bytes plus a trailing done flag
// (1 = iteration over). return() closes a reader left open by an early exit.
export async function readTextFileLines(path, options) {
  const pathStr = pathArg(path);
  return {
    path: pathStr,
    rid: null,

    async next() {
      const decoder = new TextDecoder(options?.encoding ?? 'utf-8');
      if (this.rid === null) {
        this.rid = await invoke('plugin:fs|read_text_file_lines', {
          path: pathStr,
          ...(options ?? {}),
          encoding: decoder.encoding,
        });
      }
      let bytes;
      try {
        bytes = binaryResult(await invoke('plugin:fs|read_text_file_lines_next', { rid: this.rid }));
      } catch (error) {
        // the backend closes the reader on errors; the next call starts over
        this.rid = null;
        throw error;
      }
      if (bytes.byteLength === 0 || bytes[bytes.byteLength - 1] === 1) {
        this.rid = null;
        return { value: null, done: true };
      }
      return { value: decoder.decode(bytes.subarray(0, bytes.byteLength - 1)), done: false };
    },

    async return() {
      if (this.rid !== null) {
        const rid = this.rid;
        this.rid = null;
        await invoke('plugin:fs|close', { rid });
      }
      return { value: null, done: true };
    },

    [Symbol.asyncIterator]() {
      return this;
    },
  };
}

/**
 * Opens a file and returns a FileHandle via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<FileHandle>}
 */
export async function open(path, options) {
  const rid = await invoke('plugin:fs|open', { path, ...(options ?? {}) });
  return new FileHandle(rid);
}

/**
 * Reads a UTF-8 text file via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<string>}
 */
export async function readTextFile(path, options) {
  return invoke('plugin:fs|read_text_file', { path, ...(options ?? {}) });
}

/**
 * Writes UTF-8 text to a file via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {string} contents
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function writeTextFile(path, contents, options) {
  return invoke('plugin:fs|write_text_file', { path, contents, ...(options ?? {}) });
}

/**
 * Checks whether a path exists via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<boolean>}
 */
export async function exists(path, options) {
  return invoke('plugin:fs|exists', { path, ...(options ?? {}) });
}

/**
 * Creates a directory via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function mkdir(path, options) {
  return invoke('plugin:fs|mkdir', { path, ...(options ?? {}) });
}

/**
 * Removes a file or directory via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function remove(path, options) {
  return invoke('plugin:fs|remove', { path, ...(options ?? {}) });
}

/**
 * Lists directory entries via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<Array<{ name: string, isDirectory: boolean, isFile: boolean, isSymlink: boolean }>>}
 */
export async function readDir(path, options) {
  return invoke('plugin:fs|read_dir', { path, ...(options ?? {}) });
}

/**
 * Copies a file from `fromPath` to `toPath` via Gouri's filesystem plugin.
 *
 * @param {string} fromPath
 * @param {string} toPath
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<void>}
 */
export async function copyFile(fromPath, toPath, options) {
  return invoke('plugin:fs|copy_file', { fromPath, toPath, ...(options ?? {}) });
}

async function startWatch(cmd, paths, cb, options = {}) {
  const pathList = Array.isArray(paths) ? paths : [paths];
  let watchId = 0;
  let unwatchCalled = false;
  const channel = new Channel((event) => {
    if (!unwatchCalled && typeof cb === 'function') {
      cb(event);
    }
  });

  const unlisten = await listen('fs://watch-event', (ev) => {
    if (unwatchCalled || typeof cb !== 'function') return;
    const payload = ev?.payload;
    if (payload && (watchId === 0 || payload.id === watchId)) {
      cb(payload);
    }
  });

  try {
    watchId = await invoke(cmd, {
      paths: pathList,
      options: options ?? {},
      onEvent: channel,
    });
  } catch (err) {
    unlisten();
    throw err;
  }

  return async () => {
    if (unwatchCalled) return;
    unwatchCalled = true;
    unlisten();
    if (watchId) {
      await invoke('plugin:fs|unwatch', { id: watchId });
    }
  };
}

/**
 * Watches one or more paths for debounced filesystem changes via Gouri's filesystem plugin.
 *
 * @param {string | string[]} paths
 * @param {(event: { id?: number, type: unknown, paths: string[], attrs?: Record<string, unknown> }) => void} cb
 * @param {{ baseDir?: number, recursive?: boolean, delayMs?: number }} [options]
 * @returns {Promise<() => Promise<void>>}
 */
export async function watch(paths, cb, options) {
  return startWatch('plugin:fs|watch', paths, cb, options);
}

/**
 * Watches one or more paths for immediate (non-debounced) filesystem changes via Gouri's filesystem plugin.
 *
 * @param {string | string[]} paths
 * @param {(event: { id?: number, type: unknown, paths: string[], attrs?: Record<string, unknown> }) => void} cb
 * @param {{ baseDir?: number, recursive?: boolean }} [options]
 * @returns {Promise<() => Promise<void>>}
 */
export async function watchImmediate(paths, cb, options) {
  return startWatch('plugin:fs|watch_immediate', paths, cb, options);
}
