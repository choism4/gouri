import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { installMockWindow } from './helpers.mjs';

test('plugin-os returns injected __TAURI_OS_PLUGIN_INTERNALS__ and invokes locale/hostname commands', async () => {
  const osPlugin = await import('../plugin-os.js');
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:os|locale') return 'en-US';
      if (cmd === 'plugin:os|hostname') return 'gouri-host';
      return null;
    },
  });
  win.__TAURI_OS_PLUGIN_INTERNALS__ = {
    eol: '\n',
    os_type: 'macos',
    platform: 'macos',
    family: 'unix',
    version: '15.4',
    arch: 'aarch64',
    exe_extension: '',
  };

  assert.equal(osPlugin.platform(), 'macos');
  assert.equal(osPlugin.type(), 'macos');
  assert.equal(osPlugin.family(), 'unix');
  assert.equal(osPlugin.arch(), 'aarch64');
  assert.equal(osPlugin.version(), '15.4');
  assert.equal(osPlugin.eol(), '\n');
  assert.equal(osPlugin.exeExtension(), '');
  assert.equal(await osPlugin.locale(), 'en-US');
  assert.equal(await osPlugin.hostname(), 'gouri-host');
  assert.deepEqual(
    calls.map((c) => c.cmd),
    ['plugin:os|locale', 'plugin:os|hostname']
  );

  delete win.__TAURI_OS_PLUGIN_INTERNALS__;
  assert.equal(typeof osPlugin.platform(), 'string');
  assert.equal(typeof osPlugin.family(), 'string');
});
