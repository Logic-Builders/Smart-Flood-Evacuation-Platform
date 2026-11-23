import { spawnSync } from 'node:child_process';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, test } from 'vitest';

// The dashboard and the web frontend each hold a generated copy of this package's source.
// This fails the moment someone edits the source (or a copy) without running the sync script.
test('the copies inside the web apps match packages/api-client/src', () => {
  const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..');
  const run = spawnSync(process.execPath, [join(root, 'scripts', 'sync-api-client.mjs'), '--check'], { cwd: root, encoding: 'utf8' });
  expect(run.stderr + run.stdout).toContain('in sync');
  expect(run.status).toBe(0);
});
