import { invoke, Channel } from './core.js';

/**
 * `@tauri-apps/plugin-upload` for Gouri: transfers run in the Go backend and
 * progress arrives through an IPC Channel.
 */

/** @enum {string} */
export const HttpMethod = Object.freeze({
  Post: 'POST',
  Put: 'PUT',
  Patch: 'PATCH',
});

function randomId() {
  const ids = new Uint32Array(1);
  globalThis.crypto.getRandomValues(ids);
  return ids[0];
}

/**
 * JSON drops Map entries, so a Map of headers is sent as a plain object.
 * @param {Record<string, string> | Map<string, string> | undefined} headers
 */
function headersObject(headers) {
  if (headers instanceof Map) return Object.fromEntries(headers);
  return headers ?? {};
}

/** @param {((p: import('./plugin-upload.js').ProgressPayload) => void) | undefined} handler */
function progressChannel(handler) {
  const onProgress = new Channel();
  if (handler) onProgress.onmessage = handler;
  return onProgress;
}

/**
 * @param {string} url
 * @param {string} filePath
 * @param {(p: import('./plugin-upload.js').ProgressPayload) => void} [progressHandler]
 * @param {Record<string, string> | Map<string, string>} [headers]
 * @param {string} [method]
 * @returns {Promise<string>}
 */
export async function upload(url, filePath, progressHandler, headers, method) {
  return await invoke('plugin:upload|upload', {
    id: randomId(),
    url,
    filePath,
    headers: headersObject(headers),
    method: method ?? HttpMethod.Post,
    onProgress: progressChannel(progressHandler),
  });
}

/**
 * @param {string} url
 * @param {string} filePath
 * @param {(p: import('./plugin-upload.js').ProgressPayload) => void} [progressHandler]
 * @param {Record<string, string> | Map<string, string>} [headers]
 * @param {string} [body]
 * @returns {Promise<void>}
 */
export async function download(url, filePath, progressHandler, headers, body) {
  await invoke('plugin:upload|download', {
    id: randomId(),
    url,
    filePath,
    headers: headersObject(headers),
    onProgress: progressChannel(progressHandler),
    body,
  });
}
