// Hosts the pages of pages_test.go: one JavaScript realm per page, with the
// scripts and the native message handler a runtime gives it. Speaks JSON lines.
import readline from 'node:readline';
import vm from 'node:vm';

const pages = new Map();
const send = (msg) => process.stdout.write(JSON.stringify(msg) + '\n');

function open({ page, scripts, ipc }) {
  const target = new EventTarget();
  const window = {
    console: { log() {}, warn() {}, error() {} },
    CustomEvent, Event, URL, URLSearchParams, TextEncoder, TextDecoder,
    ArrayBuffer, Uint8Array, setTimeout, clearTimeout, queueMicrotask,
    addEventListener: target.addEventListener.bind(target),
    removeEventListener: target.removeEventListener.bind(target),
    dispatchEvent: target.dispatchEvent.bind(target),
    location: { href: 'gouri://localhost/', origin: 'gouri://localhost', protocol: 'gouri:' },
    crypto,
  };
  if (ipc) {
    window.webkit = {
      messageHandlers: { gouri: { postMessage: (raw) => send({ type: 'post', page, raw }) } },
    };
  }
  window.window = window;
  window.self = window;
  window.top = window;
  window.parent = window;
  const realm = vm.createContext(window);
  pages.set(page, realm);
  for (const script of scripts) vm.runInContext(script, realm);
  // Every way in which an event could reach a page.
  vm.runInContext('window.seen = [];', realm);
}

async function run({ page, id, js }) {
  try {
    const value = await vm.runInContext(`(async () => { ${js} })()`, pages.get(page));
    send({ type: 'result', id, ok: true, value: value === undefined ? { undefined: true } : value });
  } catch (err) {
    send({ type: 'result', id, ok: false, error: String(err?.message ?? err) });
  }
}

readline.createInterface({ input: process.stdin }).on('line', (line) => {
  const msg = JSON.parse(line);
  if (msg.type === 'open') open(msg);
  else if (msg.type === 'eval') {
    if (pages.has(msg.page)) vm.runInContext(msg.js, pages.get(msg.page));
  } else run(msg);
}).on('close', () => process.exit(0));
