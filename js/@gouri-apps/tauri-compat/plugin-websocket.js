import { invoke, Channel } from './core.js';

/**
 * `@tauri-apps/plugin-websocket` for Gouri: the connection runs in the Go
 * backend and messages arrive through an IPC Channel.
 */
export default class WebSocket {
  /**
   * @param {number} id
   * @param {Set<(arg: import('./plugin-websocket.js').Message) => void>} listeners
   */
  constructor(id, listeners) {
    this.id = id;
    this.listeners = listeners;
  }

  /**
   * @param {string} url
   * @param {import('./plugin-websocket.js').ConnectionConfig} [config]
   * @returns {Promise<WebSocket>}
   */
  static async connect(url, config) {
    const listeners = new Set();
    const onMessage = new Channel();
    onMessage.onmessage = (message) => {
      listeners.forEach((l) => {
        l(message);
      });
    };
    if (config?.headers) {
      config.headers = Array.from(new Headers(config.headers).entries());
    }
    return await invoke('plugin:websocket|connect', { url, onMessage, config }).then(
      (id) => new WebSocket(id, listeners)
    );
  }

  /**
   * @param {(arg: import('./plugin-websocket.js').Message) => void} cb
   * @returns {() => void}
   */
  addListener(cb) {
    this.listeners.add(cb);
    return () => {
      this.listeners.delete(cb);
    };
  }

  /**
   * @param {import('./plugin-websocket.js').Message | string | number[]} message
   */
  async send(message) {
    let m;
    if (typeof message === 'string') {
      m = { type: 'Text', data: message };
    } else if (typeof message === 'object' && 'type' in message) {
      m = message;
    } else if (Array.isArray(message)) {
      m = { type: 'Binary', data: message };
    } else {
      throw new Error(
        'invalid `message` type, expected a `{ type: string, data: any }` object, a string or a numeric array'
      );
    }
    await invoke('plugin:websocket|send', { id: this.id, message: m });
  }

  async disconnect() {
    await this.send({ type: 'Close', data: { code: 1000, reason: 'Disconnected by client' } });
  }
}
