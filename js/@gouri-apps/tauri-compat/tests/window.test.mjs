import test from 'node:test';
import assert from 'node:assert/strict';

import * as compatRoot from '@gouri-apps/tauri-compat';
import { invoke } from '@gouri-apps/tauri-compat/core';
import { listen, emit, emitTo, TauriEvent } from '@gouri-apps/tauri-compat/event';
import { exists } from '@gouri-apps/tauri-compat/plugin-fs';
import { PhysicalPosition, PhysicalSize, LogicalPosition, LogicalSize, Window, getCurrentWindow, getAllWindows, cursorPosition } from '@gouri-apps/tauri-compat/window';
import { WebviewWindow, getCurrentWebviewWindow, getAllWebviewWindows } from '@gouri-apps/tauri-compat/webviewWindow';
import { installMockWindow } from './helpers.mjs';

test('window subpath provides geometry types, Window IPC calls, events, and graceful fallbacks', async () => {
  const physPos = new PhysicalPosition(200, 100);
  const logPos = physPos.toLogical(2);
  assert.ok(logPos instanceof LogicalPosition);
  assert.deepEqual({ x: logPos.x, y: logPos.y }, { x: 100, y: 50 });
  assert.equal(logPos.toPhysical(2).x, 200);

  const physSize = new PhysicalSize(1600, 1200);
  const logSize = physSize.toLogical(2);
  assert.ok(logSize instanceof LogicalSize);
  assert.deepEqual({ width: logSize.width, height: logSize.height }, { width: 800, height: 600 });
  assert.equal(logSize.toPhysical(2).height, 1200);

  const calls = [];
  const win = installMockWindow({
    windowLabel: 'main',
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      switch (cmd) {
        case 'plugin:event|emit':
          win.dispatchEvent(new CustomEvent(`gouri://${args.event}`, { detail: args.payload }));
          return null;
        case 'plugin:window|exists':
          return args.label === 'inspector';
        case 'plugin:window|list':
          return ['main', 'inspector'];
        case 'plugin:window|is_visible':
          return true;
        case 'plugin:window|is_minimized':
          return false;
        case 'plugin:window|is_maximized':
          return false;
        case 'plugin:window|is_fullscreen':
          return false;
        case 'plugin:window|is_focused':
          return true;
        case 'plugin:window|outer_position':
          return { x: 10, y: 20 };
        case 'plugin:window|inner_position':
          return { x: 12, y: 40 };
        case 'plugin:window|outer_size':
          return { width: 1280, height: 800 };
        case 'plugin:window|inner_size':
          return { width: 1280, height: 772 };
        case 'plugin:window|scale_factor':
          return 2;
        case 'plugin:window|cursor_position':
          return { x: 42, y: 84 };
        default:
          return null;
      }
    },
  });

  const current = getCurrentWindow();
  assert.equal(current.label, 'main');
  assert.equal(Window.getCurrent(), current);

  await current.setTitle('AcmeApp');
  await current.show();
  await current.hide();
  await current.minimize();
  await current.unminimize();
  await current.maximize();
  await current.unmaximize();
  await current.toggleMaximize();
  await current.startDragging();
  await current.setFullscreen(true);
  await current.setFocus();
  await current.setSize(new LogicalSize(1024, 768));
  await current.setMinSize(new LogicalSize(800, 600));
  await current.setPosition(new PhysicalPosition(0, 0));
  await current.center();

  assert.equal(await current.isVisible(), true);
  assert.equal(await current.isMinimized(), false);
  assert.equal(await current.isMaximized(), false);
  assert.equal(await current.isFullscreen(), false);
  assert.equal(await current.isFocused(), true);
  assert.equal((await current.outerPosition()).x, 10);
  assert.equal((await current.innerPosition()).y, 40);
  assert.equal((await current.outerSize()).width, 1280);
  assert.equal((await current.innerSize()).height, 772);
  assert.equal(await current.scaleFactor(), 2);
  assert.equal((await cursorPosition()).x, 42);

  const inspector = await Window.getByLabel('inspector');
  assert.ok(inspector instanceof Window);
  assert.equal(inspector.label, 'inspector');
  assert.equal(await Window.getByLabel('missing'), null);
  assert.equal((await getAllWindows()).length, 2);
  assert.ok(calls.some((c) => c.cmd === 'plugin:window|unminimize'));
  assert.ok(calls.some((c) => c.cmd === 'plugin:window|toggle_maximize'));
  assert.ok(calls.some((c) => c.cmd === 'plugin:window|start_dragging'));
  assert.ok(calls.some((c) => c.cmd === 'plugin:window|set_min_size'));
  assert.ok(calls.some((c) => c.cmd === 'plugin:window|center'));

  // Size/Position setters send the tauri::Size / tauri::Position enum, unconverted
  // (the window plugin converts Logical with the window scale factor).
  const wire = (cmd) => JSON.parse(JSON.stringify(calls.find((c) => c.cmd === cmd).args));
  assert.deepEqual(wire('plugin:window|set_size'), { label: 'main', value: { Logical: { width: 1024, height: 768 } } });
  assert.deepEqual(wire('plugin:window|set_min_size'), { label: 'main', value: { Logical: { width: 800, height: 600 } } });
  assert.deepEqual(wire('plugin:window|set_position'), { label: 'main', value: { Physical: { x: 0, y: 0 } } });

  // Event helpers
  const events = [];
  const uMove = await current.onMoved((ev) => events.push(['moved', ev.payload]));
  const uResize = await current.onResized((ev) => events.push(['resized', ev.payload]));
  const uFocus = await current.onFocusChanged((ev) => events.push(['focus', ev.payload]));
  const uScale = await current.onScaleChanged((ev) => events.push(['scale', ev.payload]));
  const uDrag = await current.onDragDropEvent((ev) => events.push(['drag', ev.payload]));
  const uClose = await current.onCloseRequested((ev) => {
    ev.preventDefault();
    events.push(['close', ev.isPreventDefault()]);
  });

  await emit(TauriEvent.WINDOW_MOVED, { x: 1, y: 2 });
  await emit(TauriEvent.WINDOW_RESIZED, { width: 500, height: 400 });
  await emit(TauriEvent.WINDOW_FOCUS, true);
  await emit(TauriEvent.WINDOW_BLUR);
  await emit(TauriEvent.WINDOW_SCALE_FACTOR_CHANGED, { scaleFactor: 2, size: { width: 500, height: 400 } });
  await emit(TauriEvent.DRAG_DROP, { type: 'drop', paths: ['/tmp/a.mp4'], position: { x: 5, y: 6 } });
  await emit(TauriEvent.WINDOW_CLOSE_REQUESTED);

  uMove();
  uResize();
  uFocus();
  uScale();
  uDrag();
  uClose();

  assert.deepEqual(events, [
    ['moved', { x: 1, y: 2 }],
    ['resized', { width: 500, height: 400 }],
    ['focus', true],
    ['focus', false],
    ['scale', { scaleFactor: 2, size: { width: 500, height: 400 } }],
    ['drag', { type: 'drop', paths: ['/tmp/a.mp4'], position: { x: 5, y: 6 } }],
    ['close', true],
  ]);

  // Like @tauri-apps/api, a rejected window command rejects; there is no
  // locally cached or invented result (a denied close() must not look closed).
  installMockWindow({
    async invoke() {
      throw new Error('window command not registered');
    },
  });
  const rejectWin = new Window('denied');
  for (const [name, call] of [
    ['hide', () => rejectWin.hide()],
    ['isVisible', () => rejectWin.isVisible()],
    ['setFullscreen', () => rejectWin.setFullscreen(true)],
    ['isFullscreen', () => rejectWin.isFullscreen()],
    ['close', () => rejectWin.close()],
    ['destroy', () => rejectWin.destroy()],
    ['innerSize', () => rejectWin.innerSize()],
    ['scaleFactor', () => rejectWin.scaleFactor()],
    ['title', () => rejectWin.title()],
    ['cursorPosition', () => cursorPosition()],
    ['getByLabel', () => Window.getByLabel('main')],
    ['getAll', () => getAllWindows()],
  ]) {
    await assert.rejects(call(), /window command not registered/, `${name} must reject`);
  }
  await assert.rejects(rejectWin.onCloseRequested(() => {}), /window command not registered/);
  assert.equal(rejectWin._closeListeners.size, 0, 'failed onCloseRequested must not stay registered');
});

