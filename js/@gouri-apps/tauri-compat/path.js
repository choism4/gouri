import { invoke } from './core.js';

function isWindowsHost() {
  const navPlatform = typeof navigator !== 'undefined' ? String(navigator.platform ?? '') : '';
  return /^win/i.test(navPlatform);
}

/**
 * Returns the platform-specific path segment separator.
 *
 * @returns {string}
 */
export function sep() {
  return isWindowsHost() ? '\\' : '/';
}

/**
 * Returns the platform-specific PATH delimiter.
 *
 * @returns {string}
 */
export function delimiter() {
  return isWindowsHost() ? ';' : ':';
}

/**
 * Tauri's BaseDirectory enum (same numeric values as @tauri-apps/api/path).
 */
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

function resolveDirectory(directory, path) {
  const args = { directory };
  if (path !== undefined) args.path = path;
  return invoke('plugin:path|resolve_directory', args);
}

/**
 * Resolves a bundled resource path (BaseDirectory.Resource joined with
 * resourcePath), like upstream. Errors (unknown directory, permission
 * denied) reject; there is no fallback path.
 *
 * @param {string} resourcePath
 * @returns {Promise<string>}
 */
export async function resolveResource(resourcePath) {
  return resolveDirectory(BaseDirectory.Resource, resourcePath);
}

export async function audioDir() {
  return resolveDirectory(BaseDirectory.Audio);
}

export async function cacheDir() {
  return resolveDirectory(BaseDirectory.Cache);
}

export async function configDir() {
  return resolveDirectory(BaseDirectory.Config);
}

export async function dataDir() {
  return resolveDirectory(BaseDirectory.Data);
}

export async function localDataDir() {
  return resolveDirectory(BaseDirectory.LocalData);
}

export async function documentDir() {
  return resolveDirectory(BaseDirectory.Document);
}

export async function downloadDir() {
  return resolveDirectory(BaseDirectory.Download);
}

export async function pictureDir() {
  return resolveDirectory(BaseDirectory.Picture);
}

export async function publicDir() {
  return resolveDirectory(BaseDirectory.Public);
}

export async function videoDir() {
  return resolveDirectory(BaseDirectory.Video);
}

export async function resourceDir() {
  return resolveDirectory(BaseDirectory.Resource);
}

export async function tempDir() {
  return resolveDirectory(BaseDirectory.Temp);
}

export async function appConfigDir() {
  return resolveDirectory(BaseDirectory.AppConfig);
}

export async function appDataDir() {
  return resolveDirectory(BaseDirectory.AppData);
}

export async function appLocalDataDir() {
  return resolveDirectory(BaseDirectory.AppLocalData);
}

export async function appCacheDir() {
  return resolveDirectory(BaseDirectory.AppCache);
}

export async function appLogDir() {
  return resolveDirectory(BaseDirectory.AppLog);
}

export async function desktopDir() {
  return resolveDirectory(BaseDirectory.Desktop);
}

export async function executableDir() {
  return resolveDirectory(BaseDirectory.Executable);
}

export async function fontDir() {
  return resolveDirectory(BaseDirectory.Font);
}

export async function homeDir() {
  return resolveDirectory(BaseDirectory.Home);
}

export async function runtimeDir() {
  return resolveDirectory(BaseDirectory.Runtime);
}

export async function templateDir() {
  return resolveDirectory(BaseDirectory.Template);
}

/**
 * Resolves a sequence of paths or path segments into an absolute path,
 * starting at the current working directory of the app process.
 *
 * @param {...string} paths
 * @returns {Promise<string>}
 */
export async function resolve(...paths) {
  return invoke('plugin:path|resolve', { paths });
}

/**
 * Returns whether the path is absolute on the host platform.
 *
 * @param {string} path
 * @returns {Promise<boolean>}
 */
export async function isAbsolute(path) {
  return invoke('plugin:path|is_absolute', { path });
}

function normalizePosix(rawPath) {
  const input = String(rawPath ?? '').replace(/\\/g, '/');
  if (input.length === 0) return '.';

  const isAbsolute = input.startsWith('/');
  const trailingSlash = input.length > 1 && input.endsWith('/');
  const parts = input.split('/');
  const resolved = [];

  for (const part of parts) {
    if (!part || part === '.') continue;
    if (part === '..') {
      if (resolved.length > 0 && resolved[resolved.length - 1] !== '..') {
        resolved.pop();
      } else if (!isAbsolute) {
        resolved.push('..');
      }
    } else {
      resolved.push(part);
    }
  }

  let out = (isAbsolute ? '/' : '') + resolved.join('/');
  if (out.length === 0) out = isAbsolute ? '/' : '.';
  if (trailingSlash && !out.endsWith('/')) out += '/';
  return out;
}

/**
 * Joins path segments together and normalizes the result.
 *
 * @param {...string} paths
 * @returns {Promise<string>}
 */
export async function join(...paths) {
  const nonEmpty = paths.filter((p) => typeof p === 'string' && p.length > 0);
  if (nonEmpty.length === 0) return '.';
  return normalizePosix(nonEmpty.join('/'));
}

/**
 * Normalizes the given path, resolving `..` and `.` segments.
 *
 * @param {string} targetPath
 * @returns {Promise<string>}
 */
export async function normalize(targetPath) {
  return normalizePosix(targetPath);
}

/**
 * Returns the parent directory of a path.
 *
 * @param {string} targetPath
 * @returns {Promise<string>}
 */
export async function dirname(targetPath) {
  const raw = String(targetPath ?? '').replace(/\\/g, '/');
  if (raw.length === 0) return '.';
  const trimmed = raw.length > 1 ? raw.replace(/\/+$/, '') : raw;
  const idx = trimmed.lastIndexOf('/');
  if (idx === -1) return '.';
  if (idx === 0) return '/';
  return trimmed.slice(0, idx);
}

/**
 * Returns the last portion of a path, optionally stripping a trailing extension.
 *
 * @param {string} targetPath
 * @param {string} [ext]
 * @returns {Promise<string>}
 */
export async function basename(targetPath, ext) {
  const raw = String(targetPath ?? '').replace(/\\/g, '/');
  if (raw.length === 0) return '';
  const trimmed = raw.length > 1 ? raw.replace(/\/+$/, '') : raw;
  if (trimmed === '/') return '';
  const idx = trimmed.lastIndexOf('/');
  const base = idx === -1 ? trimmed : trimmed.slice(idx + 1);
  if (ext && base.endsWith(ext)) {
    return base.slice(0, base.length - ext.length);
  }
  return base;
}

/**
 * Returns the extension of a path, including the leading `.`.
 *
 * @param {string} targetPath
 * @returns {Promise<string>}
 */
export async function extname(targetPath) {
  const base = await basename(targetPath);
  const dot = base.lastIndexOf('.');
  if (dot <= 0) return '';
  return base.slice(dot);
}
