import test from 'node:test';
import assert from 'node:assert/strict';

import * as compatRoot from '@gouri-apps/tauri-compat';
import { invoke } from '@gouri-apps/tauri-compat/core';
import Database, { Database as NamedDatabase } from '@gouri-apps/tauri-compat/plugin-sql';
import { installMockWindow } from './helpers.mjs';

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
