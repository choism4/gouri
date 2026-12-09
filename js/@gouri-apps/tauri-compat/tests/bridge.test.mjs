import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';

import { isTauri } from '@gouri-apps/tauri-compat/core';
import { listen } from '@gouri-apps/tauri-compat/event';
import { message } from '@gouri-apps/tauri-compat/plugin-dialog';
import { sep, delimiter } from '@gouri-apps/tauri-compat/path';
import { repoRoot } from './helpers.mjs';

test('pkg/ipc/bridge.js exposes __TAURI_INTERNALS__ and includes windowLabel on every IPC message', async () => {
  const vm = await import('node:vm');
  // ipc.BridgeScript() = bridge.js + tauri_internals.js (OS name templated).
  const bridgeSrc =
    (await fs.readFile(path.join(repoRoot, 'pkg', 'ipc', 'bridge.js'), 'utf8')) +
    '\n' +
    (await fs.readFile(path.join(repoRoot, 'pkg', 'ipc', 'tauri_internals.js'), 'utf8')).replace(
      '__GOURI_TAURI_OS_NAME__',
      'linux'
    );
  const posted = [];
  const target = new EventTarget();
  const mockWin = {
    __GOURI_WINDOW_LABEL__: 'inspector',
    addEventListener: target.addEventListener.bind(target),
    removeEventListener: target.removeEventListener.bind(target),
    dispatchEvent: target.dispatchEvent.bind(target),
    webkit: {
      messageHandlers: {
        gouri: {
          postMessage(msg) {
            assert.equal(typeof msg, 'string');
            posted.push(JSON.parse(msg));
          },
        },
      },
    },
  };
  globalThis.window = mockWin;
  vm.runInNewContext(bridgeSrc, { window: mockWin, globalThis: mockWin, Map, Promise, Error, Object, String, encodeURIComponent, URLSearchParams });

  assert.equal('__TAURI_INTERNALS__' in mockWin, true);
  assert.equal(typeof mockWin.__TAURI_INTERNALS__.invoke, 'function');
  assert.equal(typeof mockWin.__TAURI_INTERNALS__.transformCallback, 'function');
  assert.equal(typeof mockWin.__TAURI_INTERNALS__.convertFileSrc, 'function');
  assert.equal(mockWin.__TAURI_INTERNALS__.metadata.currentWindow.label, 'inspector');
  assert.equal(mockWin.__TAURI_INTERNALS__.metadata.currentWebview.label, 'inspector');
  assert.equal(isTauri(), true);

  const p = mockWin.__TAURI_INTERNALS__.invoke('ping', { ok: true });
  assert.equal(posted.length, 1);
  assert.equal(posted[0].cmd, 'ping');
  assert.equal(posted[0].windowLabel, 'inspector');
  mockWin.__GOURI_INTERNALS__.resolve({ id: posted[0].id, ok: true, data: 'pong' });
  assert.equal(await p, 'pong');

  const cbResults = [];
  const cbId = mockWin.__TAURI_INTERNALS__.transformCallback((v) => cbResults.push(v), false);
  mockWin.__TAURI_INTERNALS__.runCallback(cbId, 42);
  assert.deepEqual(cbResults, [42]);
  assert.equal(mockWin.__TAURI_INTERNALS__.callbacks.has(cbId), true);
  mockWin.__TAURI_INTERNALS__.unregisterCallback(cbId);
  assert.equal(mockWin.__TAURI_INTERNALS__.callbacks.has(cbId), false);

  // Fields @tauri-apps/api and plugin guest-js read.
  assert.equal(mockWin.__TAURI_INTERNALS__.metadata.currentWebview.windowLabel, 'inspector');
  assert.deepEqual({ ...mockWin.__TAURI_INTERNALS__.plugins.path }, { sep: '/', delimiter: ':' });
  assert.equal(typeof mockWin.__TAURI_INTERNALS__.ipc, 'function');
  assert.equal(typeof mockWin.__TAURI_EVENT_PLUGIN_INTERNALS__.unregisterListener, 'function');
  assert.equal(mockWin.isTauri, true);

  // Rejections carry the raw command error (a string), like Tauri.
  const pErr = mockWin.__TAURI_INTERNALS__.invoke('boom', {});
  mockWin.__GOURI_INTERNALS__.resolve({ id: posted[posted.length - 1].id, ok: false, error: 'ERR_X: bad' });
  await assert.rejects(pErr, (e) => e === 'ERR_X: bad');

  // @tauri-apps/api event.listen(): plugin:event|listen with a callback id,
  // events delivered via runCallback as {event, id, payload}.
  const seen = [];
  const handlerId = mockWin.__TAURI_INTERNALS__.transformCallback((ev) => seen.push(ev));
  const postedBefore = posted.length;
  const eventId = await mockWin.__TAURI_INTERNALS__.invoke('plugin:event|listen', {
    event: 'sync',
    target: { kind: 'Any' },
    handler: handlerId,
  });
  assert.equal(posted.length, postedBefore);
  mockWin.dispatchEvent(new CustomEvent('gouri://sync', { detail: { n: 1 } }));
  assert.deepEqual(JSON.parse(JSON.stringify(seen)), [{ event: 'sync', id: eventId, payload: { n: 1 } }]);
  mockWin.__TAURI_EVENT_PLUGIN_INTERNALS__.unregisterListener('sync', eventId);
  await mockWin.__TAURI_INTERNALS__.invoke('plugin:event|unlisten', { event: 'sync', eventId });
  mockWin.dispatchEvent(new CustomEvent('gouri://sync', { detail: { n: 2 } }));
  assert.equal(seen.length, 1);
  assert.equal(mockWin.__TAURI_INTERNALS__.callbacks.has(handlerId), false);
  assert.equal(
    mockWin.__TAURI_INTERNALS__.convertFileSrc('/tmp/sample file.bin'),
    'asset://localhost/%2Ftmp%2Fsample%20file.bin'
  );

  // Pre-existing __TAURI_INTERNALS__ must not be overwritten.
  const sentinel = { custom: true };
  const customWin = { ...mockWin, __TAURI_INTERNALS__: sentinel };
  vm.runInNewContext(bridgeSrc, { window: customWin, globalThis: customWin, Map, Promise, Error, Object, String, encodeURIComponent, URLSearchParams });
  assert.equal(customWin.__TAURI_INTERNALS__, sentinel);
});
