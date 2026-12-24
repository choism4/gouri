// What the two programs ask the page to do, see steps.json. Each function ends with one report.
const { invoke, transformCallback } = window.__TAURI_INTERNALS__

const probe = window.probe = {}

// The port pairs a document with its commit by this address, so the programs compare the two.
const start = location.href

function report(work) {
  work.catch((e) => 'the page failed: ' + e).then((value) => invoke('report', { value, start }))
}

// A message of a channel that is too large for a script, so that the page has to fetch it.
probe.channel = (kind) => report(new Promise((resolve, reject) => {
  const id = transformCallback((m) => { if ('message' in m) resolve(m.message) })
  invoke('send', { kind, channel: '__CHANNEL__:' + id }).catch(reject)
}).then((m) => {
  if (typeof m === 'string') return ['string', m.length, m === 'x'.repeat(m.length)]
  return [m.constructor.name, m.byteLength, new Uint8Array(m).every((b, i) => b === i % 251)]
}))

// Reads the messages of the last two steps again.
probe.read = (...ids) => report(Promise.all(ids.map((id) =>
  invoke('plugin:__TAURI_CHANNEL__|fetch', null, { headers: { 'Tauri-Channel-Id': id } })
    .then(() => 'read again', (e) => e))))

probe.scheme = (from, key, value) => report(ask(key, from, value))

// The answer to a message goes to the main frame in Tauri, whoever sent it. So the callbacks are here.
probe.frame = (route, key) => report(new Promise((resolve) => {
  const frame = document.createElement('iframe')
  addEventListener('message', (e) => { if (e.source === frame.contentWindow) resolve(e.data) })
  frame.onload = () => frame.contentWindow.postMessage({
    route, key,
    callback: transformCallback((v) => resolve(['ok', v]), true),
    error: transformCallback((v) => resolve(['error', v]), true)
  }, '*')
  frame.src = 'frame.html'
  // Android drops the message before the application sees it.
  setTimeout(() => resolve('no answer'), 5000)
  document.body.append(frame)
}))
