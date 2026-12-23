const { invoke } = window.__TAURI__.core;
const { listen } = window.__TAURI__.event;
const { getCurrentWebviewWindow } = window.__TAURI__.webviewWindow;

const current = getCurrentWebviewWindow();

// The verifying host reads these requests; elsewhere they are ignored.
const report = (step, data) =>
  fetch(`/__report?step=${step}&data=${encodeURIComponent(JSON.stringify(data ?? null))}`).catch(
    () => {}
  );

window.step = async (command, args) => {
  try {
    await report(command, { ok: (await invoke(command, args)) ?? null });
  } catch (error) {
    await report(command, { error: String(error) });
  }
};

await listen('greeted', ({ payload }) => {
  document.querySelector('#message').textContent = `${payload.message} (${payload.count})`;
  report('event:greeted', payload);
});
await current.listen('private', ({ payload }) => report('event:private', payload));

document.querySelector('#label').textContent = current.label;
document.querySelector('#greet').onclick = () => invoke('greet', { name: 'page' });
document.querySelector('#second').onclick = () => invoke('open_second');
report('ready', { label: current.label });
