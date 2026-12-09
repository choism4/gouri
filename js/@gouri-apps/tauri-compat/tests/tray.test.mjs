import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { TrayIcon } from '@gouri-apps/tauri-compat/tray';
import { Menu } from '@gouri-apps/tauri-compat/menu';
import { installMockWindow } from './helpers.mjs';

test('tray compat routes all plugin:tray|* IPC commands and action events', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:tray|new') return [10, args.options.id || 'tray-10'];
      if (cmd === 'plugin:tray|get_by_id') return 10;
      return null;
    },
  });

  const events = [];
  const tray = await TrayIcon.new({
    id: 'main-tray',
    title: 'Ready',
    tooltip: 'App Status',
    icon: new Uint8Array([137, 80, 78, 71]),
    iconAsTemplate: true,
    action: (ev) => events.push(ev),
  });

  assert.equal(tray.rid, 10);
  assert.equal(tray.id, 'main-tray');

  await tray.setTitle('Busy');
  await tray.setTooltip('Working');
  await tray.setIcon(new Uint8Array([1, 2, 3]));
  await tray.setIconAsTemplate(false);
  await tray.setMenu(new Menu(42, 'ctx'));
  await tray.setVisible(false);
  await tray.setShowMenuOnLeftClick(false);

  const fetched = await TrayIcon.getById('main-tray');
  assert.equal(fetched?.rid, 10);

  win.dispatchEvent(
    new CustomEvent('gouri://tauri://tray-event', {
      detail: { id: 'main-tray', type: 'Click', button: 'Left', buttonState: 'Up' },
    })
  );
  assert.equal(events.length, 1);
  assert.equal(events[0].button, 'Left');

  await tray.close();
  assert.deepEqual(
    calls.map((c) => c.cmd),
    [
      'plugin:tray|new',
      'plugin:tray|set_title',
      'plugin:tray|set_tooltip',
      'plugin:tray|set_icon',
      'plugin:tray|set_icon_as_template',
      'plugin:tray|set_menu',
      'plugin:tray|set_visible',
      'plugin:tray|set_show_menu_on_left_click',
      'plugin:tray|get_by_id',
      'plugin:tray|remove_by_id',
    ]
  );
  assert.deepEqual(calls[5].args.menu, [42, 'Menu']);
  assert.deepEqual(calls[7].args, { rid: 10, id: 'main-tray', onLeft: false });
});
