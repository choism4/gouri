import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { exists } from '@gouri-apps/tauri-compat/plugin-fs';
import { PhysicalPosition, Window } from '@gouri-apps/tauri-compat/window';
import { WebviewWindow, getCurrentWebviewWindow, getAllWebviewWindows } from '@gouri-apps/tauri-compat/webviewWindow';
import { Webview, getCurrentWebview, getAllWebviews, PhysicalPosition as WebviewPhysicalPosition } from '@gouri-apps/tauri-compat/webview';
import { installMockWindow } from './helpers.mjs';

test('webviewWindow and webview subpaths expose classes, singletons, and PhysicalPosition', async () => {
  installMockWindow({
    windowLabel: 'main',
    async invoke(cmd, args) {
      if (cmd === 'plugin:window|exists') return args.label === 'main';
      if (cmd === 'plugin:window|list') return ['main'];
      return null;
    },
  });

  const ww = getCurrentWebviewWindow();
  assert.ok(ww instanceof WebviewWindow);
  assert.ok(ww instanceof Window);
  assert.equal(ww.label, 'main');
  assert.equal(WebviewWindow.getCurrent(), ww);
  assert.equal(await WebviewWindow.getByLabel('main'), ww);
  assert.equal((await getAllWebviewWindows()).length, 1);

  const wv = getCurrentWebview();
  assert.ok(wv instanceof Webview);
  assert.equal(wv.label, 'main');
  assert.equal(Webview.getCurrent(), wv);
  assert.equal(await Webview.getByLabel('main'), wv);
  assert.equal((await getAllWebviews()).length, 1);
  assert.equal(WebviewPhysicalPosition, PhysicalPosition);
  await wv.clearAllBrowsingData();
});
