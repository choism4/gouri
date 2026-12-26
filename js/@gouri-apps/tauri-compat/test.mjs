import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import * as compatRoot from '@gouri-apps/tauri-compat';
import {
  invoke,
  transformCallback,
  Channel,
  convertFileSrc,
  isTauri,
} from '@gouri-apps/tauri-compat/core';
import {
  listen,
  once,
  emit,
  emitTo,
  TauriEvent,
} from '@gouri-apps/tauri-compat/event';
import {
  open,
  save,
  ask,
  message,
  confirm,
} from '@gouri-apps/tauri-compat/plugin-dialog';
import {
  readTextFile,
  writeTextFile,
  exists,
  mkdir,
  remove,
  readDir,
  watch,
  watchImmediate,
  BaseDirectory,
} from '@gouri-apps/tauri-compat/plugin-fs';
import Database, { Database as NamedDatabase } from '@gouri-apps/tauri-compat/plugin-sql';
import {
  writeText as writeClipboardText,
  readText as readClipboardText,
} from '@gouri-apps/tauri-compat/plugin-clipboard';
import * as clipboardManager from '@gouri-apps/tauri-compat/plugin-clipboard-manager';
import {
  PhysicalPosition,
  PhysicalSize,
  LogicalPosition,
  LogicalSize,
  Window,
  getCurrentWindow,
  getAllWindows,
  cursorPosition,
  currentMonitor,
  primaryMonitor,
  availableMonitors,
  monitorFromPoint,
} from '@gouri-apps/tauri-compat/window';
import {
  mockIPC,
  mockWindows,
  mockConvertFileSrc,
  clearMocks,
} from '@gouri-apps/tauri-compat/mocks';
import {
  WebviewWindow,
  getCurrentWebviewWindow,
  getAllWebviewWindows,
} from '@gouri-apps/tauri-compat/webviewWindow';
import {
  Webview,
  getCurrentWebview,
  getAllWebviews,
  PhysicalPosition as WebviewPhysicalPosition,
} from '@gouri-apps/tauri-compat/webview';
import {
  getVersion,
  getName,
  getTauriVersion,
} from '@gouri-apps/tauri-compat/app';
import {
  sep,
  delimiter,
  resolveResource,
  videoDir,
  homeDir,
  tempDir,
  appDataDir,
  appConfigDir,
  appCacheDir,
  appLocalDataDir,
  desktopDir,
  documentDir,
  downloadDir,
  join,
  dirname,
  basename,
  extname,
  normalize,
} from '@gouri-apps/tauri-compat/path';
import { open as shellOpen, Command } from '@gouri-apps/tauri-compat/plugin-shell';
import { relaunch, exit } from '@gouri-apps/tauri-compat/plugin-process';
import { check as checkUpdate, Update } from '@gouri-apps/tauri-compat/plugin-updater';
import { TrayIcon } from '@gouri-apps/tauri-compat/tray';
import {
  Menu,
  Submenu,
  MenuItem,
  CheckMenuItem,
  PredefinedMenuItem,
} from '@gouri-apps/tauri-compat/menu';
import {
  register as registerShortcut,
  registerAll as registerAllShortcuts,
  unregister as unregisterShortcut,
  unregisterAll as unregisterAllShortcuts,
  isRegistered as isShortcutRegistered,
} from '@gouri-apps/tauri-compat/plugin-global-shortcut';
import {
  enable as enableAutostart,
  disable as disableAutostart,
  isEnabled as isAutostartEnabled,
} from '@gouri-apps/tauri-compat/plugin-autostart';
import {
  StateFlags,
  saveWindowState,
  restoreState,
  restoreStateCurrent,
  filename as windowStateFilename,
} from '@gouri-apps/tauri-compat/plugin-window-state';
import {
  getCurrent as getCurrentDeepLink,
  onOpenUrl as onOpenDeepLinkUrl,
  register as registerDeepLink,
  isRegistered as isDeepLinkRegistered,
} from '@gouri-apps/tauri-compat/plugin-deep-link';
import {
  load as loadStore,
  getStore,
  LazyStore,
  Store,
} from '@gouri-apps/tauri-compat/plugin-store';

import { upload, download, HttpMethod } from '@gouri-apps/tauri-compat/plugin-upload';
import { fetch as httpFetch } from '@gouri-apps/tauri-compat/plugin-http';
import WebSocket from '@gouri-apps/tauri-compat/plugin-websocket';
import { getMatches } from '@gouri-apps/tauri-compat/plugin-cli';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '..', '..', '..');

function installMockWindow(internals) {
  const target = new EventTarget();
  const mockWindow = {
    addEventListener: target.addEventListener.bind(target),
    removeEventListener: target.removeEventListener.bind(target),
    dispatchEvent: target.dispatchEvent.bind(target),
  };
  if (internals !== undefined) {
    mockWindow.__GOURI_INTERNALS__ = internals;
  }
  globalThis.window = mockWindow;
  return mockWindow;
}

test('package root and subpath exports resolve cleanly', async () => {
  assert.equal(typeof compatRoot.invoke, 'function');
  assert.equal(typeof compatRoot.listen, 'function');
  assert.equal(typeof compatRoot.core.invoke, 'function');
  assert.equal(typeof compatRoot.event.emit, 'function');
  assert.equal(typeof compatRoot.window.getCurrentWindow, 'function');
  assert.equal(typeof compatRoot.webviewWindow.getCurrentWebviewWindow, 'function');
  assert.equal(typeof compatRoot.webview.getCurrentWebview, 'function');
  assert.equal(typeof compatRoot.app.getVersion, 'function');
  assert.equal(typeof compatRoot.path.sep, 'function');
  assert.equal(typeof compatRoot.dialog.open, 'function');
  assert.equal(typeof compatRoot.tray.TrayIcon, 'function');
  assert.equal(typeof compatRoot.menu.Menu, 'function');
  assert.equal(typeof compatRoot.globalShortcut.register, 'function');
  assert.equal(typeof compatRoot.autostart.enable, 'function');
  assert.equal(typeof compatRoot.windowState.saveWindowState, 'function');
  assert.equal(typeof compatRoot.deepLink.getCurrent, 'function');
  assert.equal(typeof compatRoot.dialog.ask, 'function');
  assert.equal(typeof compatRoot.dialog.message, 'function');
  assert.equal(typeof compatRoot.dialog.confirm, 'function');
  assert.equal(typeof compatRoot.opener.openUrl, 'function');
  assert.equal(typeof compatRoot.opener.openPath, 'function');
  assert.equal(typeof compatRoot.opener.revealItemInDir, 'function');
  assert.equal(typeof compatRoot.fs.readTextFile, 'function');
  assert.equal(typeof compatRoot.clipboard.writeText, 'function');
  assert.equal(typeof compatRoot.shell.open, 'function');
  assert.equal(typeof compatRoot.process.relaunch, 'function');
  assert.equal(typeof compatRoot.updater.check, 'function');
  assert.equal(compatRoot.TauriEvent, TauriEvent);
  assert.equal(typeof clipboardManager.writeText, 'function');
  assert.equal(typeof clipboardManager.readText, 'function');
  assert.equal(clipboardManager.writeText, writeClipboardText);
});

test('invoke() throws deterministic error when __GOURI_INTERNALS__ is absent', async () => {
  installMockWindow(undefined);
  assert.equal(isTauri(), false);

  await assert.rejects(
    () => invoke('greet', { name: 'World' }),
    /window\.__GOURI_INTERNALS__\.invoke is not initialized/
  );
});

