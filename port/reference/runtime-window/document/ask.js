// Asks for the command "secret" over the scheme, without the script of Tauri. Gives the status of the answer
// and what it says.
async function ask(key, from, value) {
  const headers = {
    'Content-Type': 'application/json', 'Tauri-Callback': '1', 'Tauri-Error': '2', 'Tauri-Invoke-Key': key
  }
  if (value) headers['Gouri-Document'] = value
  const answer = await fetch('ipc://localhost/secret', { method: 'POST', headers, body: JSON.stringify({ from }) })
  return [answer.headers.get('Tauri-Response'), JSON.parse(await answer.text())]
}
