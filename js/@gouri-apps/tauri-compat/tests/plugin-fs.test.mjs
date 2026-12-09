import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';

import { invoke, Channel } from '@gouri-apps/tauri-compat/core';
import { message } from '@gouri-apps/tauri-compat/plugin-dialog';
import { remove, watch, watchImmediate } from '@gouri-apps/tauri-compat/plugin-fs';
import { installMockWindow } from './helpers.mjs';

test('plugin-fs watch and watchImmediate deliver channel + fallback events and unwatch cleanly', async () => {
  const calls = [];
  let nextId = 10;
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:fs|watch' || cmd === 'plugin:fs|watch_immediate') {
        return ++nextId;
      }
      return null;
    },
  });

  const received = [];
  const unwatch = await watch('/tmp/project', (ev) => received.push(ev), {
    recursive: true,
    delayMs: 120,
  });

  assert.equal(calls[0].cmd, 'plugin:fs|watch');
  assert.deepEqual(calls[0].args.paths, ['/tmp/project']);
  assert.equal(calls[0].args.options.recursive, true);
  assert.equal(calls[0].args.options.delayMs, 120);
  const chan = calls[0].args.onEvent;
  assert.ok(chan instanceof Channel);
  assert.match(chan.toJSON(), /^__CHANNEL__:\d+$/);

  // Simulate ipc.Channel callback delivery.
  win[`__gouri_cb_${chan.id}`]({
    message: {
      id: 11,
      type: { create: { kind: 'file' } },
      paths: ['/tmp/project/a.txt'],
    },
    index: 0,
  });
  assert.equal(received.length, 1);
  assert.deepEqual(received[0].paths, ['/tmp/project/a.txt']);

  // Simulate fallback fs://watch-event delivery.
  win.dispatchEvent(
    new CustomEvent('gouri://fs://watch-event', {
      detail: {
        id: 11,
        type: { modify: { kind: 'data' } },
        paths: ['/tmp/project/a.txt'],
      },
    })
  );
  assert.equal(received.length, 2);

  await unwatch();
  assert.equal(calls[1].cmd, 'plugin:fs|unwatch');
  assert.deepEqual(calls[1].args, { id: 11 });

  // Events after unwatch must be ignored.
  win[`__gouri_cb_${chan.id}`]({
    message: {
      id: 11,
      type: { remove: { kind: 'file' } },
      paths: ['/tmp/project/a.txt'],
    },
    index: 1,
  });
  assert.equal(received.length, 2);

  const immEvents = [];
  const unwatchImm = await watchImmediate(['/tmp/one', '/tmp/two'], (ev) => immEvents.push(ev), {
    recursive: false,
  });
  assert.equal(calls[2].cmd, 'plugin:fs|watch_immediate');
  assert.deepEqual(calls[2].args.paths, ['/tmp/one', '/tmp/two']);
  await unwatchImm();
  assert.equal(calls[3].cmd, 'plugin:fs|unwatch');
  assert.deepEqual(calls[3].args, { id: 12 });
});