test('invoke() delegates to window.__GOURI_INTERNALS__.invoke on success and error', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'fail_cmd') {
        throw new Error('backend boom');
      }
      return { greeting: `hello ${args.name}` };
    },
  });

  assert.equal(isTauri(), true);

  const res = await invoke('greet', { name: 'Gouri' });
  assert.deepEqual(res, { greeting: 'hello Gouri' });
  assert.deepEqual(calls, [{ cmd: 'greet', args: { name: 'Gouri' } }]);

  await assert.rejects(() => invoke('fail_cmd', { x: 1 }), /backend boom/);
});

test('transformCallback() handles persistent and single-shot (once=true) callbacks', () => {
  const win = installMockWindow({});

  const persistentCalls = [];
  const persistentId = transformCallback((payload) => {
    persistentCalls.push(payload);
  });
  assert.equal(typeof persistentId, 'number');
  assert.equal(typeof win[`__gouri_cb_${persistentId}`], 'function');

  win[`__gouri_cb_${persistentId}`]({ step: 1 });
  win[`__gouri_cb_${persistentId}`]({ step: 2 });
  assert.deepEqual(persistentCalls, [{ step: 1 }, { step: 2 }]);
  assert.equal(typeof win[`__gouri_cb_${persistentId}`], 'function');

  const onceCalls = [];
  const onceId = transformCallback((payload) => {
    onceCalls.push(payload);
  }, true);
  assert.equal(typeof win[`__gouri_cb_${onceId}`], 'function');

  win[`__gouri_cb_${onceId}`]('first');
  assert.equal(win[`__gouri_cb_${onceId}`], undefined);
  assert.deepEqual(onceCalls, ['first']);
});

test('Channel and convertFileSrc match Tauri v2 conventions', () => {
  const win = installMockWindow({});
  const received = [];
  const channel = new Channel((msg) => received.push(msg));

  assert.equal(typeof channel.id, 'number');
  assert.equal(channel.toJSON(), `__CHANNEL__:${channel.id}`);

  // Tauri wire format: {message, index}; out-of-order messages are queued
  // and delivered in index order, and {end, index} unregisters the callback.
  const cb = win[`__gouri_cb_${channel.id}`];
  cb({ message: { progress: 100 }, index: 1 });
  assert.deepEqual(received, []);
  cb({ end: true, index: 2 });
  cb({ message: { progress: 50 }, index: 0 });
  assert.deepEqual(received, [{ progress: 50 }, { progress: 100 }]);
  assert.equal(win[`__gouri_cb_${channel.id}`], undefined);

  assert.equal(convertFileSrc('/Users/dev/my file.png'), 'asset://localhost/%2FUsers%2Fdev%2Fmy%20file.png');
  assert.equal(convertFileSrc('C:\\data\\logo.svg'), 'asset://localhost/C%3A%5Cdata%5Clogo.svg');
  assert.equal(convertFileSrc('settings.html', 'gouri'), 'gouri://localhost/settings.html');
});

test('Channel registers via __TAURI_INTERNALS__.transformCallback, receives streamed & raw chunks, and cleans up', () => {
  const win = installMockWindow({});
  const callbacks = new Map();
  let nextId = 100;
  win.__TAURI_INTERNALS__ = {
    transformCallback(cb, once = false) {
      const id = nextId++;
      callbacks.set(id, (data) => {
        if (once) callbacks.delete(id);
        return cb && cb(data);
      });
      return id;
    },
    unregisterCallback(id) {
      callbacks.delete(id);
    },
    runCallback(id, data) {
      const fn = callbacks.get(id);
      if (fn) fn(data);
    },
  };

  const received = [];
  const ch = new Channel();
  ch.onmessage = (chunk) => received.push(chunk);

  assert.equal(ch.id, 100);
  assert.equal(ch.toJSON(), '__CHANNEL__:100');
  assert.equal(JSON.stringify({ stream: ch }), '{"stream":"__CHANNEL__:100"}');
  assert.equal(callbacks.has(100), true);

  // Ordered Tauri v2 wire envelopes via runCallback.
  win.__TAURI_INTERNALS__.runCallback(ch.id, { message: { seq: 1 }, index: 1 });
  assert.deepEqual(received, []);
  win.__TAURI_INTERNALS__.runCallback(ch.id, { message: { seq: 0 }, index: 0 });
  assert.deepEqual(received, [{ seq: 0 }, { seq: 1 }]);

  // End-of-stream unregisters the callback cleanly.
  win.__TAURI_INTERNALS__.runCallback(ch.id, { end: true, index: 2 });
  assert.equal(callbacks.has(100), false);

  // Direct unindexed payloads (SendChannel / native bridge raw chunks) also deliver safely.
  const rawReceived = [];
  const rawCh = new Channel((chunk) => rawReceived.push(chunk));
  win.__TAURI_INTERNALS__.runCallback(rawCh.id, { pct: 25 });
  win.__TAURI_INTERNALS__.runCallback(rawCh.id, 'ready');
  win.__TAURI_INTERNALS__.runCallback(rawCh.id, null);
  assert.deepEqual(rawReceived, [{ pct: 25 }, 'ready', null]);
});

test('convertFileSrc defers to the runtime internals when they provide it', () => {
  const win = installMockWindow({});
  const calls = [];
  win.__TAURI_INTERNALS__ = { ...(win.__TAURI_INTERNALS__ || {}) };
  win.__TAURI_INTERNALS__.convertFileSrc = (filePath, protocol) => {
    calls.push([filePath, protocol]);
    return 'http://127.0.0.1:1/token/clip.mp4';
  };
  assert.equal(convertFileSrc('/media/clip.mp4'), 'http://127.0.0.1:1/token/clip.mp4');
  assert.deepEqual(calls, [['/media/clip.mp4', 'asset']]);
});

test('listen(), once(), and emit() deliver Tauri-shaped Event<T> objects over gouri:// CustomEvents', async () => {
  installMockWindow({});

  const received = [];
  const unlisten = await listen('download:progress', (ev) => {
    received.push(ev);
  });

  await emit('download:progress', { percent: 25 });
  await emit('download:progress', { percent: 100 });

  assert.equal(received.length, 2);
  assert.equal(received[0].event, 'download:progress');
  assert.equal(typeof received[0].id, 'number');
  assert.deepEqual(received[0].payload, { percent: 25 });
  assert.deepEqual(received[1].payload, { percent: 100 });

  unlisten();
  await emit('download:progress', { percent: 101 });
  assert.equal(received.length, 2);

  const onceEvents = [];
  await once('app:ready', (ev) => {
    onceEvents.push(ev);
  });

  await emit('app:ready', { ok: true });
  await emit('app:ready', { ok: false });
  assert.equal(onceEvents.length, 1);
  assert.equal(onceEvents[0].event, 'app:ready');
  assert.deepEqual(onceEvents[0].payload, { ok: true });
});

