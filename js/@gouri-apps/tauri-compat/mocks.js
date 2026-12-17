import { getWindow } from './core.js';

const mockedCallbacks = new Map();
const mockedEventListeners = new Map();
let nextMockCallbackId = 1;
let installedTauriInternals = false;
let installedGouriInternals = false;
let installedEventInternals = false;
let installedWindowLabel = false;

function ensureTauriInternals(win) {
  if (!win.__TAURI_INTERNALS__ || typeof win.__TAURI_INTERNALS__ !== 'object') {
    win.__TAURI_INTERNALS__ = {};
    installedTauriInternals = true;
  }
  return win.__TAURI_INTERNALS__;
}

function ensureGouriInternals(win) {
  if (!win.__GOURI_INTERNALS__ || typeof win.__GOURI_INTERNALS__ !== 'object') {
    win.__GOURI_INTERNALS__ = {};
    installedGouriInternals = true;
  }
  return win.__GOURI_INTERNALS__;
}

function dispatchMockDOMEvent(win, eventName, payload) {
  if (!win || typeof win.dispatchEvent !== 'function') {
    return;
  }
  const channel = `gouri://${eventName}`;
  let ev;
  if (typeof CustomEvent === 'function') {
    ev = new CustomEvent(channel, { detail: payload });
  } else if (typeof Event === 'function') {
    ev = new Event(channel);
    ev.detail = payload;
  } else {
    ev = { type: channel, detail: payload };
  }
  win.dispatchEvent(ev);
}

function handleMockEventCommand(win, cmd, args) {
  const payload = args && typeof args === 'object' ? args : {};
  switch (cmd) {
    case 'plugin:event|listen': {
      const event = String(payload.event ?? '');
      const handlerId = Number(payload.handler ?? 0);
      let list = mockedEventListeners.get(event);
      if (!list) {
        list = [];
        mockedEventListeners.set(event, list);
      }
      list.push(handlerId);
      return handlerId;
    }
    case 'plugin:event|unlisten': {
      const event = String(payload.event ?? '');
      const eventId = Number(payload.eventId ?? 0);
      const list = mockedEventListeners.get(event);
      if (list) {
        const idx = list.indexOf(eventId);
        if (idx >= 0) {
          list.splice(idx, 1);
        }
        if (list.length === 0) {
          mockedEventListeners.delete(event);
        }
      }
      return null;
    }
    case 'plugin:event|emit':
    case 'plugin:event|emit_to': {
      const event = String(payload.event ?? '');
      const eventPayload = payload.payload;
      const listeners = mockedEventListeners.get(event) ?? [];
      for (const id of [...listeners]) {
        const entry = mockedCallbacks.get(id);
        if (entry) {
          if (entry.once) {
            mockedCallbacks.delete(id);
          }
          entry.callback({ event, id, payload: eventPayload });
        }
      }
      dispatchMockDOMEvent(win, event, eventPayload);
      return null;
    }
    default:
      return undefined;
  }
}

/**
 * Intercepts Tauri/Gouri IPC `invoke(...)` calls during unit tests.
 * Matches `@tauri-apps/api/mocks` `mockIPC(cb, options)`.
 *
 * @param {(cmd: string, payload?: Record<string, unknown>) => unknown} cb
 * @param {{ shouldMockEvents?: boolean }} [options]
 */
