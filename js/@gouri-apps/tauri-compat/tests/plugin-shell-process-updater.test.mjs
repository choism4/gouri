import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { open } from '@gouri-apps/tauri-compat/plugin-dialog';
import { open as shellOpen, Command } from '@gouri-apps/tauri-compat/plugin-shell';
import { relaunch, exit } from '@gouri-apps/tauri-compat/plugin-process';
import { check as checkUpdate, Update } from '@gouri-apps/tauri-compat/plugin-updater';
import { download } from '@gouri-apps/tauri-compat/plugin-upload';
import { installMockWindow } from './helpers.mjs';

test('plugin-shell, plugin-process, and plugin-updater invoke expected IPC commands and handle missing updater gracefully', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      switch (cmd) {
        case 'plugin:shell|open':
        case 'plugin:process|relaunch':
        case 'plugin:process|exit':
          return null;
        case 'plugin:shell|execute':
          return { code: 0, signal: null, stdout: 'ok\n', stderr: '' };
        case 'plugin:shell|spawn':
          return 1234;
        case 'plugin:updater|check':
          return { version: '1.2.3', currentVersion: '1.2.0', body: 'Fixes' };
        case 'plugin:updater|download_and_install':
          return null;
        default:
          throw new Error(`unexpected cmd: ${cmd}`);
      }
    },
  });

  await shellOpen('https://gouri.dev');
  await shellOpen('/tmp/file.txt', 'TextEdit');
  const execRes = await Command.create('echo', ['ok']).execute();
  assert.equal(execRes.code, 0);
  const child = await Command.create('cat').spawn();
  assert.equal(child.pid, 1234);

  await relaunch();
  await exit(2);

  const update = await checkUpdate({ timeout: 5000 });
  assert.ok(update instanceof Update);
  assert.equal(update.version, '1.2.3');
  const events = [];
  await update.downloadAndInstall((ev) => events.push(ev.event));
  assert.deepEqual(events, ['Started', 'Finished']);

  assert.deepEqual(calls, [
    { cmd: 'plugin:shell|open', args: { path: 'https://gouri.dev' } },
    { cmd: 'plugin:shell|open', args: { path: '/tmp/file.txt', openWith: 'TextEdit' } },
    { cmd: 'plugin:shell|execute', args: { program: 'echo', args: ['ok'], options: {} } },
    { cmd: 'plugin:shell|spawn', args: { program: 'cat', args: [], options: {} } },
    { cmd: 'plugin:process|relaunch', args: {} },
    { cmd: 'plugin:process|exit', args: { code: 2 } },
    { cmd: 'plugin:updater|check', args: { timeout: 5000 } },
    { cmd: 'plugin:updater|download_and_install', args: { rid: undefined } },
  ]);

  // Graceful null when updater plugin is absent on check(), while download/install propagate errors
  installMockWindow({
    async invoke(cmd) {
      throw new Error(`command not found: ${cmd}`);
    },
  });
  assert.equal(await checkUpdate(), null);

  const failingUpdate = new Update({ available: true, version: '9.9.9', rid: 7 });
  const failingEvents = [];
  await assert.rejects(() => failingUpdate.download((ev) => failingEvents.push(ev.event)), /command not found/);
  await assert.rejects(() => failingUpdate.install(), /command not found/);
  await assert.rejects(() => failingUpdate.downloadAndInstall((ev) => failingEvents.push(ev.event)), /command not found/);
  assert.deepEqual(failingEvents, []);
});