test('emit() and emitTo() delegate to __GOURI_INTERNALS__ when present', async () => {
  const emitted = [];
  const emittedTo = [];
  installMockWindow({
    async invoke() {
      return null;
    },
    async emit(event, payload) {
      emitted.push({ event, payload });
    },
    async emitTo(target, event, payload) {
      emittedTo.push({ target, event, payload });
    },
  });

  await emit('status:changed', { ready: true });
  await emitTo('settings', 'theme:updated', 'dark');

  assert.deepEqual(emitted, [{ event: 'status:changed', payload: { ready: true } }]);
  assert.deepEqual(emittedTo, [
    { target: 'settings', event: 'theme:updated', payload: 'dark' },
  ]);
});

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
        case 'plugin:fs|read_text_file':
          return 'file content';
        case 'plugin:fs|write_text_file':
          return null;
        case 'plugin:fs|exists':
          return true;
        case 'plugin:fs|mkdir':
          return null;
        case 'plugin:fs|remove':
          return null;
        case 'plugin:fs|read_dir':
          return [{ name: 'notes.txt', isDirectory: false, isFile: true, isSymlink: false }];
        case 'plugin:clipboard-manager|write_text':
          return null;
        case 'plugin:clipboard-manager|read_text':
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
      cmd: 'plugin:fs|read_text_file',
      args: { path: 'notes.txt', baseDir: BaseDirectory.AppData },
    },
    {
      cmd: 'plugin:fs|write_text_file',
      args: { path: 'notes.txt', contents: 'hello', append: false },
    },
    { cmd: 'plugin:fs|exists', args: { path: 'notes.txt' } },
    { cmd: 'plugin:fs|mkdir', args: { path: 'sub/dir', recursive: true } },
    { cmd: 'plugin:fs|read_dir', args: { path: 'sub' } },
    { cmd: 'plugin:fs|remove', args: { path: 'notes.txt' } },
    { cmd: 'plugin:clipboard-manager|write_text', args: { text: 'hello clipboard' } },
    { cmd: 'plugin:clipboard-manager|read_text', args: {} },
  ]);
});

test('skills/tauri-to-gouri/SKILL.md and .claude/skills/tauri-to-gouri/SKILL.md are byte-identical', async () => {
  const skillPath = path.join(repoRoot, 'skills', 'tauri-to-gouri', 'SKILL.md');
  const claudeSkillPath = path.join(
    repoRoot,
    '.claude',
    'skills',
    'tauri-to-gouri',
    'SKILL.md'
  );

  const [a, b] = await Promise.all([
    fs.readFile(skillPath),
    fs.readFile(claudeSkillPath),
  ]);

  assert.ok(a.length > 0, 'SKILL.md must not be empty');
  assert.equal(Buffer.compare(a, b), 0, 'SKILL.md mirrors must be byte-identical');
});

test('TauriEvent exposes all standard Tauri v2 window and drag-drop event constants', async () => {
  assert.equal(TauriEvent.WINDOW_RESIZED, 'tauri://resize');
  assert.equal(TauriEvent.WINDOW_MOVED, 'tauri://move');
  assert.equal(TauriEvent.WINDOW_CLOSE_REQUESTED, 'tauri://close-requested');
  assert.equal(TauriEvent.WINDOW_DESTROYED, 'tauri://destroyed');
  assert.equal(TauriEvent.WINDOW_FOCUS, 'tauri://focus');
  assert.equal(TauriEvent.WINDOW_BLUR, 'tauri://blur');
  assert.equal(TauriEvent.WINDOW_SCALE_FACTOR_CHANGED, 'tauri://scale-change');
  assert.equal(TauriEvent.WINDOW_THEME_CHANGED, 'tauri://theme-changed');
  assert.equal(TauriEvent.DRAG_ENTER, 'tauri://drag-enter');
  assert.equal(TauriEvent.DRAG_OVER, 'tauri://drag-over');
  assert.equal(TauriEvent.DRAG_DROP, 'tauri://drag-drop');
  assert.equal(TauriEvent.DRAG_LEAVE, 'tauri://drag-leave');

  installMockWindow({});
  const seen = [];
  const unlisten = await listen(TauriEvent.WINDOW_FOCUS, (ev) => seen.push(ev.payload));
  await emit(TauriEvent.WINDOW_FOCUS, true);
  unlisten();
  assert.deepEqual(seen, [true]);
});

test('plugin-dialog ask(), message(), and confirm() invoke plugin:dialog|* and support browser fallbacks', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:dialog|ask') return true;
      if (cmd === 'plugin:dialog|confirm') return false;
      if (cmd === 'plugin:dialog|message') return null;
      throw new Error(`unexpected cmd: ${cmd}`);
    },
  });

  assert.equal(await ask('Save changes?', { title: 'Confirm', kind: 'warning' }), true);
  await message('Saved!', 'Info');
  assert.equal(await confirm('Delete item?', 'Delete'), false);

  assert.deepEqual(calls, [
    { cmd: 'plugin:dialog|ask', args: { message: 'Save changes?', title: 'Confirm', kind: 'warning' } },
    { cmd: 'plugin:dialog|message', args: { message: 'Saved!', title: 'Info' } },
    { cmd: 'plugin:dialog|confirm', args: { message: 'Delete item?', title: 'Delete' } },
  ]);

  const win = installMockWindow(undefined);
  const alerts = [];
  win.confirm = (text) => text === 'Allow?';
  win.alert = (text) => alerts.push(text);
  assert.equal(await ask('Allow?'), true);
  assert.equal(await confirm('Deny?'), false);
  await message('Fallback alert');
  assert.deepEqual(alerts, ['Fallback alert']);
});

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
        case 'plugin:window|get_all_windows':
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

