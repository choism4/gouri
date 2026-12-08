import { invoke } from './core.js';
import { Window, getAllWindows, getCurrentWindow } from './window.js';

const webviewWindowRegistry = new Map();
let skipCreateInvoke = false;

function createExistingWebviewWindow(label, options = {}) {
  skipCreateInvoke = true;
  try {
    return new WebviewWindow(label, options);
  } finally {
    skipCreateInvoke = false;
  }
}

function ensureWebviewWindow(win) {
  if (!win) return null;
  if (win instanceof WebviewWindow) {
    webviewWindowRegistry.set(win.label, win);
    return win;
  }
  if (webviewWindowRegistry.has(win.label)) {
    return webviewWindowRegistry.get(win.label);
  }
  return createExistingWebviewWindow(win.label);
}

export class WebviewWindow extends Window {
  constructor(label, options = {}) {
    super(label, options);
    webviewWindowRegistry.set(this.label, this);
    if (!skipCreateInvoke) {
      const createArgs = { ...(options ?? {}), label: this.label };
      invoke('plugin:window|create', createArgs)
        // Like @tauri-apps/api, delivered to this window's own listeners.
        .then(async () => this.emit('tauri://created'))
        .catch(async (err) => this.emit('tauri://error', err instanceof Error ? err.message : String(err)));
    }
  }

  static getCurrent() {
    return ensureWebviewWindow(getCurrentWindow());
  }

  static async getByLabel(label) {
    const win = await Window.getByLabel(label);
    return ensureWebviewWindow(win);
  }

  static async getAll() {
    const wins = await getAllWindows();
    return wins.map((w) => ensureWebviewWindow(w));
  }
}

export function getCurrentWebviewWindow() {
  return WebviewWindow.getCurrent();
}

export async function getAllWebviewWindows() {
  return WebviewWindow.getAll();
}
