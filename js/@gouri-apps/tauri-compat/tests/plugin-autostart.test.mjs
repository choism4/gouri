import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { enable as enableAutostart, disable as disableAutostart, isEnabled as isAutostartEnabled } from '@gouri-apps/tauri-compat/plugin-autostart';
import { installMockWindow } from './helpers.mjs';

test('plugin-autostart invokes enable, disable, and is_enabled', async () => {
  const calls = [];
  let enabled = false;
  installMockWindow({
    async invoke(cmd) {
      calls.push(cmd);
      if (cmd === 'plugin:autostart|enable') enabled = true;
      if (cmd === 'plugin:autostart|disable') enabled = false;
      if (cmd === 'plugin:autostart|is_enabled') return enabled;
      return null;
    },
  });

  assert.equal(await isAutostartEnabled(), false);
  await enableAutostart();
  assert.equal(await isAutostartEnabled(), true);
  await disableAutostart();
  assert.equal(await isAutostartEnabled(), false);
  assert.deepEqual(calls, [
    'plugin:autostart|is_enabled',
    'plugin:autostart|enable',
    'plugin:autostart|is_enabled',
    'plugin:autostart|disable',
    'plugin:autostart|is_enabled',
  ]);
});
