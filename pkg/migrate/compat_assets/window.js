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

async function tryWindowInvoke(cmd, args, fallback) {
  try {
    return await invoke(cmd, args);
  } catch {
    return typeof fallback === 'function' ? fallback() : fallback;
  }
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

export class Window {
  constructor(label, options = {}) {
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

  static async getByLabel(label) {
    try {
      const exists = await invoke('plugin:window|exists', { label });
      if (!exists) {
        windowRegistry.delete(label);
        return null;
      }
      return windowRegistry.get(label) ?? new Window(label);
    } catch {
      if (windowRegistry.has(label)) {
        return windowRegistry.get(label);
      }
      return label === currentLabel() ? Window.getCurrent() : null;
    }
  }

  static async getAll() {
    const res = await tryWindowInvoke('plugin:window|list', {}, null);
    if (Array.isArray(res) && res.length > 0) {
      return res.map((entry) => {
        const label = typeof entry === 'string' ? entry : entry?.label;
        if (!label) return Window.getCurrent();
        return windowRegistry.get(label) ?? new Window(label);
      });
    }
    return [Window.getCurrent()];
  }

  async listen(event, handler) {
    return listen(event, handler, { target: { kind: 'Window', label: this.label } });
  }

  async once(event, handler) {
    return once(event, handler, { target: { kind: 'Window', label: this.label } });
  }

  async emit(event, payload) {
    return emit(event, payload);
  }

  async emitTo(target, event, payload) {
    return emitTo(target, event, payload);
  }

  async title() {
    return tryWindowInvoke('plugin:window|title', { label: this.label }, () => {
      if (typeof document !== 'undefined' && document.title) {
        return document.title;
      }
      return this._title;
    });
  }

  async setTitle(title) {
    this._title = String(title ?? '');
    if (typeof document !== 'undefined') {
      document.title = this._title;
    }
    await tryWindowInvoke('plugin:window|set_title', { label: this.label, title: this._title });
  }

  async show() {
    this._visible = true;
    await tryWindowInvoke('plugin:window|show', { label: this.label });
  }

  async hide() {
    this._visible = false;
    await tryWindowInvoke('plugin:window|hide', { label: this.label });
  }

  async close() {
    if (this._closeListeners && this._closeListeners.size > 0) {
      const prevented = await this._runCloseRequestedHandlers({
        event: TauriEvent.WINDOW_CLOSE_REQUESTED,
        windowLabel: this.label,
        payload: null,
      });
      if (prevented) {
        return;
      }
      await this.destroy();
      return;
    }
    this._visible = false;
    await tryWindowInvoke('plugin:window|close', { label: this.label });
  }

  async destroy() {
    this._visible = false;
    windowRegistry.delete(this.label);
    await tryWindowInvoke('plugin:window|destroy', { label: this.label });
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
    await tryWindowInvoke('plugin:window|minimize', { label: this.label });
  }

  async unminimize() {
    this._minimized = false;
    await tryWindowInvoke('plugin:window|unminimize', { label: this.label });
  }

  async maximize() {
    this._maximized = true;
    await tryWindowInvoke('plugin:window|maximize', { label: this.label });
  }

  async unmaximize() {
    this._maximized = false;
    await tryWindowInvoke('plugin:window|unmaximize', { label: this.label });
  }

  async toggleMaximize() {
    this._maximized = !this._maximized;
    await tryWindowInvoke('plugin:window|toggle_maximize', { label: this.label });
  }

  async isVisible() {
    return Boolean(await tryWindowInvoke('plugin:window|is_visible', { label: this.label }, () => this._visible));
  }

  async isMinimized() {
    return Boolean(await tryWindowInvoke('plugin:window|is_minimized', { label: this.label }, () => this._minimized));
  }

  async isMaximized() {
    return Boolean(await tryWindowInvoke('plugin:window|is_maximized', { label: this.label }, () => this._maximized));
  }

  async isFullscreen() {
    return Boolean(await tryWindowInvoke('plugin:window|is_fullscreen', { label: this.label }, () => this._fullscreen));
  }

  async isFocused() {
    return Boolean(
      await tryWindowInvoke('plugin:window|is_focused', { label: this.label }, () => {
        if (typeof document !== 'undefined' && typeof document.hasFocus === 'function') {
          return document.hasFocus();
        }
        return this._focused;
      })
    );
  }

  async setFullscreen(fullscreen) {
    this._fullscreen = Boolean(fullscreen);
    await tryWindowInvoke('plugin:window|set_fullscreen', { label: this.label, fullscreen: this._fullscreen });
  }

  async setFocus() {
    this._focused = true;
    await tryWindowInvoke('plugin:window|set_focus', { label: this.label }, () => {
      const win = getWindow();
      if (win && typeof win.focus === 'function') {
        win.focus();
      }
    });
  }

  // Like @tauri-apps/api: the value is the tauri::Size / tauri::Position enum
  // ({ Logical: {...} } or { Physical: {...} }) and errors reject.
  async setSize(size) {
    await invoke('plugin:window|set_size', {
      label: this.label,
      value: size instanceof Size ? size : new Size(size),
    });
  }

  async setMinSize(size) {
    await invoke('plugin:window|set_min_size', {
      label: this.label,
      value: size instanceof Size ? size : size ? new Size(size) : null,
    });
  }

  async setPosition(position) {
    await invoke('plugin:window|set_position', {
      label: this.label,
      value: position instanceof Position ? position : new Position(position),
    });
  }

  async center() {
    await tryWindowInvoke('plugin:window|center', { label: this.label });
  }

  async outerPosition() {
    const win = getWindow();
    const res = await tryWindowInvoke('plugin:window|outer_position', { label: this.label }, () => ({
      x: win?.screenX || 0,
      y: win?.screenY || 0,
    }));
    return toPhysicalPosition(res);
  }

  async innerPosition() {
    const win = getWindow();
    const res = await tryWindowInvoke('plugin:window|inner_position', { label: this.label }, () => ({
      x: win?.screenX || 0,
      y: win?.screenY || 0,
    }));
    return toPhysicalPosition(res);
  }

  async outerSize() {
    const win = getWindow();
    const res = await tryWindowInvoke('plugin:window|outer_size', { label: this.label }, () => ({
      width: win?.outerWidth || win?.innerWidth || 1280,
      height: win?.outerHeight || win?.innerHeight || 800,
    }));
    return toPhysicalSize(res);
  }

  async innerSize() {
    const win = getWindow();
    const res = await tryWindowInvoke('plugin:window|inner_size', { label: this.label }, () => ({
      width: win?.innerWidth || win?.outerWidth || 1280,
      height: win?.innerHeight || win?.outerHeight || 800,
    }));
    return toPhysicalSize(res);
  }

  async scaleFactor() {
    const win = getWindow();
    return Number(
      await tryWindowInvoke('plugin:window|scale_factor', { label: this.label }, () => win?.devicePixelRatio || 1)
    );
  }

  async setTheme(theme) {
    await tryWindowInvoke('plugin:window|set_theme', { label: this.label, theme: theme ?? null });
  }

  async setResizable(resizable) {
    await tryWindowInvoke('plugin:window|set_resizable', { label: this.label, resizable: Boolean(resizable) });
  }

  async setAlwaysOnTop(alwaysOnTop) {
    await tryWindowInvoke('plugin:window|set_always_on_top', { label: this.label, alwaysOnTop: Boolean(alwaysOnTop) });
  }

  async setDecorations(decorations) {
    await tryWindowInvoke('plugin:window|set_decorations', { label: this.label, decorations: Boolean(decorations) });
  }

  async startDragging() {
    await tryWindowInvoke('plugin:window|start_dragging', { label: this.label });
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
      await tryWindowInvoke('plugin:window|set_close_listener', {
        label: this.label,
        enabled: true,
      });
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
        void tryWindowInvoke('plugin:window|set_close_listener', {
          label: this.label,
          enabled: false,
        });
      }
    };
  }

  async onFocusChanged(handler) {
    return combineUnlisten([
      this.listen(TauriEvent.WINDOW_FOCUS, (ev) => {
        handler({
          ...ev,
          payload: typeof ev.payload === 'boolean' ? ev.payload : true,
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
  const res = await tryWindowInvoke('plugin:window|cursor_position', {}, { x: 0, y: 0 });
  return toPhysicalPosition(res);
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
