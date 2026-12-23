import { getWindow, invoke, transformCallback } from './core.js';

export const TauriEvent = Object.freeze({
  WINDOW_RESIZED: 'tauri://resize',
  WINDOW_MOVED: 'tauri://move',
  WINDOW_CLOSE_REQUESTED: 'tauri://close-requested',
  WINDOW_DESTROYED: 'tauri://destroyed',
  WINDOW_FOCUS: 'tauri://focus',
  WINDOW_BLUR: 'tauri://blur',
  WINDOW_SCALE_FACTOR_CHANGED: 'tauri://scale-change',
  WINDOW_THEME_CHANGED: 'tauri://theme-changed',
  WINDOW_CREATED: 'tauri://window-created',
  WEBVIEW_CREATED: 'tauri://webview-created',
  DRAG_ENTER: 'tauri://drag-enter',
  DRAG_OVER: 'tauri://drag-over',
  DRAG_DROP: 'tauri://drag-drop',
  DRAG_LEAVE: 'tauri://drag-leave',
});

let nextListenerId = 1;

function toChannelName(event) {
  if (typeof event !== 'string' || event.length === 0) {
    throw new TypeError('event name must be a non-empty string');
  }
  return `gouri://${event}`;
}

function getEventTarget() {
  const win = getWindow();
  if (
    !win ||
    typeof win.addEventListener !== 'function' ||
    typeof win.removeEventListener !== 'function'
  ) {
    throw new Error(
      'Gouri event bridge unavailable: window.addEventListener/removeEventListener is not defined'
    );
  }
  return win;
}

function createCustomEvent(name, payload) {
  if (typeof CustomEvent === 'function') {
    return new CustomEvent(name, { detail: payload });
  }
  const ev = new Event(name);
  ev.detail = payload;
  return ev;
}

/**
 * Listens to the DOM event the runtime dispatches in the page
 * (`CustomEvent("gouri://" + event)`). Compat modules use it for messages that
 * upstream sends on a channel, so that they need no event permission; `listen`
 * uses it where there is no runtime (plain browsers and tests).
 *
 * @internal
 */
export async function _listenDom(event, handler) {
  const target = getEventTarget();
  const channel = toChannelName(event);
  const id = nextListenerId++;

  let active = true;
  const listener = (domEvent) => {
    if (!active) return;
    handler({ event, id, payload: domEvent?.detail });
  };

  target.addEventListener(channel, listener);

  return () => {
    if (!active) return;
    active = false;
    target.removeEventListener(channel, listener);
  };
}

function normalizeTarget(target) {
  return typeof target === 'string' ? { kind: 'AnyLabel', label: target } : target;
}

function hasEventCommands(win) {
  return typeof win?.__TAURI_INTERNALS__?.invoke === 'function';
}

async function unlistenEvent(event, eventId) {
  const win = getWindow();
  win.__TAURI_EVENT_PLUGIN_INTERNALS__?.unregisterListener(event, eventId);
  await win.__TAURI_INTERNALS__.invoke('plugin:event|unlisten', { event, eventId });
}

/**
 * Listens to an event, like `@tauri-apps/api/event` `listen`: the backend
 * registers the callback (`plugin:event|listen`, so the page needs the
 * permission) for the events of `options.target`, or for all events without it.
 *
 * @template T
 * @param {string} event
 * @param {(event: { event: string, id: number, payload: T }) => void} handler
 * @param {{ target?: string | { kind: string, label?: string } }} [options]
 * @returns {Promise<() => void>}
 */
export async function listen(event, handler, options) {
  if (typeof handler !== 'function') {
    throw new TypeError('listen: handler must be a function');
  }
  const win = getWindow();
  if (!hasEventCommands(win)) {
    return _listenDom(event, handler);
  }
  const eventId = await win.__TAURI_INTERNALS__.invoke('plugin:event|listen', {
    event,
    target: normalizeTarget(options?.target) ?? { kind: 'Any' },
    handler: transformCallback(handler),
  });
  return async () => unlistenEvent(event, eventId);
}

/**
 * Listens to a single occurrence of an event, then stops listening.
 *
 * @template T
 * @param {string} event
 * @param {(event: { event: string, id: number, payload: T }) => void} handler
 * @param {{ target?: string | { kind: string, label?: string } }} [options]
 * @returns {Promise<() => void>}
 */
export async function once(event, handler, options) {
  if (typeof handler !== 'function') {
    throw new TypeError('once: handler must be a function');
  }
  if (!hasEventCommands(getWindow())) {
    const unlisten = await _listenDom(event, (ev) => {
      unlisten();
      handler(ev);
    });
    return unlisten;
  }
  return listen(
    event,
    (ev) => {
      unlistenEvent(event, ev.id);
      handler(ev);
    },
    options
  );
}

/**
 * Emits an event to all listeners (`plugin:event|emit`), or dispatches it in
 * the page where there is no runtime.
 *
 * @param {string} event
 * @param {unknown} [payload]
 * @returns {Promise<void>}
 */
export async function emit(event, payload) {
  const channel = toChannelName(event);
  const win = getWindow();
  const internals = win?.__GOURI_INTERNALS__;

  if (typeof internals?.invoke === 'function') {
    await invoke('plugin:event|emit', {
      event,
      payload: payload === undefined ? null : payload,
    });
    return;
  }

  if (typeof internals?.emit === 'function') {
    await internals.emit(event, payload);
    return;
  }

  if (typeof win?.dispatchEvent === 'function') {
    win.dispatchEvent(createCustomEvent(channel, payload));
    return;
  }

  throw new Error(
    'Gouri event bridge unavailable: neither window.__GOURI_INTERNALS__.emit, window.__GOURI_INTERNALS__.invoke, nor window.dispatchEvent is available'
  );
}

/**
 * Emits an event to the listeners of a target (`plugin:event|emit_to`). A label
 * alone is `{ kind: 'AnyLabel', label }`.
 *
 * @param {string | { kind: string, label?: string }} target
 * @param {string} event
 * @param {unknown} [payload]
 * @returns {Promise<void>}
 */
export async function emitTo(target, event, payload) {
  toChannelName(event);
  const internals = getWindow()?.__GOURI_INTERNALS__;

  if (typeof internals?.invoke === 'function') {
    await invoke('plugin:event|emit_to', {
      target: normalizeTarget(target),
      event,
      payload: payload === undefined ? null : payload,
    });
    return;
  }

  if (typeof internals?.emitTo === 'function') {
    await internals.emitTo(target, event, payload);
    return;
  }

  await emit(event, payload);
}
