import { getWindow, invoke } from './core.js';
import { emit, emitTo, listen, once, TauriEvent } from './event.js';
import { LogicalPosition, LogicalSize, PhysicalPosition, PhysicalSize, Position, Size } from './dpi.js';

const windowRegistry = new Map();

function currentLabel() {
  const win = getWindow();
  if (typeof window !== 'undefined' && window?.__GOURI_WINDOW_LABEL__) {
    return String(window.__GOURI_WINDOW_LABEL__);
  }
  if (win?.__GOURI_WINDOW_LABEL__) {
    return String(win.__GOURI_WINDOW_LABEL__);
  }
  if (win?.__GOURI_INTERNALS__?.windowLabel) {
    return String(win.__GOURI_INTERNALS__.windowLabel);
  }
  if (win?.location?.search) {
    const params = new URLSearchParams(win.location.search);
    const label = params.get('windowLabel');
    if (label) return label;
  }
  return 'main';
}

export { LogicalPosition, LogicalSize, PhysicalPosition, PhysicalSize };

function toPhysicalPosition(pos) {
  if (pos instanceof PhysicalPosition) return pos;
  return new PhysicalPosition(pos?.x ?? 0, pos?.y ?? 0);
}

function toPhysicalSize(size) {
  if (size instanceof PhysicalSize) return size;
  return new PhysicalSize(size?.width ?? 0, size?.height ?? 0);
}

function combineUnlisten(promises) {
  return Promise.all(promises).then((fns) => () => {
    for (const fn of fns) {
      if (typeof fn === 'function') fn();
    }
  });
}

function normalizeDragDropEvent(eventType, ev) {
  const payload = ev?.payload;
  if (payload && typeof payload === 'object' && 'type' in payload) {
    return ev;
  }
  const normalized =
    eventType === 'leave'
      ? { type: 'leave' }
      : eventType === 'over'
        ? { type: 'over', position: toPhysicalPosition(payload?.position ?? payload) }
        : {
            type: eventType,
            paths: Array.isArray(payload?.paths) ? payload.paths : [],
            position: toPhysicalPosition(payload?.position),
          };
  return { ...ev, payload: normalized };
}

// Events that upstream delivers inside the object that created the window.
const localTauriEvents = ['tauri://created', 'tauri://error'];

export class Window {
  constructor(label, options = {}) {
    this.listeners = Object.create(null);
    this.label = label || 'main';
    const doc = typeof document !== 'undefined' ? document : undefined;
    this._title = options?.title ? String(options.title) : (doc?.title || 'Gouri');
    this._visible = options?.visible !== undefined ? Boolean(options.visible) : true;
    this._minimized = false;
    this._maximized = false;
    this._fullscreen = Boolean(options?.fullscreen ?? false);
    this._focused = true;
    this._closeListeners = new Set();
    this._closeDispatchUnlisten = null;
    windowRegistry.set(this.label, this);
  }

  static getCurrent() {
    const label = currentLabel();
    return windowRegistry.get(label) ?? new Window(label);
  }

  // Like @tauri-apps/api, IPC errors (including capability denials) reject.
  static async getByLabel(label) {
    const exists = await invoke('plugin:window|exists', { label });
    if (!exists) {
      windowRegistry.delete(label);
      return null;
    }
    return windowRegistry.get(label) ?? new Window(label);
  }

  static async getAll() {
    const res = await invoke('plugin:window|list', {});
    if (!Array.isArray(res)) {
      throw new Error(`plugin:window|list returned ${typeof res}, expected an array`);
    }
    return res.map((entry) => {
      const label = typeof entry === 'string' ? entry : entry?.label;
      if (!label) {
        throw new Error('plugin:window|list returned an entry without a label');
      }
      return windowRegistry.get(label) ?? new Window(label);
    });
  }

  /** Kind of the event target this object listens for. */
  get _eventTarget() {
    return { kind: 'Window', label: this.label };
  }