test('webviewWindow and webview subpaths expose classes, singletons, and PhysicalPosition', async () => {
  installMockWindow({
    windowLabel: 'main',
    async invoke(cmd, args) {
      if (cmd === 'plugin:window|get_all_windows') return ['main'];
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
  const pathMod = await import('./path.js');
  const fsMod = await import('./plugin-fs.js');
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

test('multi-window labels, WebviewWindow creation, getAllWindows list, and emit/emitTo IPC parity', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      switch (cmd) {
        case 'plugin:window|get_all_windows':
          return ['project-manager', 'hub'];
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

  // getAllWindows / getAllWebviewWindows invoke plugin:window|get_all_windows (not plugin:window|create)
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
  assert.ok(calls.some((c) => c.cmd === 'plugin:window|get_all_windows'));
  assert.equal(
    calls.some((c) => c.cmd === 'plugin:window|create'),
    false
  );

  // WebviewWindow.getByLabel delegates to plugin:window|get_all_windows
  const missing = await WebviewWindow.getByLabel('does-not-exist');
  assert.equal(missing, null);
  assert.ok(
    calls.some((c) => c.cmd === 'plugin:window|get_all_windows')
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

  await assert.rejects(getAllWindows(), /ERR_UNAUTHORIZED: denied plugin:window\|get_all_windows/);

  // Without __GOURI_INTERNALS__, emit() and emitTo() fall back cleanly to local DOM CustomEvent
  installMockWindow(undefined);
  const localEvents = [];
  const unlisten = await listen('project-opened', (ev) => localEvents.push(ev.payload));
  await emitTo('main', 'project-opened', { id: 42 });
  unlisten();
  assert.deepEqual(localEvents, [{ id: 42 }]);
});

test('convertFileSrc matches @tauri-apps/api core.js (asset protocol, encodeURIComponent)', () => {
  // Reference: tauri crates/tauri/scripts/core.js convertFileSrc.
  const tauri = (p, proto = 'asset') => `${proto}://localhost/${encodeURIComponent(p)}`;
  for (const p of ['icons/logo.svg', '/logos/brand.png', 'images\\nested\\hero.webp', '/tmp/allowed/media/sub dir/100% photo#1?.png', '']) {
    assert.equal(convertFileSrc(p), tauri(p));
    assert.equal(convertFileSrc(p, 'stream'), tauri(p, 'stream'));
  }
});

test('pkg/ipc/bridge.js exposes __TAURI_INTERNALS__ and includes windowLabel on every IPC message', async () => {
  const vm = await import('node:vm');
  // ipc.BridgeScript() = bridge.js + tauri_internals.js (OS name templated).
  const bridgeSrc =
    (await fs.readFile(path.join(repoRoot, 'pkg', 'ipc', 'bridge.js'), 'utf8')) +
    '\n' +
    (await fs.readFile(path.join(repoRoot, 'pkg', 'ipc', 'tauri_internals.js'), 'utf8')).replace(
      '__GOURI_TAURI_OS_NAME__',
      'linux'
    );
  const posted = [];
  const target = new EventTarget();
  const mockWin = {
    __GOURI_WINDOW_LABEL__: 'inspector',
    addEventListener: target.addEventListener.bind(target),
    removeEventListener: target.removeEventListener.bind(target),
    dispatchEvent: target.dispatchEvent.bind(target),
    webkit: {
      messageHandlers: {
        gouri: {
          postMessage(msg) {
            assert.equal(typeof msg, 'string');
            posted.push(JSON.parse(msg));
          },
        },
      },
    },
  };
  globalThis.window = mockWin;
  vm.runInNewContext(bridgeSrc, { window: mockWin, globalThis: mockWin, Map, Promise, Error, Object, String, encodeURIComponent, URLSearchParams });

  assert.equal('__TAURI_INTERNALS__' in mockWin, true);
  assert.equal(typeof mockWin.__TAURI_INTERNALS__.invoke, 'function');
  assert.equal(typeof mockWin.__TAURI_INTERNALS__.transformCallback, 'function');
  assert.equal(typeof mockWin.__TAURI_INTERNALS__.convertFileSrc, 'function');
  assert.equal(mockWin.__TAURI_INTERNALS__.metadata.currentWindow.label, 'inspector');
  assert.equal(mockWin.__TAURI_INTERNALS__.metadata.currentWebview.label, 'inspector');
  assert.equal(isTauri(), true);

  const p = mockWin.__TAURI_INTERNALS__.invoke('ping', { ok: true });
  assert.equal(posted.length, 1);
  assert.equal(posted[0].cmd, 'ping');
  assert.equal(posted[0].windowLabel, 'inspector');
  mockWin.__GOURI_INTERNALS__.resolve({ id: posted[0].id, ok: true, data: 'pong' });
  assert.equal(await p, 'pong');

  const cbResults = [];
  const cbId = mockWin.__TAURI_INTERNALS__.transformCallback((v) => cbResults.push(v), false);
  mockWin.__TAURI_INTERNALS__.runCallback(cbId, 42);
  assert.deepEqual(cbResults, [42]);
  assert.equal(mockWin.__TAURI_INTERNALS__.callbacks.has(cbId), true);
  mockWin.__TAURI_INTERNALS__.unregisterCallback(cbId);
  assert.equal(mockWin.__TAURI_INTERNALS__.callbacks.has(cbId), false);

  // Fields @tauri-apps/api and plugin guest-js read.
  assert.equal(mockWin.__TAURI_INTERNALS__.metadata.currentWebview.windowLabel, 'inspector');
  assert.deepEqual({ ...mockWin.__TAURI_INTERNALS__.plugins.path }, { sep: '/', delimiter: ':' });
  assert.equal(typeof mockWin.__TAURI_INTERNALS__.ipc, 'function');
  assert.equal(typeof mockWin.__TAURI_EVENT_PLUGIN_INTERNALS__.unregisterListener, 'function');
  assert.equal(mockWin.isTauri, true);

  // Rejections carry the raw command error (a string), like Tauri.
  const pErr = mockWin.__TAURI_INTERNALS__.invoke('boom', {});
  mockWin.__GOURI_INTERNALS__.resolve({ id: posted[posted.length - 1].id, ok: false, error: 'ERR_X: bad' });
  await assert.rejects(pErr, (e) => e === 'ERR_X: bad');

  // @tauri-apps/api event.listen(): plugin:event|listen with a callback id,
  // events delivered via runCallback as {event, id, payload}.
  const seen = [];
  const handlerId = mockWin.__TAURI_INTERNALS__.transformCallback((ev) => seen.push(ev));
  const postedBefore = posted.length;
  const eventId = await mockWin.__TAURI_INTERNALS__.invoke('plugin:event|listen', {
    event: 'sync',
    target: { kind: 'Any' },
    handler: handlerId,
  });
  assert.equal(posted.length, postedBefore);
  mockWin.dispatchEvent(new CustomEvent('gouri://sync', { detail: { n: 1 } }));
  assert.deepEqual(JSON.parse(JSON.stringify(seen)), [{ event: 'sync', id: eventId, payload: { n: 1 } }]);
  mockWin.__TAURI_EVENT_PLUGIN_INTERNALS__.unregisterListener('sync', eventId);
  await mockWin.__TAURI_INTERNALS__.invoke('plugin:event|unlisten', { event: 'sync', eventId });
  mockWin.dispatchEvent(new CustomEvent('gouri://sync', { detail: { n: 2 } }));
  assert.equal(seen.length, 1);
  assert.equal(mockWin.__TAURI_INTERNALS__.callbacks.has(handlerId), false);
  assert.equal(
    mockWin.__TAURI_INTERNALS__.convertFileSrc('/tmp/sample file.bin'),
    'asset://localhost/%2Ftmp%2Fsample%20file.bin'
  );

  // Pre-existing __TAURI_INTERNALS__ must not be overwritten.
  const sentinel = { custom: true };
  const customWin = { ...mockWin, __TAURI_INTERNALS__: sentinel };
  vm.runInNewContext(bridgeSrc, { window: customWin, globalThis: customWin, Map, Promise, Error, Object, String, encodeURIComponent, URLSearchParams });
  assert.equal(customWin.__TAURI_INTERNALS__, sentinel);
});

test('plugin-os returns injected __TAURI_OS_PLUGIN_INTERNALS__ and invokes locale/hostname commands', async () => {
  const osPlugin = await import('./plugin-os.js');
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

test('plugin-global-shortcut registers, dispatches tauri://global-shortcut events, and unregisters', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:global-shortcut|is_registered') return true;
      return null;
    },
  });

  const received = [];
  await registerShortcut('CommandOrControl+Shift+V', (ev) => received.push(ev));
  await registerAllShortcuts(['Alt+Space', 'Super+K'], (ev) => received.push(ev));
  assert.equal(await isShortcutRegistered('Alt+Space'), true);

  win.dispatchEvent(
    new CustomEvent('gouri://tauri://global-shortcut', {
      detail: { id: 1, shortcut: 'CommandOrControl+Shift+V', state: 'Pressed' },
    })
  );
  assert.equal(received.length, 1);
  assert.equal(received[0].state, 'Pressed');

  await unregisterShortcut('Alt+Space');
  await unregisterAllShortcuts();
  assert.deepEqual(
    calls.map((c) => c.cmd),
    [
      'plugin:global-shortcut|register',
      'plugin:global-shortcut|register_all',
      'plugin:global-shortcut|is_registered',
      'plugin:global-shortcut|unregister',
      'plugin:global-shortcut|unregister_all',
    ]
  );
});

test('plugin-autostart invokes enable, disable, and is_enabled', async () => {
  const calls = [];
  let enabled = false;
  installMockWindow({
    async invoke(cmd) {
      calls.push(cmd);
      if (cmd === 'plugin:autostart|enable') enabled = true;
      if (cmd === 'plugin:autostart|disable') enabled = false;
      if (cmd === 'plugin:autostart|is_enabled') return enabled;
      return null;
    },
  });

  assert.equal(await isAutostartEnabled(), false);
  await enableAutostart();
  assert.equal(await isAutostartEnabled(), true);
  await disableAutostart();
  assert.equal(await isAutostartEnabled(), false);
  assert.deepEqual(calls, [
    'plugin:autostart|is_enabled',
    'plugin:autostart|enable',
    'plugin:autostart|is_enabled',
    'plugin:autostart|disable',
    'plugin:autostart|is_enabled',
  ]);
});

test('plugin-window-state exports StateFlags and invokes save/restore/filename commands', async () => {
  assert.equal(StateFlags.SIZE, 1);
  assert.equal(StateFlags.POSITION, 2);
  assert.equal(StateFlags.MAXIMIZED, 4);
  assert.equal(StateFlags.VISIBLE, 8);
  assert.equal(StateFlags.DECORATED, 16);
  assert.equal(StateFlags.FULLSCREEN, 32);
  assert.equal(StateFlags.ALL, 63);

  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:window-state|filename') return '.window-state.json';
      return null;
    },
  });

  await saveWindowState(StateFlags.SIZE | StateFlags.POSITION);
  await restoreState('main', StateFlags.ALL);
  await restoreStateCurrent();
  assert.equal(await windowStateFilename(), '.window-state.json');

  assert.deepEqual(calls, [
    { cmd: 'plugin:window-state|save_window_state', args: { flags: 3 } },
    { cmd: 'plugin:window-state|restore_state', args: { label: 'main', flags: 63 } },
    { cmd: 'plugin:window-state|restore_state_current', args: { flags: 63 } },
    { cmd: 'plugin:window-state|filename', args: {} },
  ]);
});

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

test('plugin-fs watch and watchImmediate deliver channel + fallback events and unwatch cleanly', async () => {
  const calls = [];
  let nextId = 10;
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:fs|watch' || cmd === 'plugin:fs|watch_immediate') {
        return ++nextId;
      }
      return null;
    },
  });

  const received = [];
  const unwatch = await watch('/tmp/project', (ev) => received.push(ev), {
    recursive: true,
    delayMs: 120,
  });

  assert.equal(calls[0].cmd, 'plugin:fs|watch');
  assert.deepEqual(calls[0].args.paths, ['/tmp/project']);
  assert.equal(calls[0].args.options.recursive, true);
  assert.equal(calls[0].args.options.delayMs, 120);
  const chan = calls[0].args.onEvent;
  assert.ok(chan instanceof Channel);
  assert.match(chan.toJSON(), /^__CHANNEL__:\d+$/);

  // Simulate ipc.Channel callback delivery.
  win[`__gouri_cb_${chan.id}`]({
    message: {
      id: 11,
      type: { create: { kind: 'file' } },
      paths: ['/tmp/project/a.txt'],
    },
    index: 0,
  });
  assert.equal(received.length, 1);
  assert.deepEqual(received[0].paths, ['/tmp/project/a.txt']);

  // Simulate fallback fs://watch-event delivery.
  win.dispatchEvent(
    new CustomEvent('gouri://fs://watch-event', {
      detail: {
        id: 11,
        type: { modify: { kind: 'data' } },
        paths: ['/tmp/project/a.txt'],
      },
    })
  );
  assert.equal(received.length, 2);

  await unwatch();
  assert.equal(calls[1].cmd, 'plugin:fs|unwatch');
  assert.deepEqual(calls[1].args, { id: 11 });

  // Events after unwatch must be ignored.
  win[`__gouri_cb_${chan.id}`]({
    message: {
      id: 11,
      type: { remove: { kind: 'file' } },
      paths: ['/tmp/project/a.txt'],
    },
    index: 1,
  });
  assert.equal(received.length, 2);

  const immEvents = [];
  const unwatchImm = await watchImmediate(['/tmp/one', '/tmp/two'], (ev) => immEvents.push(ev), {
    recursive: false,
  });
  assert.equal(calls[2].cmd, 'plugin:fs|watch_immediate');
  assert.deepEqual(calls[2].args.paths, ['/tmp/one', '/tmp/two']);
  await unwatchImm();
  assert.equal(calls[3].cmd, 'plugin:fs|unwatch');
  assert.deepEqual(calls[3].args, { id: 12 });
});

