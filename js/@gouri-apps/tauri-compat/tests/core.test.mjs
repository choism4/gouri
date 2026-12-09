import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke, transformCallback, Channel, convertFileSrc, isTauri } from '@gouri-apps/tauri-compat/core';
import { once } from '@gouri-apps/tauri-compat/event';
import { message } from '@gouri-apps/tauri-compat/plugin-dialog';
import { installMockWindow } from './helpers.mjs';

test('invoke() throws deterministic error when __GOURI_INTERNALS__ is absent', async () => {
  installMockWindow(undefined);
  assert.equal(isTauri(), false);

  await assert.rejects(
    () => invoke('greet', { name: 'World' }),
    /window\.__GOURI_INTERNALS__\.invoke is not initialized/
  );
});

test('invoke() delegates to window.__GOURI_INTERNALS__.invoke on success and error', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'fail_cmd') {
        throw new Error('backend boom');
      }
      return { greeting: `hello ${args.name}` };
    },
  });

  assert.equal(isTauri(), true);

  const res = await invoke('greet', { name: 'Gouri' });
  assert.deepEqual(res, { greeting: 'hello Gouri' });
  assert.deepEqual(calls, [{ cmd: 'greet', args: { name: 'Gouri' } }]);

  await assert.rejects(() => invoke('fail_cmd', { x: 1 }), /backend boom/);
});

test('transformCallback() handles persistent and single-shot (once=true) callbacks', () => {
  const win = installMockWindow({});

  const persistentCalls = [];
  const persistentId = transformCallback((payload) => {
    persistentCalls.push(payload);
  });
  assert.equal(typeof persistentId, 'number');
  assert.equal(typeof win[`__gouri_cb_${persistentId}`], 'function');

  win[`__gouri_cb_${persistentId}`]({ step: 1 });
  win[`__gouri_cb_${persistentId}`]({ step: 2 });
  assert.deepEqual(persistentCalls, [{ step: 1 }, { step: 2 }]);
  assert.equal(typeof win[`__gouri_cb_${persistentId}`], 'function');

  const onceCalls = [];
  const onceId = transformCallback((payload) => {
    onceCalls.push(payload);
  }, true);
  assert.equal(typeof win[`__gouri_cb_${onceId}`], 'function');

  win[`__gouri_cb_${onceId}`]('first');
  assert.equal(win[`__gouri_cb_${onceId}`], undefined);
  assert.deepEqual(onceCalls, ['first']);
});

test('Channel and convertFileSrc match Tauri v2 conventions', () => {
  const win = installMockWindow({});
  const received = [];
  const channel = new Channel((msg) => received.push(msg));

  assert.equal(typeof channel.id, 'number');
  assert.equal(channel.toJSON(), `__CHANNEL__:${channel.id}`);

  // Tauri wire format: {message, index}; out-of-order messages are queued
  // and delivered in index order, and {end, index} unregisters the callback.
  const cb = win[`__gouri_cb_${channel.id}`];
  cb({ message: { progress: 100 }, index: 1 });
  assert.deepEqual(received, []);
  cb({ end: true, index: 2 });
  cb({ message: { progress: 50 }, index: 0 });
  assert.deepEqual(received, [{ progress: 50 }, { progress: 100 }]);
  assert.equal(win[`__gouri_cb_${channel.id}`], undefined);

  assert.equal(convertFileSrc('/Users/dev/my file.png'), 'asset://localhost/%2FUsers%2Fdev%2Fmy%20file.png');
  assert.equal(convertFileSrc('C:\\data\\logo.svg'), 'asset://localhost/C%3A%5Cdata%5Clogo.svg');
  assert.equal(convertFileSrc('settings.html', 'gouri'), 'gouri://localhost/settings.html');
});

test('convertFileSrc defers to the runtime internals when they provide it', () => {
  const win = installMockWindow({});
  const calls = [];
  win.__TAURI_INTERNALS__ = { ...(win.__TAURI_INTERNALS__ || {}) };
  win.__TAURI_INTERNALS__.convertFileSrc = (filePath, protocol) => {
    calls.push([filePath, protocol]);
    return 'http://127.0.0.1:1/token/clip.mp4';
  };
  assert.equal(convertFileSrc('/media/clip.mp4'), 'http://127.0.0.1:1/token/clip.mp4');
  assert.deepEqual(calls, [['/media/clip.mp4', 'asset']]);
});

test('convertFileSrc matches @tauri-apps/api core.js (asset protocol, encodeURIComponent)', () => {
  // Reference: tauri crates/tauri/scripts/core.js convertFileSrc. A fresh
  // window without runtime internals, so the compat fallback is what runs.
  installMockWindow();
  const tauri = (p, proto = 'asset') => `${proto}://localhost/${encodeURIComponent(p)}`;
  for (const p of ['icons/logo.svg', '/logos/brand.png', 'images\\nested\\hero.webp', '/tmp/allowed/media/sub dir/100% photo#1?.png', '']) {
    assert.equal(convertFileSrc(p), tauri(p));
    assert.equal(convertFileSrc(p, 'stream'), tauri(p, 'stream'));
  }
});
