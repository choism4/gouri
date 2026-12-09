import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { open } from '@gouri-apps/tauri-compat/plugin-dialog';
import { installMockWindow } from './helpers.mjs';

test('dpi, binary invoke headers, extended fs, runtimeDir, writeHtml, and notification onAction', async () => {
  const dpi = await import('../dpi.js');
  const fsMod = await import('../plugin-fs.js');
  const pathMod = await import('../path.js');
  const clipMod = await import('../plugin-clipboard.js');
  const notifMod = await import('../plugin-notification.js');

  const logical = new dpi.LogicalSize(400, 300);
  assert.equal(logical.type, 'Logical');
  const phys = logical.toPhysical(2);
  assert.equal(phys.width, 800);
  assert.equal(phys.height, 600);

  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args, options) {
      calls.push({ cmd, args, options });
      if (cmd === 'plugin:path|resolve_directory' && args?.directory === 22) return '/run/user/1000';
      if (cmd === 'plugin:fs|stat') return { isFile: true, isDirectory: false, isSymlink: false, size: 5, mtime: 1700000000000, atime: null, birthtime: null, readonly: false, mode: 0o644 };
      if (cmd === 'plugin:fs|open') return 42;
      if (cmd === 'plugin:fs|seek') return 2;
      if (cmd === 'plugin:fs|read') return { bytesBase64: Buffer.from('abc').toString('base64'), n: 3, eof: false };
      if (cmd === 'plugin:fs|readFile') return new Uint8Array([9, 8, 7]).buffer;
      if (cmd === 'bin_cmd') return new Uint8Array([1, 2]).buffer;
      return null;
    },
  });

  const rawBody = new Uint8Array([10, 20, 30]);
  const binRes = await invoke('bin_cmd', rawBody, { headers: { 'x-test': '1' } });
  assert.ok(binRes instanceof ArrayBuffer);
  assert.equal(calls[0].args, rawBody);
  assert.deepEqual(calls[0].options, { headers: { 'x-test': '1' } });

  assert.equal(await pathMod.runtimeDir(), '/run/user/1000');
  await clipMod.writeHtml('<b>hi</b>', 'hi');

  const st = await fsMod.stat('/tmp/a');
  assert.ok(st.mtime instanceof Date);
  assert.equal(st.mtime.getTime(), 1700000000000);
  const readBytes = await fsMod.readFile('/tmp/a');
  assert.deepEqual([...readBytes], [9, 8, 7]);
  await fsMod.writeFile('/tmp/a', new Uint8Array([1, 2, 3]));
  await fsMod.rename('/tmp/a', '/tmp/b');

  const fh = await fsMod.open('/tmp/b', { read: true });
  assert.equal(await fh.seek(2, fsMod.SeekMode.Start), 2);
  const buf = new Uint8Array(3);
  assert.equal(await fh.read(buf), 3);
  assert.equal(Buffer.from(buf).toString(), 'abc');
  await fh.close();

  const actions = [];
  const listener = await notifMod.onAction((ev) => actions.push(ev));
  win.dispatchEvent(new CustomEvent('gouri://plugin:notification|action', { detail: { actionId: 'tap', notification: { id: 9 } } }));
  await listener.unregister();
  assert.equal(actions.length, 1);
  assert.equal(actions[0].actionId, 'tap');
});
