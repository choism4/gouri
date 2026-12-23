import { getWindow, invoke } from './core.js';

/**
 * Gets the application version via `plugin:app|version`.
 *
 * @returns {Promise<string>}
 */
export async function getVersion() {
  try {
    return String(await invoke('plugin:app|version'));
  } catch {
    const win = getWindow();
    if (win?.__GOURI_INTERNALS__?.appVersion) {
      return String(win.__GOURI_INTERNALS__.appVersion);
    }
    return '0.1.0';
  }
}

/**
 * Gets the application name via `plugin:app|name`.
 *
 * @returns {Promise<string>}
 */
export async function getName() {
  try {
    return String(await invoke('plugin:app|name'));
  } catch {
    const win = getWindow();
    if (win?.__GOURI_INTERNALS__?.appName) {
      return String(win.__GOURI_INTERNALS__.appName);
    }
    if (typeof document !== 'undefined' && document.title) {
      return document.title;
    }
    return 'Gouri';
  }
}

/**
 * Gets the Tauri version this runtime is compatible with.
 *
 * @returns {Promise<string>}
 */
export async function getTauriVersion() {
  return invoke('plugin:app|tauri_version');
}

/**
 * Gets the application identifier of the configuration.
 *
 * @returns {Promise<string>}
 */
export async function getIdentifier() {
  return invoke('plugin:app|identifier');
}

/**
 * Gets the type of the bundle the application is packaged in, `null` when it is
 * not known.
 *
 * @returns {Promise<string | null>}
 */
export async function getBundleType() {
  return invoke('plugin:app|bundle_type');
}

/**
 * Whether the application can have several windows.
 *
 * @returns {Promise<boolean>}
 */
export async function supportsMultipleWindows() {
  return invoke('plugin:app|supports_multiple_windows');
}
