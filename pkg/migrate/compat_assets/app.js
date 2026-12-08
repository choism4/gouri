import { invoke } from './core.js';

const GOURI_COMPAT_TAURI_VERSION = '2.0.0-gouri';

/**
 * Gets the application version via `plugin:app|version`.
 *
 * @returns {Promise<string>}
 */
export async function getVersion() {
  return String(await invoke('plugin:app|version'));
}

/**
 * Gets the application name via `plugin:app|name`.
 *
 * @returns {Promise<string>}
 */
export async function getName() {
  return String(await invoke('plugin:app|name'));
}

/**
 * Returns the compatible Tauri API version provided by `@gouri-apps/tauri-compat`.
 *
 * @returns {Promise<string>}
 */
export async function getTauriVersion() {
  return GOURI_COMPAT_TAURI_VERSION;
}

/** Bundle type of the current application, as in `@tauri-apps/api/app`. */
export const BundleType = Object.freeze({
  Nsis: 'nsis',
  Msi: 'msi',
  Deb: 'deb',
  Rpm: 'rpm',
  AppImage: 'appimage',
  Pacman: 'pacman',
  App: 'app',
});

/**
 * Gets the application identifier (`identifier` in the config).
 *
 * @returns {Promise<string>}
 */
export async function getIdentifier() {
  return invoke('plugin:app|identifier');
}

/**
 * Shows the application on macOS without focusing a particular window.
 *
 * @returns {Promise<void>}
 */
export async function show() {
  return invoke('plugin:app|app_show');
}

/**
 * Hides the application on macOS.
 *
 * @returns {Promise<void>}
 */
export async function hide() {
  return invoke('plugin:app|app_hide');
}

/**
 * Sets whether the application has a Dock icon (macOS).
 *
 * @param {boolean} visible
 * @returns {Promise<void>}
 */
export async function setDockVisibility(visible) {
  return invoke('plugin:app|set_dock_visibility', { visible });
}

/**
 * Whether the platform supports multiple windows (true on desktop).
 *
 * @returns {Promise<boolean>}
 */
export async function supportsMultipleWindows() {
  return invoke('plugin:app|supports_multiple_windows');
}

/**
 * Exits the application with `code`.
 *
 * @param {number} [code=0]
 * @returns {Promise<void>}
 */
export async function exit(code = 0) {
  return invoke('plugin:app|exit', { code });
}
