import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import * as clipboardManager from '@gouri-apps/tauri-compat/plugin-clipboard-manager';
import { installMockWindow } from './helpers.mjs';

test('plugin-clipboard-manager clear and writeSecret invoke the upstream commands', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return null;
    },
  });
  await clipboardManager.clear();
  await clipboardManager.writeSecret('hunter2');
  assert.deepEqual(calls, [
    { cmd: 'plugin:clipboard-manager|clear', args: {} },
    { cmd: 'plugin:clipboard-manager|write_secret', args: { text: 'hunter2' } },
  ]);
});