test('plugin-sql Database load, get, execute, select, and close match Tauri v2 contract', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:sql|load') return args.db;
      if (cmd === 'plugin:sql|execute') return { rowsAffected: 1, lastInsertId: 7 };
      if (cmd === 'plugin:sql|select') return [{ id: 7, name: 'Gouri' }];
      if (cmd === 'plugin:sql|close') return true;
      return null;
    },
  });

  assert.equal(Database, NamedDatabase);
  assert.equal(compatRoot.sql.Database, Database);

  const db = await Database.load('sqlite:app.db');
  assert.equal(db.path, 'sqlite:app.db');

  const execRes = await db.execute('INSERT INTO items (name) VALUES ($1)', ['Gouri']);
  assert.deepEqual(execRes, { rowsAffected: 1, lastInsertId: 7 });

  const rows = await db.select('SELECT id, name FROM items WHERE id = $1', [7]);
  assert.deepEqual(rows, [{ id: 7, name: 'Gouri' }]);

  const syncHandle = Database.get('sqlite:app.db');
  assert.equal(syncHandle.path, 'sqlite:app.db');
  assert.equal(await syncHandle.close(), true);

  assert.deepEqual(
    calls.map((c) => c.cmd),
    ['plugin:sql|load', 'plugin:sql|execute', 'plugin:sql|select', 'plugin:sql|close']
  );
  assert.deepEqual(calls[1].args, {
    db: 'sqlite:app.db',
    query: 'INSERT INTO items (name) VALUES ($1)',
    values: ['Gouri'],
  });
  assert.deepEqual(calls[3].args, { db: 'sqlite:app.db' });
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

