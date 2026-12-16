// Copy the Vite build output (dist/web) into the Go embed directory.
import { cp, mkdir, readdir, rm } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const from = path.join(root, 'dist', 'web');
const to = path.join(root, 'internal', 'webdist', 'files');
await mkdir(to, { recursive: true });
for (const entry of await readdir(to)) {
  if (entry !== '.keep') await rm(path.join(to, entry), { recursive: true, force: true });
}
for (const entry of await readdir(from)) {
  await cp(path.join(from, entry), path.join(to, entry), { recursive: true });
}
console.log('synced dist/web -> internal/webdist/files');