export function mockIPC(cb, options = {}) {
  const win = getWindow();
  const tauri = ensureTauriInternals(win);
  const gouri = ensureGouriInternals(win);
  const shouldMockEvents = Boolean(options?.shouldMockEvents);

  function transformCallback(callback, once = false) {
    const id = nextMockCallbackId++;
    mockedCallbacks.set(id, {
      callback: typeof callback === 'function' ? callback : () => {},
      once: Boolean(once),
    });
    return id;
  }

  function unregisterCallback(id) {
    mockedCallbacks.delete(id);
  }

  function runCallback(id, data) {
    const entry = mockedCallbacks.get(id);
    if (!entry) {
      return;
    }
    if (entry.once) {
      mockedCallbacks.delete(id);
    }
    entry.callback(data);
  }

  async function invoke(cmd, args = {}, invokeOptions) {
    if (shouldMockEvents && typeof cmd === 'string' && cmd.startsWith('plugin:event|')) {
      return handleMockEventCommand(win, cmd, args);
    }
    if (typeof cb === 'function') {
      return cb(cmd, args, invokeOptions);
    }
    return undefined;
  }

  tauri.transformCallback = transformCallback;
  tauri.unregisterCallback = unregisterCallback;
  tauri.runCallback = runCallback;
  tauri.callbacks = mockedCallbacks;
  tauri.invoke = invoke;

  gouri.invoke = invoke;
  if (typeof gouri.currentWindowLabel !== 'function') {
    gouri.currentWindowLabel = () =>
      win.__GOURI_WINDOW_LABEL__ ||
      win.__TAURI_INTERNALS__?.metadata?.currentWindow?.label ||
      'main';
  }

  if (shouldMockEvents) {
    if (!win.__TAURI_EVENT_PLUGIN_INTERNALS__) {
      installedEventInternals = true;
    }
    win.__TAURI_EVENT_PLUGIN_INTERNALS__ = {
      unregisterListener(event, eventId) {
        unregisterCallback(eventId);
        handleMockEventCommand(win, 'plugin:event|unlisten', { event, eventId });
      },
    };
  }
}

/**
 * Mocks the current and additional window labels for `@tauri-apps/api/window`
 * and `@tauri-apps/api/webviewWindow`.
 * Matches `@tauri-apps/api/mocks` `mockWindows(current, ...additionalWindows)`.
 *
 * @param {string} current
 * @param {...string} additionalWindows
 */
export function mockWindows(current, ...additionalWindows) {
  const win = getWindow();
  const tauri = ensureTauriInternals(win);
  const gouri = ensureGouriInternals(win);

  const labels = [current, ...additionalWindows].map((label) => String(label));
  tauri.metadata = {
    currentWindow: { label: String(current) },
    currentWebview: { windowLabel: String(current), label: String(current) },
    windows: labels.map((label) => ({ label })),
    webviews: labels.map((label) => ({ windowLabel: label, label })),
  };

  if (win.__GOURI_WINDOW_LABEL__ === undefined) {
    installedWindowLabel = true;
  }
  win.__GOURI_WINDOW_LABEL__ = String(current);
  gouri.currentWindowLabel = () => String(current);
}

/**
 * Mocks `convertFileSrc` URL generation for a target OS (`'linux'`, `'macos'`,
 * `'windows'`).
 * Matches `@tauri-apps/api/mocks` `mockConvertFileSrc(osName)`.
 *
 * @param {'linux' | 'macos' | 'windows' | string} osName
 */
export function mockConvertFileSrc(osName) {
  const win = getWindow();
  const tauri = ensureTauriInternals(win);
  const target = String(osName || '').toLowerCase();

  tauri.convertFileSrc = (filePath, protocol = 'asset') => {
    const encoded = encodeURIComponent(String(filePath));
    if (target === 'windows') {
      return `http://${protocol}.localhost/${encoded}`;
    }
    return `${protocol}://localhost/${encoded}`;
  };
}

/**
 * Clears all mocks registered by `mockIPC`, `mockWindows`, and
 * `mockConvertFileSrc`.
 * Matches `@tauri-apps/api/mocks` `clearMocks()`.
 */
export function clearMocks() {
  const win = getWindow();
  mockedCallbacks.clear();
  mockedEventListeners.clear();

  if (win && typeof win === 'object') {
    if (installedTauriInternals || win.__TAURI_INTERNALS__) {
      delete win.__TAURI_INTERNALS__;
    }
    if (installedGouriInternals || win.__GOURI_INTERNALS__) {
      delete win.__GOURI_INTERNALS__;
    }
    if (installedEventInternals || win.__TAURI_EVENT_PLUGIN_INTERNALS__) {
      delete win.__TAURI_EVENT_PLUGIN_INTERNALS__;
    }
    if (installedWindowLabel || win.__GOURI_WINDOW_LABEL__ !== undefined) {
      delete win.__GOURI_WINDOW_LABEL__;
    }
  }
  installedTauriInternals = false;
  installedGouriInternals = false;
  installedEventInternals = false;
  installedWindowLabel = false;
}