  // Like upstream: these two concern the creation by this object, so they stay
  // in it and need no command.
  _handleTauriEvent(event, handler) {
    if (!localTauriEvents.includes(event)) {
      return false;
    }
    (this.listeners[event] ??= []).push(handler);
    return true;
  }

  _unlistenLocal(event, handler) {
    return () => {
      const listeners = this.listeners[event];
      const at = listeners.indexOf(handler);
      if (at >= 0) listeners.splice(at, 1);
    };
  }

  async listen(event, handler) {
    if (this._handleTauriEvent(event, handler)) {
      return this._unlistenLocal(event, handler);
    }
    return listen(event, handler, { target: this._eventTarget });
  }

  async once(event, handler) {
    if (this._handleTauriEvent(event, handler)) {
      return this._unlistenLocal(event, handler);
    }
    return once(event, handler, { target: this._eventTarget });
  }

  async emit(event, payload) {
    if (localTauriEvents.includes(event)) {
      for (const handler of this.listeners[event] ?? []) {
        handler({ event, id: -1, payload });
      }
      return;
    }
    return emit(event, payload);
  }

  async emitTo(target, event, payload) {
    if (localTauriEvents.includes(event)) {
      return this.emit(event, payload);
    }
    return emitTo(target, event, payload);
  }

  async title() {
    return invoke('plugin:window|title', { label: this.label });
  }

  async setTitle(title) {
    this._title = String(title ?? '');
    if (typeof document !== 'undefined') {
      document.title = this._title;
    }
    return invoke('plugin:window|set_title', { label: this.label, title: this._title });
  }

  async show() {
    this._visible = true;
    return invoke('plugin:window|show', { label: this.label });
  }

  async hide() {
    this._visible = false;
    return invoke('plugin:window|hide', { label: this.label });
  }

  async close() {
    if (this._closeListeners && this._closeListeners.size > 0) {
      const prevented = await this._runCloseRequestedHandlers({
        event: TauriEvent.WINDOW_CLOSE_REQUESTED,
        windowLabel: this.label,
        payload: null,
      });
      if (prevented) {
        return null;
      }
      return this.destroy();
    }
    this._visible = false;
    return invoke('plugin:window|close', { label: this.label });
  }

  async destroy() {
    this._visible = false;
    windowRegistry.delete(this.label);
    return invoke('plugin:window|destroy', { label: this.label });
  }

  async _runCloseRequestedHandlers(ev) {
    if (ev?.payload && typeof ev.payload === 'object' && ev.payload.blocked === true) {
      return true;
    }
    let prevented = false;
    const closeEvent = {
      ...ev,
      preventDefault() {
        prevented = true;
      },
      isPreventDefault() {
        return prevented;
      },
    };
    const handlers = [...this._closeListeners];
    for (const fn of handlers) {
      await fn(closeEvent);
    }
    return prevented;
  }

  async minimize() {
    this._minimized = true;
    return invoke('plugin:window|minimize', { label: this.label });
  }

  async unminimize() {
    this._minimized = false;
    return invoke('plugin:window|unminimize', { label: this.label });
  }

  async maximize() {
    this._maximized = true;
    return invoke('plugin:window|maximize', { label: this.label });
  }

  async unmaximize() {
    this._maximized = false;
    return invoke('plugin:window|unmaximize', { label: this.label });
  }

  async toggleMaximize() {
    this._maximized = !this._maximized;
    return invoke('plugin:window|toggle_maximize', { label: this.label });
  }

  async isVisible() {
    return Boolean(await invoke('plugin:window|is_visible', { label: this.label }));
  }

  async isMinimized() {
    return Boolean(await invoke('plugin:window|is_minimized', { label: this.label }));
  }

  async isMaximized() {
    return Boolean(await invoke('plugin:window|is_maximized', { label: this.label }));
  }

