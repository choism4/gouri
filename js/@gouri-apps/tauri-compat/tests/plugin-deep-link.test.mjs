import test from 'node:test';
import assert from 'node:assert/strict';

import { invoke } from '@gouri-apps/tauri-compat/core';
import { open } from '@gouri-apps/tauri-compat/plugin-dialog';
import { getCurrent as getCurrentDeepLink, onOpenUrl as onOpenDeepLinkUrl, register as registerDeepLink, isRegistered as isDeepLinkRegistered } from '@gouri-apps/tauri-compat/plugin-deep-link';
import { installMockWindow } from './helpers.mjs';

test('plugin-deep-link invokes get_current/register/is_registered and listens to deep-link://new-url', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:deep-link|get_current') return ['myapp://open/item'];
      if (cmd === 'plugin:deep-link|is_registered') return true;
      return null;
    },
  });

  assert.deepEqual(await getCurrentDeepLink(), ['myapp://open/item']);
  await registerDeepLink('myapp');
  assert.equal(await isDeepLinkRegistered('myapp'), true);

  const urls = [];
  const unlisten = await onOpenDeepLinkUrl((u) => urls.push(u));
  win.dispatchEvent(
    new CustomEvent('gouri://deep-link://new-url', {
      detail: ['myapp://oauth/callback?code=123'],
    })
  );
  unlisten();
  assert.deepEqual(urls, [['myapp://oauth/callback?code=123']]);
  assert.deepEqual(
    calls.map((c) => c.cmd),
    [
      'plugin:deep-link|get_current',
      'plugin:deep-link|register',
      'plugin:deep-link|is_registered',
    ]
  );
});
