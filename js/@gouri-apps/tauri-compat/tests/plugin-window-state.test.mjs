import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { save } from '@gouri-apps/tauri-compat/plugin-dialog';
import { StateFlags, saveWindowState, restoreState, restoreStateCurrent, filename as windowStateFilename } from '@gouri-apps/tauri-compat/plugin-window-state';
import { installMockWindow } from './helpers.mjs';

test('plugin-window-state exports StateFlags and invokes save/restore/filename commands', async () => {
  assert.equal(StateFlags.SIZE, 1);
  assert.equal(StateFlags.POSITION, 2);
  assert.equal(StateFlags.MAXIMIZED, 4);
  assert.equal(StateFlags.VISIBLE, 8);
  assert.equal(StateFlags.DECORATED, 16);
  assert.equal(StateFlags.FULLSCREEN, 32);
  assert.equal(StateFlags.ALL, 63);

  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:window-state|filename') return '.window-state.json';
      return null;
    },
  });

  await saveWindowState(StateFlags.SIZE | StateFlags.POSITION);
  await restoreState('main', StateFlags.ALL);
  await restoreStateCurrent();
  assert.equal(await windowStateFilename(), '.window-state.json');

  assert.deepEqual(calls, [
    { cmd: 'plugin:window-state|save_window_state', args: { flags: 3 } },
    { cmd: 'plugin:window-state|restore_state', args: { label: 'main', flags: 63 } },
    { cmd: 'plugin:window-state|restore_state_current', args: { flags: 63 } },
    { cmd: 'plugin:window-state|filename', args: {} },
  ]);
});
