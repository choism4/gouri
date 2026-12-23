import { Channel, invoke } from './core.js';

function normalizeItemRef(item) {
  if (!item) {
    return item;
  }
  if (typeof item === 'object' && typeof item.rid === 'number' && typeof item.kind === 'string') {
    return [item.rid, item.kind];
  }
  return item;
}

function extractTuple(res, fallbackId = '') {
  if (Array.isArray(res)) {
    return { rid: Number(res[0] ?? 0), id: String(res[1] ?? fallbackId) };
  }
  if (res && typeof res === 'object') {
    return { rid: Number(res.rid ?? 0), id: String(res.id ?? fallbackId) };
  }
  return { rid: 0, id: fallbackId };
}

function wrapReturnedItem(entry) {
  if (!entry) {
    return null;
  }
  const rid = Array.isArray(entry) ? Number(entry[0]) : Number(entry.rid);
  const id = Array.isArray(entry) ? String(entry[1]) : String(entry.id);
  const kind = Array.isArray(entry) ? String(entry[2]) : String(entry.kind);
  switch (kind) {
    case 'Submenu':
      return new Submenu(rid, id);
    case 'Check':
      return new CheckMenuItem(rid, id);
    case 'Icon':
      return new IconMenuItem(rid, id);
    case 'Predefined':
      return new PredefinedMenuItem(rid, id);
    default:
      return new MenuItem(rid, id);
  }
}

function isMenuItemInstance(item) {
  return Boolean(
    item &&
      typeof item === 'object' &&
      !Array.isArray(item) &&
      typeof item.rid === 'number' &&
      typeof item.kind === 'string'
  );
}

// Like transformImage of @tauri-apps/api/image: an Image goes as its resource id.
function transformImage(image) {
  return image && typeof image === 'object' && typeof image.rid === 'number' ? image.rid : image;
}

// The images of an item: its icon and that of the About dialog.
function prepareImages(options) {
  if (options.icon) {
    options.icon = transformImage(options.icon);
  }
  if (options.item && typeof options.item === 'object' && options.item.About?.icon) {
    options.item = {
      ...options.item,
      About: { ...options.item.About, icon: transformImage(options.item.About.icon) },
    };
  }
  return options;
}

// Like prepareItem and injectChannel of @tauri-apps/api/menu: an inline item goes
// to the backend inside the command that takes it, with a channel for its action.
function prepareItem(item) {
  if (!item || typeof item !== 'object' || Array.isArray(item)) {
    return item;
  }
  if (isMenuItemInstance(item)) {
    return [item.rid, item.kind];
  }
  const { action, ...options } = item;
  prepareImages(options);
  if (Array.isArray(options.items)) {
    options.items = options.items.map(prepareItem);
  } else if (action) {
    options.handler = new Channel(action);
  }
  return options;
}

function prepareItems(items) {
  return (Array.isArray(items) ? items : [items]).map(prepareItem);
}

// Like newMenu of @tauri-apps/api/menu.
async function newMenu(kind, opts) {
  const { action, ...options } = opts ?? {};
  prepareImages(options);
  if (Array.isArray(options.items)) {
    options.items = options.items.map(prepareItem);
  }
  const res = await invoke('plugin:menu|new', { kind, options, handler: new Channel(action) });
  return extractTuple(res, options.id ?? '');
}

class BaseMenuItem {
  constructor(rid, id, kind) {
    this.rid = rid;
    this.id = id;
    this.kind = kind;
  }

  async text() {
    return invoke('plugin:menu|text', { rid: this.rid, kind: this.kind });
  }

  async setText(text) {
    return invoke('plugin:menu|set_text', { rid: this.rid, kind: this.kind, text });
  }

  async isEnabled() {
    return Boolean(await invoke('plugin:menu|is_enabled', { rid: this.rid, kind: this.kind }));
  }

  async setEnabled(enabled) {
    return invoke('plugin:menu|set_enabled', { rid: this.rid, kind: this.kind, enabled: Boolean(enabled) });
  }
}

export class MenuItem extends BaseMenuItem {
  constructor(rid, id) {
    super(rid, id, 'MenuItem');
  }

  static async new(options) {
    const { rid, id } = await newMenu('MenuItem', options);
    return new MenuItem(rid, id);
  }
}

export class CheckMenuItem extends BaseMenuItem {
  constructor(rid, id) {
    super(rid, id, 'Check');
  }

  static async new(options) {
    const { rid, id } = await newMenu('Check', options);
    return new CheckMenuItem(rid, id);
  }

  async isChecked() {
    return Boolean(await invoke('plugin:menu|is_checked', { rid: this.rid, kind: this.kind }));
  }

  async setChecked(checked) {
    return invoke('plugin:menu|set_checked', { rid: this.rid, kind: this.kind, checked: Boolean(checked) });
  }
}