test('dpi, binary invoke headers, extended fs, runtimeDir, writeHtml, and notification onAction', async () => {
  const dpi = await import('./dpi.js');
  const fsMod = await import('./plugin-fs.js');
  const pathMod = await import('./path.js');
  const clipMod = await import('./plugin-clipboard.js');
  const notifMod = await import('./plugin-notification.js');

  const logical = new dpi.LogicalSize(400, 300);
  assert.equal(logical.type, 'Logical');
  const phys = logical.toPhysical(2);
  assert.equal(phys.width, 800);
  assert.equal(phys.height, 600);

  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args, options) {
      calls.push({ cmd, args, options });
      if (cmd === 'plugin:path|resolve_directory' && args?.directory === 22) return '/run/user/1000';
      if (cmd === 'plugin:fs|stat') return { isFile: true, isDirectory: false, isSymlink: false, size: 5, mtime: 1700000000000, atime: null, birthtime: null, readonly: false, mode: 0o644 };
      if (cmd === 'plugin:fs|open') return 42;
      if (cmd === 'plugin:fs|seek') return 2;
      if (cmd === 'plugin:fs|read') return { bytesBase64: Buffer.from('abc').toString('base64'), n: 3, eof: false };
      if (cmd === 'plugin:fs|read_file') return new Uint8Array([9, 8, 7]).buffer;
      if (cmd === 'bin_cmd') return new Uint8Array([1, 2]).buffer;
      return null;
    },
  });

  const rawBody = new Uint8Array([10, 20, 30]);
  const binRes = await invoke('bin_cmd', rawBody, { headers: { 'x-test': '1' } });
  assert.ok(binRes instanceof ArrayBuffer);
  assert.equal(calls[0].args, rawBody);
  assert.deepEqual(calls[0].options, { headers: { 'x-test': '1' } });

  assert.equal(await pathMod.runtimeDir(), '/run/user/1000');
  await clipMod.writeHtml('<b>hi</b>', 'hi');

  const st = await fsMod.stat('/tmp/a');
  assert.ok(st.mtime instanceof Date);
  assert.equal(st.mtime.getTime(), 1700000000000);
  const readBytes = await fsMod.readFile('/tmp/a');
  assert.deepEqual([...readBytes], [9, 8, 7]);
  await fsMod.writeFile('/tmp/a', new Uint8Array([1, 2, 3]));
  await fsMod.rename('/tmp/a', '/tmp/b');

  const fh = await fsMod.open('/tmp/b', { read: true });
  assert.equal(await fh.seek(2, fsMod.SeekMode.Start), 2);
  const buf = new Uint8Array(3);
  assert.equal(await fh.read(buf), 3);
  assert.equal(Buffer.from(buf).toString(), 'abc');
  await fh.close();

  const actions = [];
  const listener = await notifMod.onAction((ev) => actions.push(ev));
  win.dispatchEvent(new CustomEvent('gouri://plugin:notification|action', { detail: { actionId: 'tap', notification: { id: 9 } } }));
  await listener.unregister();
  assert.equal(actions.length, 1);
  assert.equal(actions[0].actionId, 'tap');
});

test('plugin-log and webview.setZoom compat parity', async () => {
  const logMod = await import('./plugin-log.js');
  const webviewMod = await import('./webview.js');

  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return null;
    },
  });

  await logMod.info('hello info', { file: 'frontend' });
  await logMod.error('hello err', { file: 'frontend', line: 7 });
  await webviewMod.getCurrentWebview().setZoom(1.25);

  assert.equal(calls.length, 3);
  assert.equal(calls[0].cmd, 'plugin:log|log');
  assert.equal(calls[0].args.level, logMod.LogLevel.Info);
  assert.equal(calls[0].args.message, 'hello info');
  assert.equal(calls[0].args.file, 'frontend');
  assert.equal(calls[1].cmd, 'plugin:log|log');
  assert.equal(calls[1].args.level, logMod.LogLevel.Error);
  assert.equal(calls[1].args.line, 7);
  assert.equal(calls[2].cmd, 'plugin:webview|set_webview_zoom');
  assert.equal(calls[2].args.value, 1.25);

  const received = [];
  const unlisten = await logMod.attachLogger((rec) => received.push(rec));
  win.dispatchEvent(new CustomEvent('gouri://log://log', { detail: { level: logMod.LogLevel.Warn, message: 'warn msg' } }));
  unlisten();
  assert.equal(received.length, 1);
  assert.equal(received[0].message, 'warn msg');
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

test('plugin-opener openUrl, openPath, and revealItemInDir invoke plugin:opener|* commands', async () => {
  const openerMod = await import('@gouri-apps/tauri-compat/plugin-opener');
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return null;
    },
  });

  await openerMod.openUrl('https://gouri.dev', 'Safari');
  await openerMod.openPath('/tmp/report.pdf', 'Preview');
  await openerMod.revealItemInDir('/tmp/report.pdf');
  await openerMod.revealItemInDir(['/tmp/a.txt', '/tmp/b.txt']);

  assert.deepEqual(calls, [
    { cmd: 'plugin:opener|open_url', args: { url: 'https://gouri.dev', openWith: 'Safari' } },
    { cmd: 'plugin:opener|open_path', args: { path: '/tmp/report.pdf', openWith: 'Preview' } },
    { cmd: 'plugin:opener|reveal_item_in_dir', args: { path: '/tmp/report.pdf' } },
    { cmd: 'plugin:opener|reveal_item_in_dir', args: { paths: ['/tmp/a.txt', '/tmp/b.txt'] } },
  ]);
});






test('dpi classes serialize like @tauri-apps/api/dpi', async () => {
  const dpi = await import('./dpi.js');
  const win = await import('./window.js');
  assert.equal(win.LogicalSize, dpi.LogicalSize);
  assert.equal(win.PhysicalPosition, dpi.PhysicalPosition);
  assert.deepEqual(JSON.parse(JSON.stringify(new dpi.LogicalSize(1.5, 2))), { width: 1.5, height: 2 });
  assert.deepEqual(JSON.parse(JSON.stringify(new dpi.Size(new dpi.PhysicalSize(3, 4)))), { Physical: { width: 3, height: 4 } });
  assert.deepEqual(JSON.parse(JSON.stringify(new dpi.Position(new dpi.LogicalPosition(-1, 2)))), { Logical: { x: -1, y: 2 } });
  assert.deepEqual({ ...new dpi.LogicalSize({ Logical: { width: 5, height: 6 } }) }, { type: 'Logical', width: 5, height: 6 });
  assert.deepEqual({ ...new dpi.PhysicalPosition({ x: 7, y: 8 }) }, { type: 'Physical', x: 7, y: 8 });
  // PhysicalSize keeps fractional values (no implicit rounding); round() is Rust-like.
  const p = new dpi.LogicalSize(2.5, -2.5).toPhysical(1);
  assert.equal(p.width, 2.5);
  assert.deepEqual({ ...p.round() }, { type: 'Physical', width: 3, height: -3 });
});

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

test('plugin-upload sends upstream args with a progress Channel and Map headers as an object', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args: JSON.parse(JSON.stringify(args)) });
      return cmd === 'plugin:upload|upload' ? 'done' : null;
    },
  });
  const seen = [];
  assert.equal(await upload('https://h.example/u', '/tmp/f', (p) => seen.push(p), new Map([['X-A', '1']]), HttpMethod.Put), 'done');
  await download('https://h.example/d', '/tmp/o', undefined, { 'X-B': '2' }, 'q=1');
  await upload('https://h.example/u', '/tmp/f');
  const [up, down, plain] = calls;
  assert.equal(up.cmd, 'plugin:upload|upload');
  assert.equal(typeof up.args.id, 'number');
  assert.match(up.args.onProgress, /^__CHANNEL__:\d+$/);
  assert.deepEqual({ ...up.args, id: 0, onProgress: '' }, { id: 0, url: 'https://h.example/u', filePath: '/tmp/f', headers: { 'X-A': '1' }, method: 'PUT', onProgress: '' });
  assert.equal(down.cmd, 'plugin:upload|download');
  assert.deepEqual({ ...down.args, id: 0, onProgress: '' }, { id: 0, url: 'https://h.example/d', filePath: '/tmp/o', headers: { 'X-B': '2' }, onProgress: '', body: 'q=1' });
  assert.deepEqual([plain.args.headers, plain.args.method], [{}, 'POST']);
  assert.deepEqual(HttpMethod, { Post: 'POST', Put: 'PUT', Patch: 'PATCH' });

  const cbId = Number(up.args.onProgress.split(':')[1]);
  const p = { progress: 3, progressTotal: 3, total: 3, transferSpeed: 0 };
  win[`__gouri_cb_${cbId}`]({ message: p, index: 0 });
  assert.deepEqual(seen, [p]);
});

