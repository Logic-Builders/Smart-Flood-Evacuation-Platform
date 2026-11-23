#!/usr/bin/env node
// Copies the shared API client (packages/api-client/src) into each web app.
//
//   node scripts/sync-api-client.mjs            copy (run this after editing the source)
//   node scripts/sync-api-client.mjs --check    fail if any copy differs from the source
//
// Why copies instead of an npm workspace: the dashboard and the web frontend are built and
// hosted from their own folders (Docker build context, Vercel/Netlify root directory), so
// they cannot import files that live outside those folders. One source plus generated,
// committed copies keeps each app deployable on its own, and --check (run by the package's
// tests) stops a copy from drifting.

import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const sourceDir = join(root, 'packages', 'api-client', 'src');
const targets = [
  join(root, 'dashboard', 'src', 'shared', 'api-client'),
  join(root, 'frontend', 'src', 'shared', 'api-client'),
];
const check = process.argv.includes('--check');

const lf = (text) => text.replace(/\r\n/g, '\n');
const header = (name) =>
  `// GENERATED FILE - do not edit here.\n// Source: packages/api-client/src/${name}\n// After changing the source, run: node scripts/sync-api-client.mjs\n\n`;

const files = readdirSync(sourceDir).filter((f) => f.endsWith('.js'));
const problems = [];

for (const target of targets) {
  if (!check) mkdirSync(target, { recursive: true });
  for (const name of files) {
    const wanted = header(name) + lf(readFileSync(join(sourceDir, name), 'utf8'));
    const dest = join(target, name);
    const current = existsSync(dest) ? lf(readFileSync(dest, 'utf8')) : null;
    if (current === wanted) continue;
    if (check) {
      problems.push(`${dest.replace(root + '\\', '').replace(root + '/', '')} is ${current === null ? 'missing' : 'out of date'}`);
    } else {
      writeFileSync(dest, wanted);
      console.log(`wrote ${dest.replace(root + '\\', '').replace(root + '/', '')}`);
    }
  }
  // a file removed from the source must not linger in the copies
  if (existsSync(target)) {
    for (const name of readdirSync(target)) {
      if (name.endsWith('.js') && !files.includes(name)) {
        if (check) problems.push(`${join(target, name)} has no source file`);
        else console.warn(`note: ${join(target, name)} has no source file; delete it if it is stale`);
      }
    }
  }
}

if (check) {
  if (problems.length) {
    console.error('Shared API client copies are out of sync:\n  ' + problems.join('\n  ') + '\nRun: node scripts/sync-api-client.mjs');
    process.exit(1);
  }
  console.log('Shared API client copies are in sync.');
}
