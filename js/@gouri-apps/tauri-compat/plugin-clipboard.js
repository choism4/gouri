import { invoke } from './core.js';
import { Image, transformImage } from './image.js';

/**
 * Writes plain text to the system clipboard via Gouri's clipboard plugin.
 *
 * @param {string} text
 * @returns {Promise<void>}
 */
export async function writeText(text) {
  return invoke('plugin:clipboard|writeText', { text });
}

/**
 * Reads plain text from the system clipboard via Gouri's clipboard plugin.
 *
 * @returns {Promise<string>}
 */
export async function readText() {
  return invoke('plugin:clipboard|readText', {});
}

/**
 * Writes HTML (with optional plain-text fallback) to the system clipboard.
 *
 * @param {string} html
 * @param {string} [altText]
 * @returns {Promise<void>}
 */
export async function writeHtml(html, altText) {
  return invoke('plugin:clipboard|writeHtml', { html, altText: altText ?? '' });
}

/**
 * Clears the system clipboard.
 *
 * @returns {Promise<void>}
 */
export async function clear() {
  return invoke('plugin:clipboard-manager|clear', {});
}

/**
 * Writes text marked as a secret: clipboard history and clipboard managers
 * skip it where the platform supports that.
 *
 * @param {string} text
 * @returns {Promise<void>}
 */
export async function writeSecret(text) {
  return invoke('plugin:clipboard-manager|write_secret', { text });
}

/**
 * Writes an image to the clipboard: an {@link Image}, encoded image bytes, a
 * path, or (Gouri also accepts) `{ rgba, width, height }`.
 *
 * @param {string | import('./image.js').Image | Uint8Array | ArrayBuffer | number[]} image
 * @returns {Promise<void>}
 */
export async function writeImage(image) {
  await invoke('plugin:clipboard-manager|write_image', { image: transformImage(image) });
}

/**
 * Reads the clipboard image as an {@link Image} resource of this webview.
 *
 * @returns {Promise<import('./image.js').Image>}
 */
export async function readImage() {
  return invoke('plugin:clipboard-manager|read_image').then((rid) => new Image(rid));
}
