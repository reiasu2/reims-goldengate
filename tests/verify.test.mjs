import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { appendFileSync, copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';

function sample(t) {
  const dir = mkdtempSync(join(tmpdir(), 'verify-test-'));
  t.after(() => rmSync(dir, { recursive: true }));
  for (const folder of ['panel', 'scripts']) mkdirSync(join(dir, folder));
  for (const file of ['panel/app.js', 'panel/styles.css', 'panel/index.html', 'scripts/verify.mjs', 'scripts/inline-panel.mjs']) {
    copyFileSync(file, join(dir, file));
  }
  return dir;
}

function verify(cwd, mode, expected) {
  const result = spawnSync(process.execPath, ['scripts/verify.mjs', mode], {
    cwd, windowsHide: true, encoding: 'utf8',
  });
  assert.equal(result.status, expected, result.stderr);
  const report = JSON.parse(result.stdout);
  assert.equal(report.passed, expected === 0);
  return report;
}

for (const file of ['app.js', 'styles.css']) {
  test('reject stale ' + file + ' without fixing the candidate', t => {
    const cwd = sample(t);
    const index = join(cwd, 'panel/index.html');
    const original = readFileSync(index);
    verify(cwd, 'quick', 0);
    appendFileSync(join(cwd, 'panel', file), '\n/* changed */\n');
    const report = verify(cwd, 'quick', 1);
    assert.equal(report.steps.at(-1).id, 'panel.bytes');
    assert.deepEqual(readFileSync(index), original);
  });
}
