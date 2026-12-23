import { invoke } from './core.js';
import { _listenDom } from './event.js';

function normalizeIconPayload(icon) {
  if (icon == null) {
    return null;
  }
  if (icon instanceof Uint8Array) {
    return Array.from(icon);
  }
  if (ArrayBuffer.isView(icon)) {
    return Array.from(new Uint8Array(icon.buffer, icon.byteOffset, icon.byteLength));
  }
  if (icon instanceof ArrayBuffer) {
    return Array.from(new Uint8Array(icon));
  }
  return icon;
}

function normalizeMenuPayload(menu) {
  if (menu == null) {
    return null;
  }
  if (typeof menu === 'object' && typeof menu.rid === 'number') {
    return [menu.rid, menu.kind ?? 'Menu'];
  }
  return menu;
}

export class TrayIcon {
  constructor(rid, id) {
    this.rid = rid;
    this.id = id;
    this._unlisten = null;
  }

  static async new(options = {}) {
    const { action, ...rest } = options ?? {};
    const payload = {
      ...rest,
      ...(rest.icon !== undefined ? { icon: normalizeIconPayload(rest.icon) } : {}),
      ...(rest.menu !== undefined ? { menu: normalizeMenuPayload(rest.menu) } : {}),
    };
    const res = await invoke('plugin:tray|new', { options: payload });
    const rid = Array.isArray(res) ? Number(res[0] ?? 0) : Number(res?.rid ?? 0);
    const id = Array.isArray(res) ? String(res[1] ?? rest.id ?? '') : String(res?.id ?? rest.id ?? '');
    const instance = new TrayIcon(rid, id);
    if (typeof action === 'function') {
      try {
        instance._unlisten = await _listenDom('tauri://tray-event', (ev) => {
          if (ev?.payload?.id === id) {
            action(ev.payload);
          }
        });
      } catch {
        // Ignore if DOM event bridge is unavailable.
      }
    }
    return instance;
  }

  static async getById(id) {
    const rid = await invoke('plugin:tray|get_by_id', { id });
    if (rid === null || rid === undefined) {
      return null;
    }
    return new TrayIcon(Number(rid), id);
  }

  static async removeById(id) {
    return invoke('plugin:tray|remove_by_id', { id });
  }

  async setIcon(icon) {
    return invoke('plugin:tray|set_icon', {
      rid: this.rid,
      id: this.id,
      icon: normalizeIconPayload(icon),
    });
  }

  async setTooltip(tooltip) {
    return invoke('plugin:tray|set_tooltip', {
      rid: this.rid,
      id: this.id,
      tooltip: tooltip ?? '',
    });
  }

  async setTitle(title) {
    return invoke('plugin:tray|set_title', {
      rid: this.rid,
      id: this.id,
      title: title ?? '',
    });
  }

  async setMenu(menu) {
    return invoke('plugin:tray|set_menu', {
      rid: this.rid,
      id: this.id,
      menu: normalizeMenuPayload(menu),
    });
  }

  async setVisible(visible) {
    return invoke('plugin:tray|set_visible', {
      rid: this.rid,
      id: this.id,
      visible: Boolean(visible),
    });
  }

  async setIconAsTemplate(asTemplate) {
    return invoke('plugin:tray|set_icon_as_template', {
      rid: this.rid,
      id: this.id,
      asTemplate: Boolean(asTemplate),
    });
  }

  async setShowMenuOnLeftClick(onLeft) {
    return invoke('plugin:tray|set_show_menu_on_left_click', {
      rid: this.rid,
      id: this.id,
      onLeft: Boolean(onLeft),
    });
  }

  async setMenuOnLeftClick(onLeft) {
    return this.setShowMenuOnLeftClick(onLeft);
  }

  async close() {
    if (typeof this._unlisten === 'function') {
      this._unlisten();
      this._unlisten = null;
    }
    return TrayIcon.removeById(this.id);
  }
}
