import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { message } from '@gouri-apps/tauri-compat/plugin-dialog';
import { installMockWindow } from './helpers.mjs';

test('plugin-log and webview.setZoom compat parity', async () => {
  const logMod = await import('../plugin-log.js');
  const webviewMod = await import('../webview.js');

  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return null;
    },
  });

  await logMod.info('hello info', { file: 'frontend' });
  await logMod.error('hello err', { file: 'frontend', line: 7 });
  await webviewMod.getCurrentWebview().setZoom(1.25);

  assert.equal(calls.length, 3);
  assert.equal(calls[0].cmd, 'plugin:log|log');
  assert.equal(calls[0].args.level, logMod.LogLevel.Info);
  assert.equal(calls[0].args.message, 'hello info');
  assert.equal(calls[0].args.file, 'frontend');
  assert.equal(calls[1].cmd, 'plugin:log|log');
  assert.equal(calls[1].args.level, logMod.LogLevel.Error);
  assert.equal(calls[1].args.line, 7);
  assert.equal(calls[2].cmd, 'plugin:webview|set_webview_zoom');
  assert.equal(calls[2].args.value, 1.25);

  const received = [];
  const unlisten = await logMod.attachLogger((rec) => received.push(rec));
  win.dispatchEvent(new CustomEvent('gouri://log://log', { detail: { level: logMod.LogLevel.Warn, message: 'warn msg' } }));
  unlisten();
  assert.equal(received.length, 1);
  assert.equal(received[0].message, 'warn msg');
});
