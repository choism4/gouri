import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { open, save } from '@gouri-apps/tauri-compat/plugin-dialog';
import { readTextFile, writeTextFile, exists, mkdir, remove, readDir, BaseDirectory } from '@gouri-apps/tauri-compat/plugin-fs';
import { writeText as writeClipboardText, readText as readClipboardText } from '@gouri-apps/tauri-compat/plugin-clipboard';
import { installMockWindow } from './helpers.mjs';

test('plugin-dialog, plugin-fs, and plugin-clipboard invoke exact plugin:* IPC commands', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      switch (cmd) {
        case 'plugin:dialog|open':
          return '/tmp/picked.txt';
        case 'plugin:dialog|save':
          return '/tmp/saved.txt';
        case 'plugin:fs|readTextFile':
          return 'file content';
        case 'plugin:fs|writeTextFile':
          return null;
        case 'plugin:fs|exists':
          return true;
        case 'plugin:fs|mkdir':
          return null;
        case 'plugin:fs|remove':
          return null;
        case 'plugin:fs|readDir':
          return [{ name: 'notes.txt', isDirectory: false, isFile: true, isSymlink: false }];
        case 'plugin:clipboard|writeText':
          return null;
        case 'plugin:clipboard|readText':
          return 'copied text';
        default:
          throw new Error(`unexpected cmd: ${cmd}`);
      }
    },
  });

  assert.equal(await open({ multiple: false, directory: false }), '/tmp/picked.txt');
  assert.equal(await save({ defaultPath: 'out.txt' }), '/tmp/saved.txt');
  assert.equal(
    await readTextFile('notes.txt', { baseDir: BaseDirectory.AppData }),
    'file content'
  );
  await writeTextFile('notes.txt', 'hello', { append: false });
  assert.equal(await exists('notes.txt'), true);
  await mkdir('sub/dir', { recursive: true });
  const entries = await readDir('sub');
  assert.equal(entries.length, 1);
  assert.equal(entries[0].name, 'notes.txt');
  await remove('notes.txt');
  await writeClipboardText('hello clipboard');
  assert.equal(await readClipboardText(), 'copied text');

  assert.deepEqual(calls, [
    { cmd: 'plugin:dialog|open', args: { multiple: false, directory: false } },
    { cmd: 'plugin:dialog|save', args: { defaultPath: 'out.txt' } },
    {
      cmd: 'plugin:fs|readTextFile',
      args: { path: 'notes.txt', baseDir: BaseDirectory.AppData },
    },
    {
      cmd: 'plugin:fs|writeTextFile',
      args: { path: 'notes.txt', contents: 'hello', append: false },
    },
    { cmd: 'plugin:fs|exists', args: { path: 'notes.txt' } },
    { cmd: 'plugin:fs|mkdir', args: { path: 'sub/dir', recursive: true } },
    { cmd: 'plugin:fs|readDir', args: { path: 'sub' } },
    { cmd: 'plugin:fs|remove', args: { path: 'notes.txt' } },
    { cmd: 'plugin:clipboard|writeText', args: { text: 'hello clipboard' } },
    { cmd: 'plugin:clipboard|readText', args: {} },
  ]);
});
