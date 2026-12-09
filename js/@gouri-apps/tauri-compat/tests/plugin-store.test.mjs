import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { save } from '@gouri-apps/tauri-compat/plugin-dialog';
import { exists } from '@gouri-apps/tauri-compat/plugin-fs';
import { load as loadStore, getStore, LazyStore, Store } from '@gouri-apps/tauri-compat/plugin-store';
import { installMockWindow } from './helpers.mjs';

test('plugin-store Store/LazyStore invoke the upstream commands and filter store://change by resource id', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      switch (cmd) {
        case 'plugin:store|load': return 7;
        case 'plugin:store|get_store': return args.path === 'known.json' ? 7 : null;
        case 'plugin:store|get': return args.key === 'theme' ? ['dark', true] : [null, false];
        case 'plugin:store|has': return true;
        case 'plugin:store|delete': return true;
        case 'plugin:store|keys': return ['theme'];
        case 'plugin:store|values': return ['dark'];
        case 'plugin:store|entries': return [['theme', 'dark']];
        case 'plugin:store|length': return 1;
        default: return null;
      }
    },
  });

  const store = await loadStore('settings.json', { autoSave: 50, defaults: { theme: 'light' } });
  assert.ok(store instanceof Store);
  assert.equal(store.rid, 7);
  assert.deepEqual(calls[0], {
    cmd: 'plugin:store|load',
    args: { path: 'settings.json', options: { autoSave: 50, defaults: { theme: 'light' } } },
  });
  assert.equal(await getStore('missing.json'), null);
  assert.equal((await getStore('known.json')).rid, 7);
  await store.set('theme', 'dark');
  assert.equal(await store.get('theme'), 'dark');
  assert.equal(await store.get('absent'), undefined);
  assert.equal(await store.has('theme'), true);
  assert.equal(await store.delete('theme'), true);
  assert.deepEqual(await store.keys(), ['theme']);
  assert.deepEqual(await store.values(), ['dark']);
  assert.deepEqual(await store.entries(), [['theme', 'dark']]);
  assert.equal(await store.length(), 1);
  await store.clear();
  await store.reset();
  await store.reload({ ignoreDefaults: true });
  await store.save();

  const seen = [];
  const keySeen = [];
  const un1 = await store.onChange((k, v) => seen.push([k, v]));
  const un2 = await store.onKeyChange('theme', (v) => keySeen.push(v));
  const fire = (payload) => win.dispatchEvent(new CustomEvent('gouri://store://change', { detail: payload }));
  fire({ path: '/x/settings.json', resourceId: 7, key: 'theme', value: 'blue', exists: true });
  fire({ path: '/x/settings.json', resourceId: 7, key: 'other', value: null, exists: false });
  fire({ path: '/x/other.json', resourceId: 8, key: 'theme', value: 'red', exists: true });
  un1();
  un2();
  assert.deepEqual(seen, [['theme', 'blue'], ['other', undefined]]);
  assert.deepEqual(keySeen, ['blue']);
  await store.close();

  const lazy = new LazyStore('lazy.json');
  const before = calls.length;
  await lazy.close();
  assert.equal(calls.length, before, 'closing an unloaded LazyStore must not load it');
  assert.equal(await lazy.get('theme'), 'dark');
  await lazy.init();
  assert.equal(calls.filter((c) => c.cmd === 'plugin:store|load' && c.args.path === 'lazy.json').length, 1);

  assert.deepEqual(
    calls.slice(3, 17).map((c) => [c.cmd, c.args]),
    [
      ['plugin:store|set', { rid: 7, key: 'theme', value: 'dark' }],
      ['plugin:store|get', { rid: 7, key: 'theme' }],
      ['plugin:store|get', { rid: 7, key: 'absent' }],
      ['plugin:store|has', { rid: 7, key: 'theme' }],
      ['plugin:store|delete', { rid: 7, key: 'theme' }],
      ['plugin:store|keys', { rid: 7 }],
      ['plugin:store|values', { rid: 7 }],
      ['plugin:store|entries', { rid: 7 }],
      ['plugin:store|length', { rid: 7 }],
      ['plugin:store|clear', { rid: 7 }],
      ['plugin:store|reset', { rid: 7 }],
      ['plugin:store|reload', { rid: 7, ignoreDefaults: true }],
      ['plugin:store|save', { rid: 7 }],
      ['plugin:store|close', { rid: 7 }],
    ]
  );
});
