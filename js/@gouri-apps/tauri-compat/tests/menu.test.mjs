import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { open } from '@gouri-apps/tauri-compat/plugin-dialog';
import { sep } from '@gouri-apps/tauri-compat/path';
import { Menu, Submenu, MenuItem, CheckMenuItem, PredefinedMenuItem } from '@gouri-apps/tauri-compat/menu';
import { installMockWindow } from './helpers.mjs';

test('menu compat creates Menu/Submenu/MenuItem/CheckMenuItem/PredefinedMenuItem and dispatches IPC', async () => {
  const calls = [];
  let nextRid = 1;
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:menu|new') {
        const rid = nextRid++;
        return [rid, args.options?.id || `auto-${rid}`];
      }
      if (cmd === 'plugin:menu|text') return 'Open';
      if (cmd === 'plugin:menu|is_enabled') return true;
      if (cmd === 'plugin:menu|is_checked') return true;
      if (cmd === 'plugin:menu|items') return [[1, 'open', 'MenuItem']];
      if (cmd === 'plugin:menu|get') return [2, 'wrap', 'Check'];
      return null;
    },
  });

  const clicked = [];
  const item = await MenuItem.new({ id: 'open', text: 'Open', action: (id) => clicked.push(id) });
  const check = await CheckMenuItem.new({ id: 'wrap', text: 'Word Wrap', checked: true });
  const sep = await PredefinedMenuItem.new({ item: 'Separator' });
  const sub = await Submenu.new({ id: 'file', text: 'File', items: [item, check, sep] });
  const root = await Menu.new({ id: 'app', items: [sub] });

  await root.append(item);
  await root.prepend(check);
  await root.insert(sep, 1);
  assert.equal((await root.items()).length, 1);
  assert.equal((await root.get('wrap')) instanceof CheckMenuItem, true);
  await root.popup({ x: 10, y: 20 });
  await root.setAsAppMenu();
  await root.setAsWindowMenu('main');
  await root.remove(sep);
  await sub.setAsWindowsMenuForNSApp();
  await sub.setAsHelpMenuForNSApp();
  assert.deepEqual(
    calls.filter((c) => c.cmd.endsWith('_menu_for_nsapp')).map((c) => [c.cmd, c.args.rid]),
    [
      ['plugin:menu|set_as_windows_menu_for_nsapp', sub.rid],
      ['plugin:menu|set_as_help_menu_for_nsapp', sub.rid],
    ]
  );

  assert.equal(await item.text(), 'Open');
  await item.setText('Open...');
  assert.equal(await item.isEnabled(), true);
  await item.setEnabled(false);
  assert.equal(await check.isChecked(), true);
  await check.setChecked(false);

  win.dispatchEvent(
    new CustomEvent('gouri://tauri://menu-event', { detail: { id: 'open' } })
  );
  assert.deepEqual(clicked, ['open']);
  assert.equal(calls.some((c) => c.cmd === 'plugin:menu|set_as_app_menu'), true);
  assert.equal(calls.some((c) => c.cmd === 'plugin:menu|set_checked'), true);
});
