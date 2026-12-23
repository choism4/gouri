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
      invoke('plugin:webview|create_webview_window', {
        options: {
          ...options,
          parent: typeof options?.parent === 'string' ? options.parent : options?.parent?.label,
          label: this.label,
        },
      })
        .then(() => this.emit('tauri://created'))
        .catch((err) => this.emit('tauri://error', err));
    }
  }

  get _eventTarget() {
    return { kind: 'WebviewWindow', label: this.label };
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
