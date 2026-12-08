import { Channel, invoke } from './core.js';
import { listen } from './event.js';

export const BaseDirectory = Object.freeze({
  Audio: 1,
  Cache: 2,
  Config: 3,
  Data: 4,
  LocalData: 5,
  Document: 6,
  Download: 7,
  Picture: 8,
  Public: 9,
  Video: 10,
  Resource: 11,
  Temp: 12,
  AppConfig: 13,
  AppData: 14,
  AppLocalData: 15,
  AppCache: 16,
  AppLog: 17,
  Desktop: 18,
  Executable: 19,
  Font: 20,
  Home: 21,
  Runtime: 22,
  Template: 23,
});

/**
 * Reads a UTF-8 text file via Gouri's filesystem plugin.
 *
 * @param {string} path
 * @param {Record<string, unknown>} [options]
 * @returns {Promise<string>}
 */
export async function readTextFile(path, options) {
  return invoke('plugin:fs|readTextFile', { path, ...(options ?? {}) });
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
  return invoke('plugin:fs|writeTextFile', { path, contents, ...(options ?? {}) });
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
  return invoke('plugin:fs|readDir', { path, ...(options ?? {}) });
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
  return invoke('plugin:fs|copyFile', { fromPath, toPath, ...(options ?? {}) });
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
