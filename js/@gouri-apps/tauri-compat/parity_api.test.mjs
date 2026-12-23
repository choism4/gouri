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
  // emit and emitTo of @tauri-apps/api drop the answer.
  assert.strictEqual(await emit('custom', { a: 1 }), undefined);
  assert.strictEqual(await emitTo('main', 'custom', { a: 1 }), undefined);
});

// What the system sends is null where it is made; a payload that is not null is one an
// application sent and must arrive as it is.
test('listen hands out payloads as they are', async () => {
  const { win } = installMockWindow();
  const seen = [];
  await listen('tauri://focus', (ev) => seen.push(ev.payload));
  win.dispatchEvent(new CustomEvent('gouri://tauri://focus', { detail: null }));
  win.dispatchEvent(new CustomEvent('gouri://tauri://focus', { detail: { value: 7 } }));
  assert.deepEqual(seen, [null, { value: 7 }]);
});

test('M09/W09: Menu.new() sends inline items in one command, with a channel per action', async () => {
  const { calls } = installMockWindow();
  const action = () => {};
  const menu = await Menu.new({
    items: [
      { id: 'first', text: 'First item', action },
      { id: 'chk', text: 'Check', checked: true, action },
      { id: 'sub', text: 'Sub', items: [{ id: 'nested', text: 'Nested', action }, { item: 'Separator' }] },
    ],
  });
  assert.ok(menu instanceof Menu);
  assert.deepEqual(calls.map((c) => c.cmd), ['plugin:menu|new']);
  const { options, handler } = JSON.parse(JSON.stringify(calls[0].args));
  const [first, chk, sub] = options.items;
  const channels = [handler, first.handler, chk.handler, sub.items[0].handler];
  for (const c of channels) assert.match(c, /^__CHANNEL__:\d+$/);
  assert.equal(new Set(channels).size, 4);
  assert.equal(sub.handler, undefined);
  assert.equal(first.action, undefined);

  const removed = await menu.removeAt(0);
  assert.equal(removed.id, 'first');
  const removeAtCall = calls.find((c) => c.cmd === 'plugin:menu|remove_at');
  assert.ok(removeAtCall, 'removeAt must invoke plugin:menu|remove_at');

  const ic = await IconMenuItem.new({ id: 'ic2', text: 'Icon 2' });
  assert.equal(ic.kind, 'Icon');
});
