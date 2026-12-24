// Asks for the command "secret" over the scheme, without the script of Tauri. Gives the status, the
// result that Tauri puts into a header, and the text of the answer.
async function ask(key, from, value) {
  const headers = {
    'Content-Type': 'application/json', 'Tauri-Callback': '1', 'Tauri-Error': '2', 'Tauri-Invoke-Key': key
  }
  if (value) headers['Gouri-Document'] = value
  // The address that Android and Windows give a scheme.
  const base = location.protocol === 'http:' ? 'http://ipc.localhost/' : 'ipc://localhost/'
  const answer = await fetch(base + 'secret', { method: 'POST', headers, body: JSON.stringify({ from }) })
  return [answer.status, answer.headers.get('Tauri-Response'), await answer.text()]
}
