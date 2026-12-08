// Runtime API surface conformance against upstream @tauri-apps/api and the
// plugins-workspace guest-js packages.
//
// tauri-api-surface.json is generated from the upstream TypeScript sources by
// scripts/conformance/gen_tauri_api_surface.py. Every runtime export it lists
// must exist in the compat module the alias table maps it to, with the same
// kind (function, class with its methods/accessors/statics, enum with its
// members, const). Modules with no compat implementation and individual
// exports Gouri does not provide must be named in unsupported.json with a
// reason; an entry there that the compat module does provide is stale and
// fails too, so the list only ever shrinks.
//
// The alias table (upstream module -> compat file) is passed in by the Go
// test (pkg/migrate TestTauriAPISurfaceConformance) via GOURI_COMPAT_ALIASES
// so the test checks exactly what migrated apps resolve.

import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const compatDir = path.dirname(here);
const surface = JSON.parse(fs.readFileSync(path.join(here, 'tauri-api-surface.json'), 'utf8'));
const unsupported = JSON.parse(fs.readFileSync(path.join(here, 'unsupported.json'), 'utf8'));

const aliasEnv = process.env.GOURI_COMPAT_ALIASES;
if (!aliasEnv) {
  throw new Error('GOURI_COMPAT_ALIASES is not set; run via go test ./pkg/migrate -run TestTauriAPISurfaceConformance');
}
const aliases = JSON.parse(aliasEnv);

function isClass(value) {
  return typeof value === 'function' && /^class[\s{]/.test(Function.prototype.toString.call(value));
}

function findDescriptor(proto, name) {
  for (let p = proto; p && p !== Object.prototype; p = Object.getPrototypeOf(p)) {
    const d = Object.getOwnPropertyDescriptor(p, name);
    if (d) return d;
  }
  return undefined;
}

function checkExport(name, spec, value) {
  const problems = [];
  if (value === undefined) {
    return [`${name}: missing`];
  }
  switch (spec.kind) {
    case 'function':
      if (typeof value !== 'function' || isClass(value)) problems.push(`${name}: expected function, got ${isClass(value) ? 'class' : typeof value}`);
      break;
    case 'class': {
      if (!isClass(value)) {
        problems.push(`${name}: expected class, got ${typeof value}`);
        break;
      }
      for (const m of spec.methods) {
        const d = findDescriptor(value.prototype, m);
        if (!d || typeof d.value !== 'function') problems.push(`${name}.prototype.${m}: missing method`);
      }
      for (const g of spec.getters) {
        const d = findDescriptor(value.prototype, g);
        if (!d || typeof d.get !== 'function') problems.push(`${name}.prototype.${g}: missing getter`);
      }
      for (const s of spec.setters) {
        const d = findDescriptor(value.prototype, s);
        if (!d || typeof d.set !== 'function') problems.push(`${name}.prototype.${s}: missing setter`);
      }
      for (const s of spec.static) {
        if (typeof value[s] !== 'function') problems.push(`${name}.${s}: missing static method`);
      }
      break;
    }
    case 'enum':
      if (value === null || typeof value !== 'object') {
        problems.push(`${name}: expected enum object, got ${typeof value}`);
        break;
      }
      for (const m of spec.members) {
        if (!(m in value)) problems.push(`${name}.${m}: missing enum member`);
      }
      break;
    case 'namespace':
      if (value === null || typeof value !== 'object') problems.push(`${name}: expected namespace object, got ${typeof value}`);
      break;
    case 'const':
      break;
    default:
      problems.push(`${name}: unknown kind ${spec.kind}`);
  }
  return problems;
}

// Expands an export spec into the individual member ids that unsupported.json
// may name: "Name", "Name.prototype.method", "Name.static", "Enum.Member".
function memberIds(name, spec) {
  const ids = [name];
  if (spec.kind === 'class') {
    for (const m of [...spec.methods, ...spec.getters, ...spec.setters]) ids.push(`${name}.prototype.${m}`);
    for (const s of spec.static) ids.push(`${name}.${s}`);
  } else if (spec.kind === 'enum') {
    for (const m of spec.members) ids.push(`${name}.${m}`);
  }
  return ids;
}

function problemId(problem) {
  return problem.split(':')[0];
}

for (const [moduleName, exports] of Object.entries(surface.modules)) {
  test(`${moduleName} matches the upstream runtime surface`, async () => {
    const skipModule = unsupported.modules[moduleName];
    const file = aliases[moduleName];
    if (skipModule) {
      assert.equal(file, undefined, `${moduleName} is listed as unsupported (${skipModule}) but has a compat alias to ${file}; remove it from unsupported.json`);
      return;
    }
    assert.ok(file, `${moduleName} has no compat alias and is not listed in unsupported.json`);
    const mod = await import(pathToFileURL(path.join(compatDir, file)).href);
    const allowed = unsupported.exports[moduleName] ?? {};
    const problems = [];
    const known = new Set();
    for (const [name, spec] of Object.entries(exports)) {
      for (const id of memberIds(name, spec)) known.add(id);
      for (const p of checkExport(name, spec, mod[name])) {
        if (!(problemId(p) in allowed) && !(problemId(p).split('.')[0] in allowed && mod[name] === undefined)) {
          problems.push(p);
        }
      }
    }
    for (const id of Object.keys(allowed)) {
      assert.ok(known.has(id), `unsupported.json names ${moduleName} ${id}, which upstream does not export`);
      const [name, ...rest] = id.split('.');
      const spec = exports[name];
      const value = mod[name];
      const stillMissing = checkExport(name, spec, value).some((p) => problemId(p) === id || (rest.length === 0 && problemId(p) === name));
      assert.ok(stillMissing, `${moduleName} ${id} is listed as unsupported but the compat module provides it; remove it from unsupported.json`);
    }
    assert.deepEqual(problems, [], `${moduleName} (${file}) diverges from upstream:\n  ${problems.join('\n  ')}`);
  });
}

test('every compat alias targets a module the upstream surface lists', () => {
  const extra = Object.keys(aliases).filter((m) => !(m in surface.modules));
  // @tauri-apps/plugin-clipboard is a legacy v1-era name kept for migrated imports.
  assert.deepEqual(extra.filter((m) => m !== '@tauri-apps/plugin-clipboard'), []);
});
