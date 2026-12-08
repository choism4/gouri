import { invoke } from './core.js';
import { listen } from './event.js';

/**
 * `@tauri-apps/plugin-store` for Gouri. A store is a JSON file inside the app
 * data directory, held by the backend as a resource id.
 */

/**
 * Creates a store or loads an existing one at `path` (relative to the app
 * data directory). A store already loaded at that path is returned.
 *
 * @param {string} path
 * @param {import('./plugin-store.js').StoreOptions} [options]
 * @returns {Promise<Store>}
 */
export async function load(path, options) {
  return await Store.load(path, options);
}

/**
 * Returns the already loaded store at `path`, or null.
 *
 * @param {string} path
 * @returns {Promise<Store | null>}
 */
export async function getStore(path) {
  return await Store.get(path);
}

/**
 * A store that is loaded on first use.
 */
export class LazyStore {
  #path;
  #options;
  #store;

  /**
   * @param {string} path
   * @param {import('./plugin-store.js').StoreOptions} [options]
   */
  constructor(path, options) {
    this.#path = path;
    this.#options = options;
  }

  #get() {
    if (!this.#store) {
      this.#store = load(this.#path, this.#options);
    }
    return this.#store;
  }

  async init() {
    await this.#get();
  }

  async set(key, value) {
    return (await this.#get()).set(key, value);
  }

  async get(key) {
    return (await this.#get()).get(key);
  }

  async has(key) {
    return (await this.#get()).has(key);
  }

  async delete(key) {
    return (await this.#get()).delete(key);
  }

  async clear() {
    await (await this.#get()).clear();
  }

  async reset() {
    await (await this.#get()).reset();
  }

  async keys() {
    return (await this.#get()).keys();
  }

  async values() {
    return (await this.#get()).values();
  }

  async entries() {
    return (await this.#get()).entries();
  }

  async length() {
    return (await this.#get()).length();
  }

  async reload(options) {
    await (await this.#get()).reload(options);
  }

  async save() {
    await (await this.#get()).save();
  }

  async onKeyChange(key, cb) {
    return (await this.#get()).onKeyChange(key, cb);
  }

  async onChange(cb) {
    return (await this.#get()).onChange(cb);
  }

  async close() {
    if (this.#store) {
      await (await this.#store).close();
    }
  }
}

/**
 * A loaded key-value store (an upstream `Resource`).
 */
export class Store {
  #rid;

  /** @param {number} rid */
  constructor(rid) {
    this.#rid = rid;
  }

  /** @returns {number} */
  get rid() {
    return this.#rid;
  }

  /**
   * @param {string} path
   * @param {import('./plugin-store.js').StoreOptions} [options]
   */
  static async load(path, options) {
    const rid = await invoke('plugin:store|load', { path, options });
    return new Store(rid);
  }

  /** @param {string} path */
  static async get(path) {
    const rid = await invoke('plugin:store|get_store', { path });
    return rid ? new Store(rid) : null;
  }

  async set(key, value) {
    await invoke('plugin:store|set', { rid: this.#rid, key, value });
  }

  async get(key) {
    const [value, exists] = await invoke('plugin:store|get', { rid: this.#rid, key });
    return exists ? value : undefined;
  }

  async has(key) {
    return await invoke('plugin:store|has', { rid: this.#rid, key });
  }

  async delete(key) {
    return await invoke('plugin:store|delete', { rid: this.#rid, key });
  }

  async clear() {
    await invoke('plugin:store|clear', { rid: this.#rid });
  }

  async reset() {
    await invoke('plugin:store|reset', { rid: this.#rid });
  }

  async keys() {
    return await invoke('plugin:store|keys', { rid: this.#rid });
  }

  async values() {
    return await invoke('plugin:store|values', { rid: this.#rid });
  }

  async entries() {
    return await invoke('plugin:store|entries', { rid: this.#rid });
  }

  async length() {
    return await invoke('plugin:store|length', { rid: this.#rid });
  }

  /** @param {{ ignoreDefaults?: boolean }} [options] */
  async reload(options) {
    await invoke('plugin:store|reload', { rid: this.#rid, ...options });
  }

  async save() {
    await invoke('plugin:store|save', { rid: this.#rid });
  }

  async onKeyChange(key, cb) {
    return await listen('store://change', (event) => {
      const p = event.payload;
      if (p && p.resourceId === this.#rid && p.key === key) {
        cb(p.exists ? p.value : undefined);
      }
    });
  }

  async onChange(cb) {
    return await listen('store://change', (event) => {
      const p = event.payload;
      if (p && p.resourceId === this.#rid) {
        cb(p.key, p.exists ? p.value : undefined);
      }
    });
  }

  /** Closes the store resource (upstream `Resource.close`). */
  async close() {
    await invoke('plugin:store|close', { rid: this.#rid });
  }
}
