import { invoke } from './core.js';

/**
 * Writes plain text to the system clipboard via Gouri's clipboard plugin.
 *
 * @param {string} text
 * @returns {Promise<void>}
 */
export async function writeText(text) {
  return invoke('plugin:clipboard-manager|write_text', { text });
}

/**
 * Reads plain text from the system clipboard via Gouri's clipboard plugin.
 *
 * @returns {Promise<string>}
 */
export async function readText() {
  return invoke('plugin:clipboard-manager|read_text', {});
}

/**
 * Writes HTML (with optional plain-text fallback) to the system clipboard.
 *
 * @param {string} html
 * @param {string} [altText]
 * @returns {Promise<void>}
 */
export async function writeHtml(html, altText) {
  return invoke('plugin:clipboard-manager|write_html', { html, altText: altText ?? '' });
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