  async isFullscreen() {
    return Boolean(await invoke('plugin:window|is_fullscreen', { label: this.label }));
  }

  async isFocused() {
    return Boolean(
      await invoke('plugin:window|is_focused', { label: this.label })
    );
  }

  async setFullscreen(fullscreen) {
    this._fullscreen = Boolean(fullscreen);
    return invoke('plugin:window|set_fullscreen', { label: this.label, fullscreen: this._fullscreen });
  }

  async setFocus() {
    this._focused = true;
    return invoke('plugin:window|set_focus', { label: this.label });
  }

  // Like @tauri-apps/api: the value is the tauri::Size / tauri::Position enum
  // ({ Logical: {...} } or { Physical: {...} }) and errors reject.
  async setSize(size) {
    return invoke('plugin:window|set_size', {
      label: this.label,
      value: size instanceof Size ? size : new Size(size),
    });
  }

  async setMinSize(size) {
    return invoke('plugin:window|set_min_size', {
      label: this.label,
      value: size instanceof Size ? size : size ? new Size(size) : null,
    });
  }

  async setPosition(position) {
    return invoke('plugin:window|set_position', {
      label: this.label,
      value: position instanceof Position ? position : new Position(position),
    });
  }

  async center() {
    return invoke('plugin:window|center', { label: this.label });
  }

  async outerPosition() {
    const win = getWindow();
    const res = await invoke('plugin:window|outer_position', { label: this.label });
    return toPhysicalPosition(res);
  }

  async innerPosition() {
    const win = getWindow();
    const res = await invoke('plugin:window|inner_position', { label: this.label });
    return toPhysicalPosition(res);
  }

  async outerSize() {
    const win = getWindow();
    const res = await invoke('plugin:window|outer_size', { label: this.label });
    return toPhysicalSize(res);
  }

  async innerSize() {
    const win = getWindow();
    const res = await invoke('plugin:window|inner_size', { label: this.label });
    return toPhysicalSize(res);
  }

  async scaleFactor() {
    const win = getWindow();
    return Number(
      await invoke('plugin:window|scale_factor', { label: this.label })
    );
  }

  async theme() {
    return invoke('plugin:window|theme', { label: this.label });
  }

  async setTheme(theme) {
    return invoke('plugin:window|set_theme', { label: this.label, theme: theme ?? null });
  }

  async setResizable(resizable) {
    return invoke('plugin:window|set_resizable', { label: this.label, resizable: Boolean(resizable) });
  }

  async setAlwaysOnTop(alwaysOnTop) {
    return invoke('plugin:window|set_always_on_top', { label: this.label, alwaysOnTop: Boolean(alwaysOnTop) });
  }

  async setDecorations(decorations) {
    return invoke('plugin:window|set_decorations', { label: this.label, decorations: Boolean(decorations) });
  }

  async isResizable() {
    return Boolean(await invoke('plugin:window|is_resizable', { label: this.label }));
  }

  async isDecorated() {
    return Boolean(await invoke('plugin:window|is_decorated', { label: this.label }));
  }

  async isAlwaysOnTop() {
    return Boolean(await invoke('plugin:window|is_always_on_top', { label: this.label }));
  }

  async isMaximizable() {
    return Boolean(await invoke('plugin:window|is_maximizable', { label: this.label }));
  }

  async isMinimizable() {
    return Boolean(await invoke('plugin:window|is_minimizable', { label: this.label }));
  }

  async isClosable() {
    return Boolean(await invoke('plugin:window|is_closable', { label: this.label }));
  }

  async setMaximizable(maximizable) {
    return invoke('plugin:window|set_maximizable', { label: this.label, value: Boolean(maximizable) });
  }

  async setMinimizable(minimizable) {
    return invoke('plugin:window|set_minimizable', { label: this.label, value: Boolean(minimizable) });
  }

