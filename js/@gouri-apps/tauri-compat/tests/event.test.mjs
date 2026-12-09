import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { listen, once, emit, emitTo, TauriEvent } from '@gouri-apps/tauri-compat/event';
import { download } from '@gouri-apps/tauri-compat/plugin-upload';
import { installMockWindow } from './helpers.mjs';

test('listen(), once(), and emit() deliver Tauri-shaped Event<T> objects over gouri:// CustomEvents', async () => {
  installMockWindow({});

  const received = [];
  const unlisten = await listen('download:progress', (ev) => {
    received.push(ev);
  });

  await emit('download:progress', { percent: 25 });
  await emit('download:progress', { percent: 100 });

  assert.equal(received.length, 2);
  assert.equal(received[0].event, 'download:progress');
  assert.equal(typeof received[0].id, 'number');
  assert.deepEqual(received[0].payload, { percent: 25 });
  assert.deepEqual(received[1].payload, { percent: 100 });

  unlisten();
  await emit('download:progress', { percent: 101 });
  assert.equal(received.length, 2);

  const onceEvents = [];
  await once('app:ready', (ev) => {
    onceEvents.push(ev);
  });

  await emit('app:ready', { ok: true });
  await emit('app:ready', { ok: false });
  assert.equal(onceEvents.length, 1);
  assert.equal(onceEvents[0].event, 'app:ready');
  assert.deepEqual(onceEvents[0].payload, { ok: true });
});

test('emit() and emitTo() delegate to __GOURI_INTERNALS__ when present', async () => {
  const emitted = [];
  const emittedTo = [];
  installMockWindow({
    async invoke() {
      return null;
    },
    async emit(event, payload) {
      emitted.push({ event, payload });
    },
    async emitTo(target, event, payload) {
      emittedTo.push({ target, event, payload });
    },
  });

  await emit('status:changed', { ready: true });
  await emitTo('settings', 'theme:updated', 'dark');

  assert.deepEqual(emitted, [{ event: 'status:changed', payload: { ready: true } }]);
  assert.deepEqual(emittedTo, [
    { target: 'settings', event: 'theme:updated', payload: 'dark' },
  ]);
});

test('TauriEvent exposes all standard Tauri v2 window and drag-drop event constants', async () => {
  assert.equal(TauriEvent.WINDOW_RESIZED, 'tauri://resize');
  assert.equal(TauriEvent.WINDOW_MOVED, 'tauri://move');
  assert.equal(TauriEvent.WINDOW_CLOSE_REQUESTED, 'tauri://close-requested');
  assert.equal(TauriEvent.WINDOW_DESTROYED, 'tauri://destroyed');
  assert.equal(TauriEvent.WINDOW_FOCUS, 'tauri://focus');
  assert.equal(TauriEvent.WINDOW_BLUR, 'tauri://blur');
  assert.equal(TauriEvent.WINDOW_SCALE_FACTOR_CHANGED, 'tauri://scale-change');
  assert.equal(TauriEvent.WINDOW_THEME_CHANGED, 'tauri://theme-changed');
  assert.equal(TauriEvent.DRAG_ENTER, 'tauri://drag-enter');
  assert.equal(TauriEvent.DRAG_OVER, 'tauri://drag-over');
  assert.equal(TauriEvent.DRAG_DROP, 'tauri://drag-drop');
  assert.equal(TauriEvent.DRAG_LEAVE, 'tauri://drag-leave');

  installMockWindow({});
  const seen = [];
  const unlisten = await listen(TauriEvent.WINDOW_FOCUS, (ev) => seen.push(ev.payload));
  await emit(TauriEvent.WINDOW_FOCUS, true);
  unlisten();
  assert.deepEqual(seen, [true]);
});
