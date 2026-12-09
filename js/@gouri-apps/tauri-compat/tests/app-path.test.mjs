import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { getVersion, getName, getTauriVersion } from '@gouri-apps/tauri-compat/app';
import { sep, delimiter, resolveResource, videoDir, homeDir, tempDir, appDataDir, appConfigDir, appCacheDir, appLocalDataDir, desktopDir, documentDir, downloadDir, join, dirname, basename, extname, normalize } from '@gouri-apps/tauri-compat/path';
import { installMockWindow } from './helpers.mjs';

test('app and path subpaths invoke plugin:app|* and plugin:path|* and compute pure-JS paths', async () => {
  installMockWindow({
    async invoke(cmd, args) {
      switch (cmd) {
        case 'plugin:app|version':
          return '0.109.0';
        case 'plugin:app|name':
          return 'AcmeApp';
        case 'plugin:path|resolve_directory': {
          const base = {
            10: '/Users/dev/Movies',
            11: '/app/Resources',
            12: '/tmp',
            13: '/Users/dev/Library/Application Support/AcmeApp/config',
            14: '/Users/dev/Library/Application Support/AcmeApp',
            15: '/Users/dev/Library/Application Support/AcmeApp/local',
            16: '/Users/dev/Library/Caches/AcmeApp',
            18: '/Users/dev/Desktop',
            6: '/Users/dev/Documents',
            7: '/Users/dev/Downloads',
            21: '/Users/dev',
          }[args.directory];
          if (!base) throw new Error(`unexpected directory ${args.directory}`);
          return args.path === undefined ? base : `${base}/${args.path}`;
        }
        default:
          throw new Error(`unexpected cmd: ${cmd}`);
      }
    },
  });

  assert.equal(await getVersion(), '0.109.0');
  assert.equal(await getName(), 'AcmeApp');
  assert.equal(typeof (await getTauriVersion()), 'string');

  assert.equal(sep(), '/');
  assert.equal(delimiter(), ':');
  assert.equal(await resolveResource('shaders/blit.wgsl'), '/app/Resources/shaders/blit.wgsl');
  assert.equal(await videoDir(), '/Users/dev/Movies');
  assert.equal(await homeDir(), '/Users/dev');
  assert.equal(await tempDir(), '/tmp');
  assert.equal(await appDataDir(), '/Users/dev/Library/Application Support/AcmeApp');
  assert.equal(await appConfigDir(), '/Users/dev/Library/Application Support/AcmeApp/config');
  assert.equal(await appCacheDir(), '/Users/dev/Library/Caches/AcmeApp');
  assert.equal(await appLocalDataDir(), '/Users/dev/Library/Application Support/AcmeApp/local');
  assert.equal(await desktopDir(), '/Users/dev/Desktop');
  assert.equal(await documentDir(), '/Users/dev/Documents');
  assert.equal(await downloadDir(), '/Users/dev/Downloads');

  assert.equal(await join('/Users/dev', 'Movies', '../Documents/clip.mp4'), '/Users/dev/Documents/clip.mp4');
  assert.equal(await normalize('/a/b/../c/./d'), '/a/c/d');
  assert.equal(await dirname('/Users/dev/clip.mp4'), '/Users/dev');
  assert.equal(await basename('/Users/dev/clip.mp4'), 'clip.mp4');
  assert.equal(await basename('/Users/dev/clip.mp4', '.mp4'), 'clip');
  assert.equal(await extname('/Users/dev/clip.mp4'), '.mp4');
});

test('path getters use resolve_directory and reject instead of inventing a fallback path', async () => {
  const pathMod = await import('../path.js');
  const fsMod = await import('../plugin-fs.js');
  assert.equal(fsMod.BaseDirectory, pathMod.BaseDirectory);
  assert.equal(pathMod.BaseDirectory.AppLog, 17);
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:path|is_absolute') return true;
      if (cmd === 'plugin:path|resolve') return '/work/b';
      throw 'ipc permission denied: command "plugin:path|resolve_directory" is not in allowlist';
    },
  });
  for (const fn of ['appDataDir', 'homeDir', 'tempDir', 'appLogDir', 'audioDir', 'fontDir', 'resourceDir']) {
    await assert.rejects(pathMod[fn](), /permission denied/, `${fn} must reject`);
  }
  await assert.rejects(pathMod.resolveResource('a.png'), /permission denied/);
  assert.deepEqual(calls.at(-1), { cmd: 'plugin:path|resolve_directory', args: { directory: 11, path: 'a.png' } });
  assert.deepEqual(calls.find((c) => c.args?.directory === 17), { cmd: 'plugin:path|resolve_directory', args: { directory: 17 } });
  assert.equal(await pathMod.isAbsolute('/x'), true);
  assert.equal(await pathMod.resolve('a', '..', 'b'), '/work/b');
  assert.deepEqual(calls.slice(-2), [
    { cmd: 'plugin:path|is_absolute', args: { path: '/x' } },
    { cmd: 'plugin:path|resolve', args: { paths: ['a', '..', 'b'] } },
  ]);
});