  async setClosable(closable) {
    return invoke('plugin:window|set_closable', { label: this.label, value: Boolean(closable) });
  }

  async isEnabled() {
    return Boolean(await invoke('plugin:window|is_enabled', { label: this.label }));
  }

  async setEnabled(enabled) {
    return invoke('plugin:window|set_enabled', { label: this.label, value: Boolean(enabled) });
  }

  async setFocusable(focusable) {
    return invoke('plugin:window|set_focusable', { label: this.label, value: Boolean(focusable) });
  }

  async setAlwaysOnBottom(alwaysOnBottom) {
    return invoke('plugin:window|set_always_on_bottom', { label: this.label, value: Boolean(alwaysOnBottom) });
  }

  async setIgnoreCursorEvents(ignore) {
    return invoke('plugin:window|set_ignore_cursor_events', { label: this.label, value: Boolean(ignore) });
  }

  async setContentProtected(protected_) {
    return invoke('plugin:window|set_content_protected', { label: this.label, value: Boolean(protected_) });
  }

  async setSkipTaskbar(skip) {
    return invoke('plugin:window|set_skip_taskbar', { label: this.label, value: Boolean(skip) });
  }

  async setVisibleOnAllWorkspaces(visible) {
    return invoke('plugin:window|set_visible_on_all_workspaces', { label: this.label, value: Boolean(visible) });
  }

  async startDragging() {
    return invoke('plugin:window|start_dragging', { label: this.label });
  }

  async onMoved(handler) {
    return this.listen(TauriEvent.WINDOW_MOVED, handler);
  }

  async onResized(handler) {
    return this.listen(TauriEvent.WINDOW_RESIZED, handler);
  }

  async onCloseRequested(handler) {
    if (typeof handler !== 'function') {
      throw new TypeError('onCloseRequested(handler): handler must be a function');
    }
    const wasEmpty = this._closeListeners.size === 0;
    this._closeListeners.add(handler);

    if (wasEmpty) {
      this._closeDispatchUnlisten = await this.listen(TauriEvent.WINDOW_CLOSE_REQUESTED, async (ev) => {
        const prevented = await this._runCloseRequestedHandlers(ev);
        if (!prevented) {
          await this.destroy();
        }
      });
      try {
        await invoke('plugin:window|set_close_listener', {
          label: this.label,
          enabled: true,
        });
      } catch (err) {
        // Not armed natively: undo the registration and reject like upstream.
        this._closeListeners.delete(handler);
        this._closeDispatchUnlisten();
        this._closeDispatchUnlisten = null;
        throw err;
      }
    }

    let disposed = false;
    return () => {
      if (disposed) {
        return;
      }
      disposed = true;
      this._closeListeners.delete(handler);
      if (this._closeListeners.size === 0) {
        if (typeof this._closeDispatchUnlisten === 'function') {
          this._closeDispatchUnlisten();
          this._closeDispatchUnlisten = null;
        }
        // UnlistenFn is synchronous; report a failed disarm instead of
        // leaving an unhandled rejection.
        invoke('plugin:window|set_close_listener', {
          label: this.label,
          enabled: false,
        }).catch((err) => {
          console.error(`onCloseRequested unlisten: disarming the close listener of window "${this.label}" failed:`, err);
        });
      }
    };
  }

  async onFocusChanged(handler) {
    return combineUnlisten([
      this.listen(TauriEvent.WINDOW_FOCUS, (ev) => {
        handler({
          ...ev,
          payload: true,
        });
      }),
      this.listen(TauriEvent.WINDOW_BLUR, (ev) => {
        handler({
          ...ev,
          payload: false,
        });
      }),
    ]);
  }

  async onScaleChanged(handler) {
    return this.listen(TauriEvent.WINDOW_SCALE_FACTOR_CHANGED, handler);
  }