export class IconMenuItem extends BaseMenuItem {
  constructor(rid, id) {
    super(rid, id, 'Icon');
  }

  static async new(options) {
    const { rid, id } = await newMenu('Icon', options);
    return new IconMenuItem(rid, id);
  }
}

export class PredefinedMenuItem extends BaseMenuItem {
  constructor(rid, id) {
    super(rid, id, 'Predefined');
  }

  static async new(options) {
    const { rid, id } = await newMenu('Predefined', options);
    return new PredefinedMenuItem(rid, id);
  }
}

export class Submenu extends BaseMenuItem {
  constructor(rid, id) {
    super(rid, id, 'Submenu');
  }

  static async new(options) {
    const { rid, id } = await newMenu('Submenu', options);
    return new Submenu(rid, id);
  }

  async append(items) {
    return invoke('plugin:menu|append', { rid: this.rid, kind: this.kind, items: prepareItems(items) });
  }

  async prepend(items) {
    return invoke('plugin:menu|prepend', { rid: this.rid, kind: this.kind, items: prepareItems(items) });
  }

  async insert(items, position) {
    return invoke('plugin:menu|insert', {
      rid: this.rid,
      kind: this.kind,
      items: prepareItems(items),
      position,
    });
  }

  async remove(item) {
    return invoke('plugin:menu|remove', { rid: this.rid, kind: this.kind, item: normalizeItemRef(item) });
  }

  async removeAt(position) {
    const removed = await invoke('plugin:menu|remove_at', { rid: this.rid, kind: this.kind, position });
    return wrapReturnedItem(removed);
  }

  async items() {
    const list = await invoke('plugin:menu|items', { rid: this.rid, kind: this.kind });
    return Array.isArray(list) ? list.map(wrapReturnedItem).filter(Boolean) : [];
  }

  async get(id) {
    const found = await invoke('plugin:menu|get', { rid: this.rid, kind: this.kind, id });
    return wrapReturnedItem(found);
  }

  async popup(at, window) {
    return invoke('plugin:menu|popup', {
      rid: this.rid,
      kind: this.kind,
      ...(at ? { at } : {}),
      ...(window ? { window: typeof window === 'string' ? window : window.label } : {}),
    });
  }

  /** macOS only: makes this submenu NSApp's Window menu. No-op elsewhere. */
  async setAsWindowsMenuForNSApp() {
    return invoke('plugin:menu|set_as_windows_menu_for_nsapp', { rid: this.rid });
  }

  /** macOS only: makes this submenu NSApp's Help menu. No-op elsewhere. */
  async setAsHelpMenuForNSApp() {
    return invoke('plugin:menu|set_as_help_menu_for_nsapp', { rid: this.rid });
  }
}

export class Menu {
  constructor(rid, id) {
    this.rid = rid;
    this.id = id;
    this.kind = 'Menu';
  }

  static async new(options) {
    const { rid, id } = await newMenu('Menu', options);
    return new Menu(rid, id);
  }

  static async default() {
    return Menu.new({ items: [] });
  }

  async append(items) {
    return invoke('plugin:menu|append', { rid: this.rid, kind: this.kind, items: prepareItems(items) });
  }

  async prepend(items) {
    return invoke('plugin:menu|prepend', { rid: this.rid, kind: this.kind, items: prepareItems(items) });
  }

  async insert(items, position) {
    return invoke('plugin:menu|insert', {
      rid: this.rid,
      kind: this.kind,
      items: prepareItems(items),
      position,
    });
  }

  async remove(item) {
    return invoke('plugin:menu|remove', { rid: this.rid, kind: this.kind, item: normalizeItemRef(item) });
  }

  async removeAt(position) {
    const removed = await invoke('plugin:menu|remove_at', { rid: this.rid, kind: this.kind, position });
    return wrapReturnedItem(removed);
  }

  async items() {
    const list = await invoke('plugin:menu|items', { rid: this.rid, kind: this.kind });
    return Array.isArray(list) ? list.map(wrapReturnedItem).filter(Boolean) : [];
  }

  async get(id) {
    const found = await invoke('plugin:menu|get', { rid: this.rid, kind: this.kind, id });
    return wrapReturnedItem(found);
  }

  async popup(at, window) {
    return invoke('plugin:menu|popup', {
      rid: this.rid,
      kind: this.kind,
      ...(at ? { at } : {}),
      ...(window ? { window: typeof window === 'string' ? window : window.label } : {}),
    });
  }

  async setAsAppMenu() {
    return invoke('plugin:menu|set_as_app_menu', { rid: this.rid, kind: this.kind });
  }

  async setAsWindowMenu(window) {
    return invoke('plugin:menu|set_as_window_menu', {
      rid: this.rid,
      kind: this.kind,
      ...(window ? { window: typeof window === 'string' ? window : window.label } : {}),
    });
  }
}
