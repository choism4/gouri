import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { register as registerShortcut, registerAll as registerAllShortcuts, unregister as unregisterShortcut, unregisterAll as unregisterAllShortcuts, isRegistered as isShortcutRegistered } from '@gouri-apps/tauri-compat/plugin-global-shortcut';
import { installMockWindow } from './helpers.mjs';

test('plugin-global-shortcut registers, dispatches tauri://global-shortcut events, and unregisters', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:global-shortcut|is_registered') return true;
      return null;
    },
  });

  const received = [];
  await registerShortcut('CommandOrControl+Shift+V', (ev) => received.push(ev));
  await registerAllShortcuts(['Alt+Space', 'Super+K'], (ev) => received.push(ev));
  assert.equal(await isShortcutRegistered('Alt+Space'), true);

  win.dispatchEvent(
    new CustomEvent('gouri://tauri://global-shortcut', {
      detail: { id: 1, shortcut: 'CommandOrControl+Shift+V', state: 'Pressed' },
    })
  );
  assert.equal(received.length, 1);
  assert.equal(received[0].state, 'Pressed');

  await unregisterShortcut('Alt+Space');
  await unregisterAllShortcuts();
  assert.deepEqual(
    calls.map((c) => c.cmd),
    [
      'plugin:global-shortcut|register',
      'plugin:global-shortcut|register_all',
      'plugin:global-shortcut|is_registered',
      'plugin:global-shortcut|unregister',
      'plugin:global-shortcut|unregister_all',
    ]
  );
});