test('multi-window labels, WebviewWindow creation, getAllWindows list, and emit/emitTo IPC parity', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      switch (cmd) {
        case 'plugin:window|list':
          return ['project-manager', 'hub'];
        case 'plugin:window|exists':
          return args.label === 'project-manager' || args.label === 'hub';
        case 'plugin:window|create':
        case 'plugin:event|emit_to':
          return null;
        case 'plugin:event|emit':
          win.dispatchEvent(new CustomEvent(`gouri://${args.event}`, { detail: args.payload }));
          return null;
        default:
          return null;
      }
    },
  });
  win.__GOURI_WINDOW_LABEL__ = 'project-manager';

  const curWin = getCurrentWindow();
  assert.equal(curWin.label, 'project-manager');
  const curWebviewWin = getCurrentWebviewWindow();
  assert.equal(curWebviewWin.label, 'project-manager');
  assert.ok(curWebviewWin instanceof WebviewWindow);

  // getAllWindows / getAllWebviewWindows invoke plugin:window|list (not plugin:window|create)
  const allWins = await getAllWindows();
  assert.deepEqual(
    allWins.map((w) => w.label),
    ['project-manager', 'hub']
  );
  const allWebviewWins = await getAllWebviewWindows();
  assert.deepEqual(
    allWebviewWins.map((w) => w.label),
    ['project-manager', 'hub']
  );
  assert.ok(calls.some((c) => c.cmd === 'plugin:window|list'));
  assert.equal(
    calls.some((c) => c.cmd === 'plugin:window|create'),
    false
  );

  // WebviewWindow.getByLabel delegates to plugin:window|exists
  const missing = await WebviewWindow.getByLabel('does-not-exist');
  assert.equal(missing, null);
  assert.ok(
    calls.some((c) => c.cmd === 'plugin:window|exists' && c.args.label === 'does-not-exist')
  );

  // new WebviewWindow invokes plugin:window|create and emits tauri://created
  const hubWin = new WebviewWindow('hub', { url: '/hub', title: 'Hub' });
  assert.equal(hubWin.label, 'hub');
  let createdPayload = null;
  await hubWin.once('tauri://created', (ev) => {
    createdPayload = ev.payload;
  });
  await new Promise((r) => setTimeout(r, 0));
  assert.deepEqual(createdPayload, { label: 'hub' });
  assert.ok(
    calls.some(
      (c) =>
        c.cmd === 'plugin:window|create' &&
        c.args.label === 'hub' &&
        c.args.url === '/hub' &&
        c.args.title === 'Hub'
    )
  );

  // emit and emitTo / Window.prototype.emitTo invoke plugin:event|emit and plugin:event|emit_to
  await emit('app:broadcast', { count: 2 });
  await emitTo('main', 'project-opened', { id: 1 });
  await curWin.emitTo({ kind: 'Window', label: 'hub' }, 'sync-state', { ok: true });
  assert.ok(
    calls.some(
      (c) =>
        c.cmd === 'plugin:event|emit' &&
        c.args.event === 'app:broadcast' &&
        c.args.payload?.count === 2
    )
  );
  assert.ok(
    calls.some(
      (c) =>
        c.cmd === 'plugin:event|emit_to' &&
        c.args.label === 'main' &&
        c.args.target === 'main' &&
        c.args.event === 'project-opened' &&
        c.args.payload?.id === 1
    )
  );
  assert.ok(
    calls.some(
      (c) =>
        c.cmd === 'plugin:event|emit_to' &&
        c.args.label === 'hub' &&
        c.args.target === 'hub' &&
        c.args.event === 'sync-state' &&
        c.args.payload?.ok === true
    )
  );

  // IPC denial/errors from emit() and emitTo() propagate instead of silently falling back
  const errWin = installMockWindow({
    async invoke(cmd, args) {
      if (cmd === 'plugin:window|create') {
        throw new Error('duplicate label');
      }
      if (cmd === 'plugin:event|emit' && args?.event === 'tauri://error') {
        errWin.dispatchEvent(new CustomEvent(`gouri://${args.event}`, { detail: args.payload }));
        return null;
      }
      throw new Error(`ERR_UNAUTHORIZED: denied ${cmd}`);
    },
  });
  await assert.rejects(() => emit('app:broadcast', {}), /ERR_UNAUTHORIZED/);
  await assert.rejects(() => emitTo('hub', 'sync-state', {}), /ERR_UNAUTHORIZED/);

  const failingWin = new WebviewWindow('bad-hub', { url: '/bad' });
  let errPayload = null;
  await failingWin.once('tauri://error', (ev) => {
    errPayload = ev.payload;
  });
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(errPayload, 'duplicate label');

  await assert.rejects(getAllWindows(), /ERR_UNAUTHORIZED: denied plugin:window\|list/);

  // Without __GOURI_INTERNALS__, emit() and emitTo() fall back cleanly to local DOM CustomEvent
  installMockWindow(undefined);
  const localEvents = [];
  const unlisten = await listen('project-opened', (ev) => localEvents.push(ev.payload));
  await emitTo('main', 'project-opened', { id: 42 });
  unlisten();
  assert.deepEqual(localEvents, [{ id: 42 }]);
});

