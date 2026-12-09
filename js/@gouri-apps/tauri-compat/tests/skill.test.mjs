import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import { repoRoot } from './helpers.mjs';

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