  async onDragDropEvent(handler) {
    return combineUnlisten([
      this.listen(TauriEvent.DRAG_ENTER, (ev) => handler(normalizeDragDropEvent('enter', ev))),
      this.listen(TauriEvent.DRAG_OVER, (ev) => handler(normalizeDragDropEvent('over', ev))),
      this.listen(TauriEvent.DRAG_DROP, (ev) => handler(normalizeDragDropEvent('drop', ev))),
      this.listen(TauriEvent.DRAG_LEAVE, (ev) => handler(normalizeDragDropEvent('leave', ev))),
    ]);
  }
}

export function getCurrentWindow() {
  return Window.getCurrent();
}

export async function getAllWindows() {
  return Window.getAll();
}

export async function cursorPosition() {
  const res = await invoke('plugin:window|cursor_position', {});
  return toPhysicalPosition(res);
}

function normalizeMonitor(raw) {
  if (!raw || typeof raw !== 'object') {
    return null;
  }
  const position = toPhysicalPosition(raw.position);
  const size = toPhysicalSize(raw.size);
  const workAreaRaw = raw.workArea && typeof raw.workArea === 'object' ? raw.workArea : {};
  const workArea = {
    position: toPhysicalPosition(workAreaRaw.position ?? raw.position),
    size: toPhysicalSize(workAreaRaw.size ?? raw.size),
  };
  return {
    name: raw.name ?? null,
    size,
    position,
    workArea,
    scaleFactor: Number(raw.scaleFactor ?? 1),
  };
}

export async function currentMonitor() {
  const res = await invoke('plugin:window|current_monitor', {
    label: getCurrentWindow().label,
  });
  return normalizeMonitor(res);
}

export async function primaryMonitor() {
  const res = await invoke('plugin:window|primary_monitor', {});
  return normalizeMonitor(res);
}

export async function availableMonitors() {
  const res = await invoke('plugin:window|available_monitors', {});
  if (!Array.isArray(res)) {
    return [];
  }
  return res.map(normalizeMonitor).filter((m) => m !== null);
}

export async function monitorFromPoint(x, y) {
  const res = await invoke('plugin:window|monitor_from_point', {
    x: Number(x),
    y: Number(y),
  });
  return normalizeMonitor(res);
}

// Enums of @tauri-apps/api/window (values as upstream; UserAttentionType is a
// numeric TypeScript enum and keeps its reverse mapping).
export const UserAttentionType = Object.freeze({ Critical: 1, Informational: 2, 1: 'Critical', 2: 'Informational' });
export const ProgressBarStatus = Object.freeze({
  None: 'none',
  Normal: 'normal',
  Indeterminate: 'indeterminate',
  Paused: 'paused',
  Error: 'error',
});
export const Effect = Object.freeze({
  AppearanceBased: 'appearanceBased',
  Light: 'light',
  Dark: 'dark',
  MediumLight: 'mediumLight',
  UltraDark: 'ultraDark',
  Titlebar: 'titlebar',
  Selection: 'selection',
  Menu: 'menu',
  Popover: 'popover',
  Sidebar: 'sidebar',
  HeaderView: 'headerView',
  Sheet: 'sheet',
  WindowBackground: 'windowBackground',
  HudWindow: 'hudWindow',
  FullScreenUI: 'fullScreenUI',
  Tooltip: 'tooltip',
  ContentBackground: 'contentBackground',
  UnderWindowBackground: 'underWindowBackground',
  UnderPageBackground: 'underPageBackground',
  LiquidGlassRegular: 'liquidGlassRegular',
  LiquidGlassClear: 'liquidGlassClear',
  Mica: 'mica',
  Blur: 'blur',
  Acrylic: 'acrylic',
  Tabbed: 'tabbed',
  TabbedDark: 'tabbedDark',
  TabbedLight: 'tabbedLight',
});
export const EffectState = Object.freeze({
  FollowsWindowActiveState: 'followsWindowActiveState',
  Active: 'active',
  Inactive: 'inactive',
});