test('plugin-clipboard-manager clear and writeSecret invoke the upstream commands', async () => {
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return null;
    },
  });
  await clipboardManager.clear();
  await clipboardManager.writeSecret('hunter2');
  assert.deepEqual(calls, [
    { cmd: 'plugin:clipboard-manager|clear', args: {} },
    { cmd: 'plugin:clipboard-manager|write_secret', args: { text: 'hunter2' } },
  ]);
});

test('plugin-http fetch sends raw body + client-config header and streams the body through fetch_read_body', async () => {
  const calls = [];
  const chunks = [new Uint8Array([104, 105, 0]), new Uint8Array([33, 0]), new Uint8Array([1])];
  installMockWindow({
    async invoke(cmd, args, options) {
      calls.push({ cmd, args, options });
      switch (cmd) {
        case 'plugin:http|fetch': return 41;
        case 'plugin:http|fetch_send':
          return { status: 201, statusText: 'Created', url: 'https://api.example.com/x', headers: [['content-type', 'text/plain'], ['set-cookie', 'a=1']], rid: 41 };
        case 'plugin:http|fetch_read_body': return chunks.shift().buffer;
        default: return null;
      }
    },
  });

  const res = await httpFetch('https://api.example.com/x', {
    method: 'POST',
    body: 'payload',
    headers: { 'X-Test': '1' },
    maxRedirections: 3,
    connectTimeout: 500,
  });
  assert.equal(res.status, 201);
  assert.equal(res.statusText, 'Created');
  assert.equal(res.url, 'https://api.example.com/x');
  assert.equal(res.headers.get('set-cookie'), 'a=1');
  assert.equal(await res.text(), 'hi!');

  const first = calls[0];
  assert.equal(first.cmd, 'plugin:http|fetch');
  assert.ok(first.args instanceof Uint8Array);
  assert.equal(new TextDecoder().decode(first.args), 'payload');
  const cfg = JSON.parse(decodeURIComponent(first.options.headers['client-config']));
  assert.equal(cfg.method, 'POST');
  assert.equal(cfg.url, 'https://api.example.com/x');
  assert.equal(cfg.maxRedirections, 3);
  assert.equal(cfg.connectTimeout, 500);
  assert.deepEqual(Object.fromEntries(cfg.headers), { 'x-test': '1', 'content-type': 'text/plain;charset=UTF-8' });
  assert.deepEqual(calls.map((c) => c.cmd), [
    'plugin:http|fetch',
    'plugin:http|fetch_send',
    'plugin:http|fetch_read_body',
    'plugin:http|fetch_read_body',
    'plugin:http|fetch_read_body',
  ]);

  // An aborted signal cancels the pending request.
  calls.length = 0;
  const ctrl = new AbortController();
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      if (cmd === 'plugin:http|fetch') return 7;
      if (cmd === 'plugin:http|fetch_send') {
        ctrl.abort();
        throw 'Request canceled';
      }
      return null;
    },
  });
  await assert.rejects(() => httpFetch('https://api.example.com/y', { signal: ctrl.signal }), /Request cancelled/);
  assert.deepEqual(calls.map((c) => [c.cmd, c.args?.rid]), [
    ['plugin:http|fetch', undefined],
    ['plugin:http|fetch_send', 7],
    ['plugin:http|fetch_cancel', 7],
  ]);

  // HEAD has no body stream.
  installMockWindow({
    async invoke(cmd) {
      if (cmd === 'plugin:http|fetch') return 9;
      if (cmd === 'plugin:http|fetch_send') return { status: 200, statusText: 'OK', url: 'https://a.example/', headers: [], rid: 9 };
      throw new Error('unexpected ' + cmd);
    },
  });
  const head = await httpFetch('https://a.example/', { method: 'HEAD' });
  assert.equal(head.body, null);
});

test('window monitor helpers invoke plugin:window|* monitor commands and normalize DPI geometry', async () => {
  const calls = [];
  const sampleMonitor = {
    name: 'Display 1',
    size: { width: 2560, height: 1440 },
    position: { x: 0, y: 0 },
    workArea: {
      position: { x: 0, y: 38 },
      size: { width: 2560, height: 1402 },
    },
    scaleFactor: 2,
  };
  installMockWindow({
    currentWindowLabel: () => 'editor',
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      switch (cmd) {
        case 'plugin:window|current_monitor':
          return sampleMonitor;
        case 'plugin:window|primary_monitor':
          return sampleMonitor;
        case 'plugin:window|available_monitors':
          return [sampleMonitor];
        case 'plugin:window|monitor_from_point':
          return args.x >= 0 ? sampleMonitor : null;
        default:
          return null;
      }
    },
  });
  globalThis.window.__GOURI_WINDOW_LABEL__ = 'editor';

  const cur = await currentMonitor();
  assert.ok(cur);
  assert.equal(cur.name, 'Display 1');
  assert.equal(cur.scaleFactor, 2);
  assert.ok(cur.size instanceof PhysicalSize);
  assert.ok(cur.position instanceof PhysicalPosition);
  assert.ok(cur.workArea.position instanceof PhysicalPosition);
  assert.ok(cur.workArea.size instanceof PhysicalSize);
  assert.equal(cur.workArea.size.height, 1402);

  const prim = await primaryMonitor();
  assert.equal(prim.size.width, 2560);

  const all = await availableMonitors();
  assert.equal(all.length, 1);
  assert.ok(all[0].size instanceof PhysicalSize);

  const hit = await monitorFromPoint(100, 200);
  assert.equal(hit.name, 'Display 1');
  const miss = await monitorFromPoint(-500, -500);
  assert.equal(miss, null);

  assert.deepEqual(
    calls.map((c) => c.cmd),
    [
      'plugin:window|current_monitor',
      'plugin:window|primary_monitor',
      'plugin:window|available_monitors',
      'plugin:window|monitor_from_point',
      'plugin:window|monitor_from_point',
    ]
  );
  assert.deepEqual(calls[0].args, { label: 'editor' });
  assert.deepEqual(calls[3].args, { x: 100, y: 200 });
});