test('window chrome setters invoke set_resizable, set_always_on_top, and set_decorations', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return null;
    },
  });

  const win = compatRoot.window.getCurrentWindow();
  await win.setResizable(false);
  await win.setAlwaysOnTop(true);
  await win.setDecorations(false);

  assert.deepEqual(calls, [
    { cmd: 'plugin:window|set_resizable', args: { label: 'main', resizable: false } },
    { cmd: 'plugin:window|set_always_on_top', args: { label: 'main', alwaysOnTop: true } },
    { cmd: 'plugin:window|set_decorations', args: { label: 'main', decorations: false } },
  ]);
});

test('onCloseRequested round-trip registers close listener, respects preventDefault(), and calls destroy() when allowed', async () => {
  const calls = [];
  const win = installMockWindow({
    windowLabel: 'editor',
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return null;
    },
  });
  win.__GOURI_WINDOW_LABEL__ = 'editor';

  const editorWin = new Window('editor');
  let allowClose = false;
  const unlisten = await editorWin.onCloseRequested(async (ev) => {
    await Promise.resolve();
    if (!allowClose) {
      ev.preventDefault();
    }
  });

  assert.ok(
    calls.some((c) => c.cmd === 'plugin:window|set_close_listener' && c.args.label === 'editor' && c.args.enabled === true)
  );

  // When preventDefault() is called, destroy must NOT be invoked.
  win.dispatchEvent(new CustomEvent('gouri://tauri://close-requested', { detail: null }));
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(calls.some((c) => c.cmd === 'plugin:window|destroy'), false);

  // Blocked by Go WithOnWindowCloseRequested -> treated as prevented even when allowClose = true.
  allowClose = true;
  win.dispatchEvent(new CustomEvent('gouri://tauri://close-requested', { detail: { blocked: true } }));
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(calls.some((c) => c.cmd === 'plugin:window|destroy'), false);

  // When neither Go nor JS prevents close, destroy IS invoked.
  win.dispatchEvent(new CustomEvent('gouri://tauri://close-requested', { detail: null }));
  await new Promise((r) => setTimeout(r, 10));
  assert.ok(
    calls.some((c) => c.cmd === 'plugin:window|destroy' && c.args.label === 'editor')
  );

  unlisten();
  assert.ok(
    calls.some((c) => c.cmd === 'plugin:window|set_close_listener' && c.args.label === 'editor' && c.args.enabled === false)
  );
});
