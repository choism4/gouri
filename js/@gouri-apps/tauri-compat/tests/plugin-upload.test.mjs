import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke, Channel } from '@gouri-apps/tauri-compat/core';
import { message } from '@gouri-apps/tauri-compat/plugin-dialog';
import { upload, download, HttpMethod } from '@gouri-apps/tauri-compat/plugin-upload';
import { installMockWindow } from './helpers.mjs';

test('plugin-upload sends upstream args with a progress Channel and Map headers as an object', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args: JSON.parse(JSON.stringify(args)) });
      return cmd === 'plugin:upload|upload' ? 'done' : null;
    },
  });
  const seen = [];
  assert.equal(await upload('https://h.example/u', '/tmp/f', (p) => seen.push(p), new Map([['X-A', '1']]), HttpMethod.Put), 'done');
  await download('https://h.example/d', '/tmp/o', undefined, { 'X-B': '2' }, 'q=1');
  await upload('https://h.example/u', '/tmp/f');
  const [up, down, plain] = calls;
  assert.equal(up.cmd, 'plugin:upload|upload');
  assert.equal(typeof up.args.id, 'number');
  assert.match(up.args.onProgress, /^__CHANNEL__:\d+$/);
  assert.deepEqual({ ...up.args, id: 0, onProgress: '' }, { id: 0, url: 'https://h.example/u', filePath: '/tmp/f', headers: { 'X-A': '1' }, method: 'PUT', onProgress: '' });
  assert.equal(down.cmd, 'plugin:upload|download');
  assert.deepEqual({ ...down.args, id: 0, onProgress: '' }, { id: 0, url: 'https://h.example/d', filePath: '/tmp/o', headers: { 'X-B': '2' }, onProgress: '', body: 'q=1' });
  assert.deepEqual([plain.args.headers, plain.args.method], [{}, 'POST']);
  assert.deepEqual(HttpMethod, { Post: 'POST', Put: 'PUT', Patch: 'PATCH' });

  const cbId = Number(up.args.onProgress.split(':')[1]);
  const p = { progress: 3, progressTotal: 3, total: 3, transferSpeed: 0 };
  win[`__gouri_cb_${cbId}`]({ message: p, index: 0 });
  assert.deepEqual(seen, [p]);
});
