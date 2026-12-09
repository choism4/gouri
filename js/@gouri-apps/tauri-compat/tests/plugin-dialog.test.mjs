import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { ask, message, confirm } from '@gouri-apps/tauri-compat/plugin-dialog';
import { installMockWindow } from './helpers.mjs';

test('plugin-dialog ask(), message(), and confirm() invoke plugin:dialog|* and support browser fallbacks', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:dialog|ask') return true;
      if (cmd === 'plugin:dialog|confirm') return false;
      if (cmd === 'plugin:dialog|message') return null;
      throw new Error(`unexpected cmd: ${cmd}`);
    },
  });

  assert.equal(await ask('Save changes?', { title: 'Confirm', kind: 'warning' }), true);
  await message('Saved!', 'Info');
  assert.equal(await confirm('Delete item?', 'Delete'), false);

  assert.deepEqual(calls, [
    { cmd: 'plugin:dialog|ask', args: { message: 'Save changes?', title: 'Confirm', kind: 'warning' } },
    { cmd: 'plugin:dialog|message', args: { message: 'Saved!', title: 'Info' } },
    { cmd: 'plugin:dialog|confirm', args: { message: 'Delete item?', title: 'Delete' } },
  ]);

  const win = installMockWindow(undefined);
  const alerts = [];
  win.confirm = (text) => text === 'Allow?';
  win.alert = (text) => alerts.push(text);
  assert.equal(await ask('Allow?'), true);
  assert.equal(await confirm('Deny?'), false);
  await message('Fallback alert');
  assert.deepEqual(alerts, ['Fallback alert']);
});
