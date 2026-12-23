import { invoke } from './core.js';
import { listen } from './event.js';

function normalizeItemRef(item) {
  if (!item) {
    return item;
  }
  if (typeof item === 'object' && typeof item.rid === 'number' && typeof item.kind === 'string') {
    return [item.rid, item.kind];
  }
  return item;
}

function normalizeItemsArg(items) {
  if (Array.isArray(items)) {
    return items.map(normalizeItemRef);
  }
  return [normalizeItemRef(items)];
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

// Materializes inline option objects into native menu items (recursively for
// submenus) so inline `action` callbacks register listeners just like calling
// MenuItem.new / CheckMenuItem.new / IconMenuItem.new / Submenu.new directly.
// Matches upstream tauri src/menu/plugin.rs MenuItemPayloadKind order.
async function materializeMenuItem(item) {
  if (!item) {
    return item;
  }
  if (Array.isArray(item)) {
    return item;
  }
  if (isMenuItemInstance(item)) {
    return [item.rid, item.kind];
  }
  if (typeof item !== 'object') {
    return item;
  }
  let created;
  if ('item' in item && item.item !== undefined) {
    created = await PredefinedMenuItem.new(item);
  } else if ('checked' in item && item.checked !== undefined || item.kind === 'Check') {
    created = await CheckMenuItem.new(item);
  } else if ('icon' in item && item.icon !== undefined && !Array.isArray(item.items) && item.kind !== 'Submenu' || item.kind === 'Icon') {
    created = await IconMenuItem.new(item);
  } else if (Array.isArray(item.items) || item.kind === 'Submenu') {
    created = await Submenu.new(item);
  } else {
    created = await MenuItem.new(item);
  }
  return [created.rid, created.kind];
}

async function materializeItemsArg(items) {
  const list = Array.isArray(items) ? items : [items];
  const out = [];
  for (const item of list) {
    out.push(await materializeMenuItem(item));
  }
  return out;
}

async function attachActionListener(id, action) {
  if (typeof action !== 'function') {
    return;
  }
  try {
    await listen('tauri://menu-event', (ev) => {
      if (ev?.payload?.id === id) {
        action(id, ev.payload);
      }
    });
  } catch {
    // Event bridge may not be installed in minimal non-DOM environments.
  }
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
    const { action, ...rest } = options ?? {};
    const res = await invoke('plugin:menu|new', { kind: 'MenuItem', options: rest });
    const { rid, id } = extractTuple(res, rest.id ?? '');
    await attachActionListener(id, action);
    return new MenuItem(rid, id);
  }
}

export class CheckMenuItem extends BaseMenuItem {
  constructor(rid, id) {
    super(rid, id, 'Check');
  }

  static async new(options) {
    const { action, ...rest } = options ?? {};
    const res = await invoke('plugin:menu|new', { kind: 'Check', options: rest });
    const { rid, id } = extractTuple(res, rest.id ?? '');
    await attachActionListener(id, action);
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
    const { action, ...rest } = options ?? {};
    const res = await invoke('plugin:menu|new', { kind: 'Icon', options: rest });
    const { rid, id } = extractTuple(res, rest.id ?? '');
    await attachActionListener(id, action);
    return new IconMenuItem(rid, id);
  }
}

export class PredefinedMenuItem extends BaseMenuItem {
  constructor(rid, id) {
    super(rid, id, 'Predefined');
  }

  static async new(options) {
    const { action, ...rest } = options ?? {};
    const res = await invoke('plugin:menu|new', { kind: 'Predefined', options: rest });
    const { rid, id } = extractTuple(res, rest.id ?? '');
    await attachActionListener(id, action);
    return new PredefinedMenuItem(rid, id);
  }
}

export class Submenu extends BaseMenuItem {
  constructor(rid, id) {
    super(rid, id, 'Submenu');
  }

  static async new(options) {
    const { action, ...rest } = options ?? {};
    const opts = { ...rest };
    if (Array.isArray(opts.items)) {
      opts.items = await materializeItemsArg(opts.items);
    }
    const res = await invoke('plugin:menu|new', { kind: 'Submenu', options: opts });
    const { rid, id } = extractTuple(res, opts.id ?? '');
    await attachActionListener(id, action);
    return new Submenu(rid, id);
  }

  async append(items) {
    return invoke('plugin:menu|append', { rid: this.rid, kind: this.kind, items: await materializeItemsArg(items) });
  }

  async prepend(items) {
    return invoke('plugin:menu|prepend', { rid: this.rid, kind: this.kind, items: await materializeItemsArg(items) });
  }

  async insert(items, position) {
    return invoke('plugin:menu|insert', {
      rid: this.rid,
      kind: this.kind,
      items: await materializeItemsArg(items),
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
    const opts = { ...(options ?? {}) };
    if (Array.isArray(opts.items)) {
      opts.items = await materializeItemsArg(opts.items);
    }
    const res = await invoke('plugin:menu|new', { kind: 'Menu', options: opts });
    const { rid, id } = extractTuple(res, opts.id ?? '');
    return new Menu(rid, id);
  }

  static async default() {
    return Menu.new({ items: [] });
  }

  async append(items) {
    return invoke('plugin:menu|append', { rid: this.rid, kind: this.kind, items: await materializeItemsArg(items) });
  }

  async prepend(items) {
    return invoke('plugin:menu|prepend', { rid: this.rid, kind: this.kind, items: await materializeItemsArg(items) });
  }

  async insert(items, position) {
    return invoke('plugin:menu|insert', {
      rid: this.rid,
      kind: this.kind,
      items: await materializeItemsArg(items),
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
