import test from 'node:test';
import assert from 'node:assert/strict';

import { Window } from './window.js';
import { Webview } from './webview.js';
import { listen, emit, emitTo } from './event.js';
import { Menu, IconMenuItem } from './menu.js';
import { TrayIcon } from './tray.js';

function installMockWindow() {
  const listeners = new Map();
  const calls = [];
  const win = {
    addEventListener(name, fn) {
      if (!listeners.has(name)) listeners.set(name, new Set());
      listeners.get(name).add(fn);
    },
    removeEventListener(name, fn) {
      listeners.get(name)?.delete(fn);
    },
    dispatchEvent(ev) {
      for (const fn of listeners.get(ev.type) ?? []) {
        fn(ev);
      }
      return true;
    },
    __GOURI_INTERNALS__: {
      windowLabel: 'main',
      async invoke(cmd, args) {
        calls.push({ cmd, args });
        if (cmd === 'plugin:window|theme') return 'light';
        if (cmd === 'plugin:menu|new') {
          const rid = calls.length;
          const id = args?.options?.id ?? `auto-${rid}`;
          return [rid, id];
        }
        if (cmd === 'plugin:menu|remove_at') {
          return [42, 'first', 'MenuItem'];
        }
        if (cmd === 'plugin:tray|new') {
          return [7, 'parity-tray'];
        }
        return null;
      },
    },
  };
  globalThis.window = win;
  return { win, calls };
}

test('M01/W01: window.theme() matches recorded Tauri 2.12.7 "light"', async () => {
  const { calls } = installMockWindow();
  const w = new Window('main');
  assert.equal(await w.theme(), 'light');
  assert.deepEqual(calls[0], { cmd: 'plugin:window|theme', args: { label: 'main' } });
});

test('M02/W02: void commands resolve to null, matching maximize.tauri.1.json', async () => {
  installMockWindow();
  const w = new Window('main');
  const wv = new Webview(w, 'main');
  const t = new TrayIcon(7, 'parity-tray');
  const m = new Menu(1, 'm');

  assert.strictEqual(await w.toggleMaximize(), null);
  assert.strictEqual(await w.minimize(), null);
  assert.strictEqual(await w.setTitle('Parity'), null);
  assert.strictEqual(await w.setFullscreen(true), null);
  assert.strictEqual(await w.hide(), null);
  assert.strictEqual(await w.close(), null);
  assert.strictEqual(await wv.setZoom(1.25), null);
  assert.strictEqual(await m.setAsAppMenu(), null);
  assert.strictEqual(await t.setTooltip('hi'), null);
  assert.strictEqual(await emit('custom', { a: 1 }), null);
  assert.strictEqual(await emitTo('main', 'custom', { a: 1 }), null);
});

test('M03/W03 & M05/W05: focus, blur, and destroyed deliver null payload', async () => {
  const { win } = installMockWindow();
  const seen = {};
  for (const name of ['tauri://focus', 'tauri://blur', 'tauri://destroyed']) {
    await listen(name, (ev) => {
      seen[name] = ev.payload;
    });
  }
  win.dispatchEvent(new CustomEvent('gouri://tauri://focus', { detail: true }));
  win.dispatchEvent(new CustomEvent('gouri://tauri://blur', { detail: false }));
  win.dispatchEvent(new CustomEvent('gouri://tauri://destroyed', { detail: { label: 'second' } }));

  assert.strictEqual(seen['tauri://focus'], null);
  assert.strictEqual(seen['tauri://blur'], null);
  assert.strictEqual(seen['tauri://destroyed'], null);
});

test('M09/W09: Menu.new() wires inline action callbacks recursively across item kinds', async () => {
  const { win, calls } = installMockWindow();
  const clicked = [];
  const menu = await Menu.new({
    items: [
      { id: 'first', text: 'First item', action: (id) => clicked.push(id) },
      { id: 'chk', text: 'Check', checked: true, action: (id) => clicked.push(id) },
      { id: 'ico', text: 'Icon', icon: 'Add', action: (id) => clicked.push(id) },
      {
        id: 'sub',
        text: 'Sub',
        items: [
          { id: 'nested', text: 'Nested', action: (id) => clicked.push(id) },
          { item: 'Separator' },
        ],
      },
      { item: 'About', id: 'about', action: (id) => clicked.push(id) },
    ],
  });
  assert.ok(menu instanceof Menu);
  for (const id of ['first', 'chk', 'ico', 'nested', 'about']) {
    win.dispatchEvent(new CustomEvent('gouri://tauri://menu-event', { detail: { id } }));
  }
  assert.deepEqual(clicked, ['first', 'chk', 'ico', 'nested', 'about']);

  const removed = await menu.removeAt(0);
  assert.equal(removed.id, 'first');
  const removeAtCall = calls.find((c) => c.cmd === 'plugin:menu|remove_at');
  assert.ok(removeAtCall, 'removeAt must invoke plugin:menu|remove_at');

  const ic = await IconMenuItem.new({ id: 'ic2', text: 'Icon 2' });
  assert.equal(ic.kind, 'Icon');
});
