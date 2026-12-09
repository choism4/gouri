import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { installMockWindow } from './helpers.mjs';

test('plugin-opener openUrl, openPath, and revealItemInDir invoke plugin:opener|* commands', async () => {
  const openerMod = await import('@gouri-apps/tauri-compat/plugin-opener');
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return null;
    },
  });

  await openerMod.openUrl('https://gouri.dev', 'Safari');
  await openerMod.openPath('/tmp/report.pdf', 'Preview');
  await openerMod.revealItemInDir('/tmp/report.pdf');
  await openerMod.revealItemInDir(['/tmp/a.txt', '/tmp/b.txt']);

  assert.deepEqual(calls, [
    { cmd: 'plugin:opener|open_url', args: { url: 'https://gouri.dev', openWith: 'Safari' } },
    { cmd: 'plugin:opener|open_path', args: { path: '/tmp/report.pdf', openWith: 'Preview' } },
    { cmd: 'plugin:opener|reveal_item_in_dir', args: { path: '/tmp/report.pdf' } },
    { cmd: 'plugin:opener|reveal_item_in_dir', args: { paths: ['/tmp/a.txt', '/tmp/b.txt'] } },
  ]);
});
