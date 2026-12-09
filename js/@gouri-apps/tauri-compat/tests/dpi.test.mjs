import test from 'node:test';
import assert from 'node:assert/strict';

import { PhysicalSize } from '@gouri-apps/tauri-compat/window';

test('dpi classes serialize like @tauri-apps/api/dpi', async () => {
  const dpi = await import('../dpi.js');
  const win = await import('../window.js');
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