test('mocks subpath implements mockIPC, mockWindows, mockConvertFileSrc, and clearMocks', async () => {
  assert.equal(typeof compatRoot.mocks.mockIPC, 'function');
  assert.equal(typeof compatRoot.mocks.mockWindows, 'function');
  assert.equal(typeof compatRoot.mocks.mockConvertFileSrc, 'function');
  assert.equal(typeof compatRoot.mocks.clearMocks, 'function');

  const target = new EventTarget();
  globalThis.window = {
    addEventListener: target.addEventListener.bind(target),
    removeEventListener: target.removeEventListener.bind(target),
    dispatchEvent: target.dispatchEvent.bind(target),
  };

  try {
    mockWindows('main', 'secondary');
    assert.equal(getCurrentWindow().label, 'main');
    assert.equal(globalThis.window.__TAURI_INTERNALS__.metadata.windows.length, 2);

    mockConvertFileSrc('windows');
    assert.equal(convertFileSrc('C:\\demo\\file.txt'), 'http://asset.localhost/C%3A%5Cdemo%5Cfile.txt');
    mockConvertFileSrc('macos');
    assert.equal(convertFileSrc('/tmp/file.txt'), 'asset://localhost/%2Ftmp%2Ffile.txt');

    const received = [];
    mockIPC(
      (cmd, args) => {
        if (cmd === 'echo') return { echoed: args.msg };
        return null;
      },
      { shouldMockEvents: true }
    );
    assert.equal(isTauri(), true);
    assert.deepEqual(await invoke('echo', { msg: 'hello' }), { echoed: 'hello' });

    const unlisten = await listen('ping', (ev) => received.push(ev.payload));
    await emit('ping', { ok: true });
    unlisten();
    assert.deepEqual(received, [{ ok: true }]);

    clearMocks();
    assert.equal(isTauri(), false);
    assert.equal(globalThis.window.__TAURI_INTERNALS__, undefined);
    assert.equal(globalThis.window.__GOURI_INTERNALS__, undefined);
  } finally {
    clearMocks();
  }
});

test('plugin-websocket connect passes a Channel and header pairs, fans messages out to listeners, and sends upstream message shapes', async () => {
  const calls = [];
  const win = installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args: JSON.parse(JSON.stringify(args)) });
      if (cmd === 'plugin:websocket|connect') return 77;
      return null;
    },
  });
  const ws = await WebSocket.connect('wss://echo.example/socket', { headers: { Authorization: 'Bearer t' }, maxMessageSize: 'none' });
  assert.equal(ws.id, 77);
  const connectArgs = calls[0].args;
  assert.equal(connectArgs.url, 'wss://echo.example/socket');
  assert.match(connectArgs.onMessage, /^__CHANNEL__:\d+$/);
  assert.deepEqual(connectArgs.config, { headers: [['authorization', 'Bearer t']], maxMessageSize: 'none' });

  const seen = [];
  const un = ws.addListener((m) => seen.push(m));
  const cbId = Number(connectArgs.onMessage.split(':')[1]);
  win[`__gouri_cb_${cbId}`]({ message: { type: 'Text', data: 'hi' }, index: 0 });
  un();
  win[`__gouri_cb_${cbId}`]({ message: { type: 'Text', data: 'ignored' }, index: 1 });
  assert.deepEqual(seen, [{ type: 'Text', data: 'hi' }]);

  await ws.send('hello');
  await ws.send([1, 2]);
  await ws.send({ type: 'Ping', data: [] });
  await ws.disconnect();
  await assert.rejects(() => ws.send(42), /invalid `message` type/);
  assert.deepEqual(calls.slice(1).map((c) => c.args), [
    { id: 77, message: { type: 'Text', data: 'hello' } },
    { id: 77, message: { type: 'Binary', data: [1, 2] } },
    { id: 77, message: { type: 'Ping', data: [] } },
    { id: 77, message: { type: 'Close', data: { code: 1000, reason: 'Disconnected by client' } } },
  ]);
});

test('plugin-deep-link unregister invokes the upstream command', async () => {
  const { unregister } = await import('@gouri-apps/tauri-compat/plugin-deep-link');
  const calls = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return null;
    },
  });
  assert.equal(await unregister('my-scheme'), null);
  assert.deepEqual(calls, [{ cmd: 'plugin:deep-link|unregister', args: { protocol: 'my-scheme' } }]);
});

test('plugin-cli getMatches invokes plugin:cli|cli_matches with no arguments', async () => {
  const calls = [];
  const matches = { args: { verbose: { value: true, occurrences: 1 } }, subcommand: null };
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      return matches;
    },
  });
  assert.deepEqual(await getMatches(), matches);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].cmd, 'plugin:cli|cli_matches');
  assert.ok(calls[0].args === undefined || Object.keys(calls[0].args).length === 0);
});

test('plugin-fs create, truncate, size and readTextFileLines use the upstream commands', async () => {
  const { create, truncate, size, readTextFileLines, FileHandle } = await import('@gouri-apps/tauri-compat/plugin-fs');
  const calls = [];
  const utf16 = (s) => Array.from(new TextEncoder().encode(s)).flatMap((b) => [b, 0]);
  let queue = [];
  installMockWindow({
    async invoke(cmd, args) {
      calls.push({ cmd, args });
      switch (cmd) {
        case 'plugin:fs|create': return 5;
        case 'plugin:fs|size': return 42;
        case 'plugin:fs|read_text_file_lines': return 9;
        case 'plugin:fs|read_text_file_lines_next': return queue.shift();
        default: return null;
      }
    },
  });

  const fh = await create('out.txt', { baseDir: 4 });
  assert.ok(fh instanceof FileHandle);
  assert.equal(fh.rid, 5);
  await fh.truncate(3);
  await fh.truncate();
  await truncate(new URL('file:///tmp/t.txt'), 7, { baseDir: 4 });
  assert.equal(await size('dir'), 42);
  await assert.rejects(size(new URL('https://example.com/x')), /Must be a file URL/);
  assert.deepEqual(calls.slice(0, 5).map((c) => [c.cmd, c.args]), [
    ['plugin:fs|create', { path: 'out.txt', baseDir: 4 }],
    ['plugin:fs|ftruncate', { rid: 5, len: 3 }],
    ['plugin:fs|ftruncate', { rid: 5, len: undefined }],
    ['plugin:fs|truncate', { path: 'file:///tmp/t.txt', len: 7, baseDir: 4 }],
    ['plugin:fs|size', { path: 'dir' }],
  ]);

  // Each next() returns the line bytes plus a done flag; the iterator
  // restarts after the end, and every response shape decodes.
  calls.length = 0;
  queue = [new Uint8Array([104, 105, 0]).buffer, [0xc3, 0xa9, 0], { __gouri_binary_b64__: 'AQ==' }];
  const lines = [];
  for await (const line of await readTextFileLines('a.txt')) lines.push(line);
  assert.deepEqual(lines, ['hi', 'é']);
  assert.deepEqual(calls[0], { cmd: 'plugin:fs|read_text_file_lines', args: { path: 'a.txt', encoding: 'utf-8' } });
  assert.deepEqual(calls.slice(1).map((c) => c.args), [{ rid: 9 }, { rid: 9 }, { rid: 9 }]);

  // The normalized encoding label is sent, and lines decode with it.
  calls.length = 0;
  queue = [[...utf16('ab'), 0], [1]];
  const it = await readTextFileLines('w.txt', { encoding: 'UTF-16LE', baseDir: 2 });
  assert.deepEqual(await it.next(), { value: 'ab', done: false });
  assert.deepEqual(await it.next(), { value: null, done: true });
  assert.deepEqual(calls[0].args, { path: 'w.txt', encoding: 'utf-16le', baseDir: 2 });

  // break closes the reader on the backend.
  calls.length = 0;
  queue = [[120, 0], [121, 0]];
  for await (const line of await readTextFileLines('b.txt')) {
    assert.equal(line, 'x');
    break;
  }
  assert.deepEqual(calls.at(-1), { cmd: 'plugin:fs|close', args: { rid: 9 } });
});
